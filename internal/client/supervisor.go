package client

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
)

// Supervisor uses the same admin-only passthrough as the Home Assistant frontend.
type Supervisor struct{ WS WSCommander }

type AppRepository struct {
	Slug   string `json:"slug"`
	Source string `json:"source"`
}

type AppInfo struct {
	Slug       string          `json:"slug"`
	Boot       string          `json:"boot"`
	BootConfig string          `json:"boot_config"`
	Watchdog   bool            `json:"watchdog"`
	AutoUpdate bool            `json:"auto_update"`
	Protected  bool            `json:"protected"`
	Options    json.RawMessage `json:"options"`
	State      string          `json:"state"`
}

var SupervisorSlug = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)

func (s Supervisor) call(ctx context.Context, method, endpoint string, data map[string]any, result any) error {
	params := map[string]any{"method": method, "endpoint": endpoint, "timeout": nil}
	if data != nil {
		params["data"] = data
	}
	err := s.WS.Command(ctx, "supervisor/api", params, result)
	var wsErr *WSError
	if errors.As(err, &wsErr) {
		if wsErr.Code == "unknown_command" {
			return errors.New("app management requires Home Assistant with Supervisor and an admin token")
		}
		// Validation messages may echo passwords.
		if _, ok := data["options"]; ok {
			return errors.New("Supervisor rejected the app settings. Check the app options against its schema")
		}
	}
	return err
}

func (s Supervisor) Repositories(ctx context.Context) ([]AppRepository, error) {
	var store struct {
		Repositories []AppRepository `json:"repositories"`
	}
	if err := s.call(ctx, "get", "/store", nil, &store); err != nil {
		return nil, err
	}
	if store.Repositories == nil {
		return nil, errors.New("missing repositories in Supervisor store response")
	}
	return store.Repositories, nil
}

func (s Supervisor) AddRepository(ctx context.Context, source string) error {
	return s.call(ctx, "post", "/store/repositories", map[string]any{"repository": source}, nil)
}

func (s Supervisor) RemoveRepository(ctx context.Context, slug string) error {
	if !SupervisorSlug.MatchString(slug) {
		return errors.New("invalid repository slug")
	}
	return s.call(ctx, "delete", "/store/repositories/"+slug, nil, nil)
}

// Installed checks the list because the passthrough collapses missing apps and
// other Supervisor failures into the same WebSocket error code.
func (s Supervisor) Installed(ctx context.Context, slug string) (bool, error) {
	var list struct {
		Apps []struct {
			Slug string `json:"slug"`
		} `json:"addons"`
	}
	if err := s.call(ctx, "get", "/addons", nil, &list); err != nil {
		return false, err
	}
	if list.Apps == nil {
		return false, errors.New("missing addons in Supervisor response")
	}
	for _, app := range list.Apps {
		if app.Slug == slug {
			return true, nil
		}
	}
	return false, nil
}

func (s Supervisor) App(ctx context.Context, slug string) (AppInfo, error) {
	var info AppInfo
	err := s.call(ctx, "get", "/addons/"+slug+"/info", nil, &info)
	if err == nil && (info.Slug != slug || len(info.Options) == 0) {
		err = errors.New("incomplete Supervisor app information")
	}
	return info, err
}

func (s Supervisor) Install(ctx context.Context, slug string) error {
	return s.call(ctx, "post", "/store/addons/"+slug+"/install", nil, nil)
}

func (s Supervisor) Uninstall(ctx context.Context, slug string) error {
	return s.call(ctx, "post", "/addons/"+slug+"/uninstall", map[string]any{"remove_config": false}, nil)
}

func (s Supervisor) SetAppOptions(ctx context.Context, slug string, options map[string]any) error {
	return s.call(ctx, "post", "/addons/"+slug+"/options", options, nil)
}

func (s Supervisor) SetProtection(ctx context.Context, slug string, protected bool) error {
	return s.call(ctx, "post", "/addons/"+slug+"/security", map[string]any{"protected": protected}, nil)
}
