# Supervisor apps

The two resources use the admin user's token and the `supervisor/api` WebSocket
command. Only operations on these resources require Supervisor. Set the provider
`timeout` long enough to clone the repository and download the app image, for
example `5m`. A timeout can leave an installation in progress. Check the store
before retrying and import by slug if it completed. A command timeout closes
the shared WebSocket (ADR-0004). To isolate unrelated operations, assign both
app resources to a separate provider alias with a suitable timeout.

## homeassistant_app_repository

`url` is the Git URL without whitespace, including an optional `#branch`. The provider looks up the
source in the store and records the Supervisor repository slug as `id`. Import by
slug. A new URL replaces the repository. Supervisor blocks removal while apps
from it are installed. Reference the repository ID in the app slug to establish
the dependency in both directions.

## homeassistant_app

`id` is the full app slug, including the repository prefix. Import by slug.
Changing the slug replaces the installation. Creation fails for an already
installed app. Destroy uninstalls the app with `remove_config = false` to retain
the public configuration folder. Uninstall can delete private app data.

If configuration fails after installation, Create returns an error without
recording a tainted installation. Import the app by slug, then plan and apply
the remaining settings in place.

All other attributes are optional. Omitting an attribute relinquishes management
of it. Import starts with just the identity. The next apply sets the attributes
declared in configuration.

- `config` is the complete options object. It uses semantic equality and the
  stored baseline (ADR-0023). Before recording the baseline, the provider
  verifies each supplied top-level value against the immediate readback.
  Supervisor may add top-level defaults. Options are sensitive and stored in state. Prefer
  Home Assistant `!secret name` references where supported.
- `boot` maps true to `auto` and false to `manual`. For `manual_only` apps false
  requires no write and true is an error.
- `watchdog` and `auto_update` control the Supervisor watchdog and automatic updates.
- `protected` controls protection mode through the app security endpoint.

The provider leaves a fresh install stopped and never issues start, stop or
restart commands (ADR-0012). Options take effect at the next start. A manual
start or stop causes no drift. Set `boot = false` to prevent automatic startup
after a reboot.
