package resources

import (
	"context"
	"encoding/json"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/toelke/terraform-provider-homeassistant/internal/client"
	"github.com/toelke/terraform-provider-homeassistant/internal/dyntype"
)

type (
	appResource struct{ supervisorResource }
	appModel    struct {
		ID         types.String  `tfsdk:"id"`
		Config     dyntype.Value `tfsdk:"config"`
		Boot       types.Bool    `tfsdk:"boot"`
		Watchdog   types.Bool    `tfsdk:"watchdog"`
		AutoUpdate types.Bool    `tfsdk:"auto_update"`
		Protected  types.Bool    `tfsdk:"protected"`
	}
)

func NewApp() resource.Resource { return &appResource{} }

func (r *appResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_app"
}

func (r *appResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Installs a Supervisor app (add-on). The provider leaves start, stop and restart to Home Assistant. Set boot to false to keep a newly installed app stopped across reboots. Omitted settings are unmanaged. For large downloads, use a separate provider alias with a longer timeout to isolate other resources from connection resets. If settings fail after installation, import the app by slug before retrying. Destroy uninstalls the app and requests retention of its public configuration folder. Private app data may be lost.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Required:      true,
				Description:   "Full app slug including repository prefix, e.g. `core_mosquitto`. Import by this slug. Changing it replaces the app.",
				Validators:    []validator.String{stringvalidator.RegexMatches(client.SupervisorSlug, "Use the full Supervisor app slug.")},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"config": schema.DynamicAttribute{
				Optional:    true,
				CustomType:  dyntype.Type{},
				Sensitive:   true,
				Description: "Complete app options object. Changes take effect on the next start. Sensitive values are still stored in state. Use `!secret name` references to Home Assistant secrets where supported.",
			},
			"boot":        schema.BoolAttribute{Optional: true, Description: "Start automatically at system boot. Apps marked manual_only only support false."},
			"watchdog":    schema.BoolAttribute{Optional: true, Description: "Enable the Supervisor watchdog."},
			"auto_update": schema.BoolAttribute{Optional: true, Description: "Enable automatic app updates."},
			"protected":   schema.BoolAttribute{Optional: true, Description: "Enable protection mode."},
		},
	}
}

func (m appModel) options(diags *diag.Diagnostics) json.RawMessage {
	if m.Config.IsNull() {
		return nil
	}
	raw, err := m.Config.JSON()
	if err != nil || len(raw) == 0 || raw[0] != '{' {
		diags.AddAttributeError(path.Root("config"), "Invalid app options", "Supply an object matching the app options schema.")
		return nil
	}
	return raw
}

