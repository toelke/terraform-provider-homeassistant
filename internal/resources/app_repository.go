package resources

import (
	"context"
	"errors"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/toelke/terraform-provider-homeassistant/internal/client"
)

type supervisorResource struct{ supervisor client.Supervisor }

func (r *supervisorResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if c := haClient(req, resp); c != nil {
		r.supervisor = client.Supervisor{WS: c.WS}
	}
}

func (r *supervisorResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if !client.SupervisorSlug.MatchString(req.ID) {
		resp.Diagnostics.AddError("Invalid Supervisor slug", "Import using the full slug shown in Home Assistant.")
		return
	}
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

type (
	appRepositoryResource struct{ supervisorResource }
	appRepositoryModel    struct {
		ID  types.String `tfsdk:"id"`
		URL types.String `tfsdk:"url"`
	}
)

func NewAppRepository() resource.Resource { return &appRepositoryResource{} }

func (r *appRepositoryResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_app_repository"
}

func (r *appRepositoryResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "An external Supervisor app repository. Uninstall its apps before removing it. For long downloads, use a separate provider alias with a longer timeout to isolate other resources from connection resets.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true, Description: "Repository slug assigned by Supervisor. Import by this slug."},
			"url": schema.StringAttribute{
				Required:      true,
				Validators:    []validator.String{stringvalidator.RegexMatches(regexp.MustCompile(`^[^[:space:]\p{Z}\x{85}]+$`), "Use a repository URL without whitespace.")},
				Description:   "Git repository URL, optionally ending in `#branch`. Changing it replaces the repository.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
		},
	}
}

func (r *appRepositoryResource) find(ctx context.Context, model appRepositoryModel) (client.AppRepository, error) {
	repos, err := r.supervisor.Repositories(ctx)
	if err != nil {
		return client.AppRepository{}, err
	}
	for _, repo := range repos {
		if model.ID.IsUnknown() || model.ID.IsNull() {
			if repo.Source == model.URL.ValueString() {
				return repo, nil
			}
		} else if repo.Slug == model.ID.ValueString() {
			return repo, nil
		}
	}
	return client.AppRepository{}, client.ErrNotFound
}

func (r *appRepositoryResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan appRepositoryModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	existing, err := r.find(ctx, plan)
	if err == nil {
		resp.Diagnostics.AddError("App repository already exists", "Import it by slug "+existing.Slug+".")
		return
	}
	if !errors.Is(err, client.ErrNotFound) {
		resp.Diagnostics.AddError("Reading app repositories", client.ErrorDetail(err))
		return
	}
	if err := r.supervisor.AddRepository(ctx, plan.URL.ValueString()); err != nil {
		resp.Diagnostics.AddError("Adding app repository", client.ErrorDetail(err))
		return
	}
	repo, err := r.find(ctx, plan)
	if err != nil {
		resp.Diagnostics.AddError("Finding added repository", client.ErrorDetail(err)+" Check the store and import by slug if present.")
		return
	}
	plan.ID = types.StringValue(repo.Slug)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *appRepositoryResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state appRepositoryModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	repo, err := r.find(ctx, state)
	if errors.Is(err, client.ErrNotFound) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Reading app repository", client.ErrorDetail(err))
		return
	}
	state.URL = types.StringValue(repo.Source)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *appRepositoryResource) Update(_ context.Context, _ resource.UpdateRequest, resp *resource.UpdateResponse) {
	resp.Diagnostics.AddError("Unexpected repository update", "A change to the repository URL requires replacement.")
}

func (r *appRepositoryResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state appRepositoryModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	_, err := r.find(ctx, state)
	if errors.Is(err, client.ErrNotFound) {
		return
	}
	if err == nil {
		err = r.supervisor.RemoveRepository(ctx, state.ID.ValueString())
	}
	if err != nil {
		resp.Diagnostics.AddError("Removing app repository", client.ErrorDetail(err))
	}
}
