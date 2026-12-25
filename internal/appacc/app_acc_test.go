package appacc_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/toelke/terraform-provider-homeassistant/internal/acctest"
	"github.com/toelke/terraform-provider-homeassistant/internal/client"
)

const (
	appAddress  = "homeassistant_app.example"
	repoAddress = "homeassistant_app_repository.examples"
)

func TestAccAppHAOS(t *testing.T) {
	if os.Getenv("TF_ACC_HAOS_URL") == "" || os.Getenv("TF_ACC_HAOS_TOKEN") == "" {
		t.Skip("requires an isolated HAOS instance")
	}
	testApp(t, os.Getenv("TF_ACC_HAOS_URL"), os.Getenv("TF_ACC_HAOS_TOKEN"))
}

func testApp(t *testing.T, address, token string, extra ...resource.TestStep) {
	t.Helper()
	t.Setenv("HOMEASSISTANT_URL", address)
	t.Setenv("HOMEASSISTANT_TOKEN", token)
	t.Setenv("HOMEASSISTANT_TIMEOUT", "5m")
	base, err := url.Parse(address)
	if err != nil {
		t.Fatal(err)
	}
	c := client.New(client.Config{URL: base, Token: token, Timeout: time.Minute})
	t.Cleanup(func() { _ = c.WS.(io.Closer).Close() })
	supervisor := client.Supervisor{WS: c.WS}
	example, err := os.ReadFile("../../examples/resources/homeassistant_app/resource.tf")
	if err != nil {
		t.Fatal(err)
	}
	config := acctest.ProviderConfig + string(example)
	var appID, repoID string
	check := func(message string) resource.TestCheckFunc {
		return func(state *terraform.State) error {
			appID = state.RootModule().Resources[appAddress].Primary.ID
			repoID = state.RootModule().Resources[repoAddress].Primary.ID
			app, err := supervisor.App(t.Context(), appID)
			if err != nil {
				return err
			}
			var options struct {
				Message string `json:"message"`
			}
			if json.Unmarshal(app.Options, &options) != nil || options.Message != message || app.State != "stopped" || app.Boot != "manual" || app.Watchdog || app.AutoUpdate || !app.Protected {
				return fmt.Errorf("unexpected app settings or state for %s", appID)
			}
			return nil
		}
	}
	updated := strings.Replace(config, "Ready for manual start", "Updated", 1)
	steps := []resource.TestStep{
		{Config: config, Check: check("Ready for manual start")},
		{Config: updated, Check: check("Updated")},
		{ResourceName: repoAddress, ImportState: true, ImportStateVerify: true},
		{
			ResourceName: appAddress, ImportState: true, ImportStateVerify: true,
			// Import owns only the identity until the user configures settings.
			ImportStateVerifyIgnore: []string{"config", "boot", "auto_update", "protected", "watchdog"},
		},
	}
	for _, step := range extra {
		step.Config = updated
		steps = append(steps, step)
	}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps:                    steps,
		CheckDestroy: func(_ *terraform.State) error {
			installed, err := supervisor.Installed(t.Context(), appID)
			if err != nil {
				return err
			}
			if installed {
				return fmt.Errorf("app %s still installed", appID)
			}
			repos, err := supervisor.Repositories(t.Context())
			if err != nil {
				return err
			}
			for _, repo := range repos {
				if repo.Slug == repoID {
					return fmt.Errorf("repository %s still present", repoID)
				}
			}
			return nil
		},
	})
}
