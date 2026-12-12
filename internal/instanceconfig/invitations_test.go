package instanceconfig

import (
	"encoding/json"
	"path/filepath"
	"testing"
	"time"
)

func TestRegistrationInvitationLifetimeEnvironmentAndPersistence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "versionlab.toml")
	open := func(override string) *Manager {
		t.Helper()
		m, err := Open(path, Options{Getenv: func(key string) (string, bool) {
			return override, override != "" && key == "VERSIONLAB_REGISTRATION_INVITATION_LIFETIME_HOURS"
		}})
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	m := open("")
	if m.RegistrationInvitationLifetime() != 24*time.Hour {
		t.Fatal("unexpected registration invitation default")
	}
	if _, err := m.Update(m.Snapshot().Revision, map[string]json.RawMessage{
		RegistrationInvitationLifetimeKey: json.RawMessage("12"),
	}); err != nil {
		t.Fatal(err)
	}
	if got := open("1").RegistrationInvitationLifetime(); got != time.Hour {
		t.Fatalf("environment override not applied: %s", got)
	}
	if got := open("").RegistrationInvitationLifetime(); got != 12*time.Hour {
		t.Fatalf("saved value did not survive restart and environment override: %s", got)
	}
}
