package resources

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/toelke/terraform-provider-homeassistant/internal/client"
)

func TestAppChanges(t *testing.T) {
	var diags diag.Diagnostics
	info := client.AppInfo{Boot: "auto", Watchdog: true, AutoUpdate: true}
	model := appModel{Boot: types.BoolValue(false), Watchdog: types.BoolValue(false)}
	changes := model.changes(info, json.RawMessage(`{"message":"ready"}`), &diags)
	if diags.HasError() || len(changes) != 3 || changes["boot"] != "manual" || changes["watchdog"] != false || changes["options"] == nil {
		t.Fatalf("unexpected changes %v, %v", changes, diags)
	}
	info.BootConfig = "manual_only"
	info.Watchdog = false
	if got := model.changes(info, nil, &diags); len(got) != 0 || diags.HasError() {
		t.Fatalf("manual only: %v %v", got, diags)
	}
	model.Boot = types.BoolValue(true)
	model.changes(info, nil, &diags)
	if !diags.HasError() {
		t.Fatal("expected manual_only diagnostic")
	}
}

func TestAppRepositoryURL(t *testing.T) {
	var resp resource.SchemaResponse
	NewAppRepository().Schema(t.Context(), resource.SchemaRequest{}, &resp)
	attr := resp.Schema.Attributes["url"].(schema.StringAttribute)
	const url = "https://example.org/apps#branch"
	for input, valid := range map[string]bool{url: true, " " + url: false, url + "\n": false, url + "\u00a0": false, "": false} {
		var result validator.StringResponse
		for _, v := range attr.Validators {
			v.ValidateString(t.Context(), validator.StringRequest{ConfigValue: types.StringValue(input)}, &result)
		}
		if result.Diagnostics.HasError() == valid {
			t.Errorf("validation of %q: %v", input, result.Diagnostics)
		}
	}
}

func TestAppOptionsMatch(t *testing.T) {
	const sent = `{"nested":{"n":1},"value":null}`
	for saved, want := range map[string]bool{
		`{"value":null,"nested":{"n":1.0},"default":true}`: true,
		`{"nested":{"n":1}}`:              false,
		`{"nested":{"n":2},"value":null}`: false,
		`null`:                            false,
	} {
		if appOptionsMatch([]byte(sent), []byte(saved)) != want {
			t.Errorf("unexpected match result for %s", saved)
		}
	}
}

type conflictingApp struct{ installed, saved bool }

func (f *conflictingApp) Command(_ context.Context, _ string, params map[string]any, result any) error {
	switch params["endpoint"] {
	case "/addons":
		return jsonReply(map[string]any{"addons": []any{}}, result)
	case "/store/addons/core_test/install":
		f.installed = true
	case "/addons/core_test/info":
		return jsonReply(map[string]any{"slug": "core_test", "options": map[string]string{"message": "external edit"}}, result)
	case "/addons/core_test/options":
		f.saved = true
	default:
		return fmt.Errorf("unexpected command %v", params["endpoint"])
	}
	return nil
}

func TestAppCreateConflictingReadback(t *testing.T) {
	f := &conflictingApp{}
	r := &appResource{}
	r.supervisor.WS = f
	m := appModel{ID: types.StringValue("core_test"), Config: mustDyn(t, `{"message":"requested"}`), Protected: types.BoolValue(true)}
	planned := stateOf(t, r, m)
	// Even if state contains the proposed values, a failed create must leave it null.
	resp := resource.CreateResponse{State: planned}
	r.Create(t.Context(), resource.CreateRequest{Plan: tfsdk.Plan(planned)}, &resp)
	errs := resp.Diagnostics.Errors()
	if !f.installed || !f.saved || !resp.State.Raw.IsNull() || len(errs) != 2 || errs[0].Summary() != "Saved app options differ" || !strings.Contains(errs[1].Detail(), "Import the installed app by slug core_test") {
		t.Fatalf("unexpected state or diagnostics: %v", errs)
	}
}
