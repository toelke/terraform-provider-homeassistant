package appacc_test

import (
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

func TestAccAppSupervisor(t *testing.T) {
	var mu sync.Mutex
	var source string
	var app map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := websocket.Accept(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer func() { _ = ws.CloseNow() }()
		ctx := r.Context()
		var auth map[string]any
		if wsjson.Write(ctx, ws, map[string]string{"type": "auth_required"}) != nil || wsjson.Read(ctx, ws, &auth) != nil || wsjson.Write(ctx, ws, map[string]string{"type": "auth_ok"}) != nil {
			return
		}
		for {
			var cmd struct {
				ID       int            `json:"id"`
				Type     string         `json:"type"`
				Method   string         `json:"method"`
				Endpoint string         `json:"endpoint"`
				Data     map[string]any `json:"data"`
			}
			if wsjson.Read(ctx, ws, &cmd) != nil {
				return
			}
			if cmd.Type != "supervisor/api" {
				t.Error(cmd.Type)
				return
			}
			mu.Lock()
			var result any
			switch cmd.Method + " " + cmd.Endpoint {
			case "get /store":
				repos := []any{}
				if source != "" {
					repos = append(repos, map[string]string{"slug": "abc123", "source": source})
				}
				result = map[string]any{"repositories": repos}
			case "post /store/repositories":
				source, _ = cmd.Data["repository"].(string)
			case "get /addons":
				apps := []any{}
				if app != nil {
					apps = append(apps, app)
				}
				result = map[string]any{"addons": apps}
			case "post /store/addons/abc123_example/install":
				app = map[string]any{"slug": "abc123_example", "state": "stopped", "boot": "auto", "options": map[string]any{}, "watchdog": true, "auto_update": true, "protected": false}
			case "get /addons/abc123_example/info":
				result = app
			case "post /addons/abc123_example/options", "post /addons/abc123_example/security":
				for k, v := range cmd.Data {
					app[k] = v
				}
				if options, ok := app["options"].(map[string]any); ok {
					options["default"] = true
				}
			case "post /addons/abc123_example/uninstall":
				app = nil
			case "delete /store/repositories/abc123":
				if app != nil {
					t.Error("removed repository before app")
				}
				source = ""
			default:
				t.Errorf("unexpected operation %s %s", cmd.Method, cmd.Endpoint)
			}
			err = wsjson.Write(ctx, ws, map[string]any{"id": cmd.ID, "type": "result", "success": true, "result": result})
			mu.Unlock()
			if err != nil {
				return
			}
		}
	}))
	defer server.Close()
	testApp(t, server.URL, "test",
		resource.TestStep{
			PreConfig: func() {
				mu.Lock()
				defer mu.Unlock()
				app["state"] = "started"
			},
			ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}},
		},
		resource.TestStep{
			PreConfig: func() {
				mu.Lock()
				defer mu.Unlock()
				app["boot"] = "auto"
				app["options"] = map[string]any{"message": "external edit"}
			},
			ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectNonEmptyPlan()}},
		},
	)
}