func (r *appResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan appModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	options := plan.options(&resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	slug := plan.ID.ValueString()
	installed, err := r.supervisor.Installed(ctx, slug)
	if err != nil {
		resp.Diagnostics.AddError("Listing installed apps", client.ErrorDetail(err))
		return
	}
	if installed {
		resp.Diagnostics.AddError("App already installed", "Import the existing installation by slug "+slug+".")
		return
	}
	if err := r.supervisor.Install(ctx, slug); err != nil {
		resp.Diagnostics.AddError("Installing app", client.ErrorDetail(err)+" If the installation completed, import it by slug "+slug+".")
		return
	}
	r.apply(ctx, plan, options, resp.Private, &resp.Diagnostics)
	if !resp.Diagnostics.HasError() {
		resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
	}
	if resp.Diagnostics.HasError() {
		// Returning state with a create error can taint the app and uninstall it on retry.
		resp.State.RemoveResource(ctx)
		resp.Diagnostics.AddError("App installed but configuration incomplete", "Import the installed app by slug "+slug+" before retrying. Review the plan to finish configuration in place.")
	}
}

func (r *appResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var prior, plan appModel
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var options json.RawMessage
	if !plan.Config.Equal(prior.Config) {
		options = plan.options(&resp.Diagnostics)
	}
	if resp.Diagnostics.HasError() {
		return
	}
	r.apply(ctx, plan, options, resp.Private, &resp.Diagnostics)
	if !resp.Diagnostics.HasError() {
		resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
	}
}

func (m appModel) changes(info client.AppInfo, options json.RawMessage, diags *diag.Diagnostics) map[string]any {
	changes := map[string]any{}
	if options != nil {
		changes["options"] = options
	}
	if !m.Boot.IsNull() {
		boot := "manual"
		if m.Boot.ValueBool() {
			boot = "auto"
		}
		if info.BootConfig == "manual_only" {
			if m.Boot.ValueBool() {
				diags.AddAttributeError(path.Root("boot"), "Automatic boot unavailable", "This app only supports manual start.")
			}
		} else if info.Boot != boot {
			changes["boot"] = boot
		}
	}
	if !m.AutoUpdate.IsNull() && m.AutoUpdate.ValueBool() != info.AutoUpdate {
		changes["auto_update"] = m.AutoUpdate.ValueBool()
	}
	if !m.Watchdog.IsNull() && m.Watchdog.ValueBool() != info.Watchdog {
		changes["watchdog"] = m.Watchdog.ValueBool()
	}
	return changes
}

func (r *appResource) apply(ctx context.Context, plan appModel, options json.RawMessage, private privateSetter, diags *diag.Diagnostics) {
	slug := plan.ID.ValueString()
	info, err := r.supervisor.App(ctx, slug)
	if err != nil {
		diags.AddError("Reading app", client.ErrorDetail(err))
		return
	}
	changes := plan.changes(info, options, diags)
	if diags.HasError() {
		return
	}
	if len(changes) > 0 {
		if err := r.supervisor.SetAppOptions(ctx, slug, changes); err != nil {
			if options != nil {
				diags.AddAttributeError(path.Root("config"), "Saving app options", client.ErrorDetail(err))
			} else {
				diags.AddError("Saving app settings", client.ErrorDetail(err))
			}
			return
		}
	}
	if options != nil {
		stored, err := r.supervisor.App(ctx, slug)
		if err != nil {
			diags.AddError("Reading saved app options", client.ErrorDetail(err))
			return
		}
		if !appOptionsMatch(options, stored.Options) {
			diags.AddAttributeError(path.Root("config"), "Saved app options differ", "Supervisor returned different values for the requested options. Check for concurrent edits or schema conversions before retrying.")
			return
		}
		options = stored.Options
	}
	if !plan.Protected.IsNull() && plan.Protected.ValueBool() != info.Protected {
		if err := r.supervisor.SetProtection(ctx, slug, plan.Protected.ValueBool()); err != nil {
			diags.AddError("Setting app protection", client.ErrorDetail(err))
			return
		}
	}
	if options != nil {
		diags.Append(storeBaseline(ctx, private, options)...)
	}
}

// Supervisor can add top-level defaults. Verify every supplied key before
// accepting the full readback as the stored baseline (ADR-0023).
func appOptionsMatch(sent, saved json.RawMessage) bool {
	var want, got map[string]json.RawMessage
	if json.Unmarshal(sent, &want) != nil || json.Unmarshal(saved, &got) != nil || want == nil || got == nil {
		return false
	}
	for key, value := range want {
		if equal, err := dyntype.SemanticallyEqualJSON(value, got[key]); err != nil || !equal {
			return false
		}
	}
	return true
}

func (r *appResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state appModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	slug := state.ID.ValueString()
	installed, err := r.supervisor.Installed(ctx, slug)
	if err != nil {
		resp.Diagnostics.AddError("Listing installed apps", client.ErrorDetail(err))
		return
	}
	if !installed {
		resp.State.RemoveResource(ctx)
		return
	}
	info, err := r.supervisor.App(ctx, slug)
	if err != nil {
		resp.Diagnostics.AddError("Reading app", client.ErrorDetail(err))
		return
	}
	if !state.Boot.IsNull() {
		state.Boot = types.BoolValue(info.Boot == "auto")
	}
	if !state.AutoUpdate.IsNull() {
		state.AutoUpdate = types.BoolValue(info.AutoUpdate)
	}
	if !state.Watchdog.IsNull() {
		state.Watchdog = types.BoolValue(info.Watchdog)
	}
	if !state.Protected.IsNull() {
		state.Protected = types.BoolValue(info.Protected)
	}
	if !state.Config.IsNull() {
		baseline, diags := storedBaseline(ctx, req.Private)
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		state.Config, err = refreshedConfig(state.Config, info.Options, baseline)
		if err != nil {
			resp.Diagnostics.AddError("Reading app options", "Unable to decode the saved app options.")
			return
		}
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *appResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state appModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	slug := state.ID.ValueString()
	installed, err := r.supervisor.Installed(ctx, slug)
	if err == nil && installed {
		err = r.supervisor.Uninstall(ctx, slug)
	}
	if err != nil {
		resp.Diagnostics.AddError("Uninstalling app", client.ErrorDetail(err))
	}
}
