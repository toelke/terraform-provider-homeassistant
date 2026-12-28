package client

import (
	"strings"
	"testing"
)

func TestSupervisorOptionsRedacted(t *testing.T) {
	ha := newFakeHA(t, func(_ int32, s *fakeSession) {
		msg := s.read()
		if msg["type"] != "supervisor/api" || msg["endpoint"] != "/addons/core_test/options" || msg["method"] != "post" {
			t.Error("wrong Supervisor request")
		}
		s.fail(msg, "unknown_error", "password hunter2 rejected")
	})
	supervisor := Supervisor{WS: ha.client(t, testToken)}
	err := supervisor.SetAppOptions(t.Context(), "core_test", map[string]any{"options": map[string]any{"password": "hunter2"}})
	if err == nil || strings.Contains(err.Error(), "hunter2") {
		t.Fatal("expected redacted options error")
	}
}
