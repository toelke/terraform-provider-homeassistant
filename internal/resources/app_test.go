package resources

import (
	"encoding/json"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/diag"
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
