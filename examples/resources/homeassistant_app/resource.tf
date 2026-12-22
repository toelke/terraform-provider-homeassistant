resource "homeassistant_app_repository" "examples" {
  url = "https://github.com/home-assistant/apps-example"
}

resource "homeassistant_app" "example" {
  id          = "${homeassistant_app_repository.examples.id}_example"
  boot        = false
  watchdog    = false
  auto_update = false
  protected   = true

  config = {
    message = "Ready for manual start"
  }
}
