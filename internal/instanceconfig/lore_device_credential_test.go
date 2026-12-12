package instanceconfig

import (
	"encoding/json"
	"path/filepath"
	"testing"
	"time"
)

func TestLoreDeviceCredentialLifetimeIsLiveAndRespectsEnvironment(t *testing.T) {
	path := filepath.Join(t.TempDir(), "versionlab.toml")
	open := func(override string) *Manager {
		t.Helper()
		m, err := Open(path, Options{Getenv: func(key string) (string, bool) {
			return override, override != "" && key == "VERSIONLAB_LORE_DEVICE_CREDENTIAL_LIFETIME_HOURS"
		}})
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	m := open("")
	if got := m.LoreDeviceCredentialLifetime(); got != 24*time.Hour {
		t.Fatalf("default duration = %s", got)
	}
	set := func(hours string) error {
		_, err := m.Update(m.Snapshot().Revision, map[string]json.RawMessage{
			LoreDeviceCredentialLifetimeKey: json.RawMessage(hours),
		})
		return err
	}
	if set("0") == nil || set("169") == nil {
		t.Fatal("invalid lifetime accepted")
	}
	if err := set("3"); err != nil {
		t.Fatal(err)
	}
	if got := m.LoreDeviceCredentialLifetime(); got != 3*time.Hour {
		t.Fatalf("live duration = %s", got)
	}
	if got := open("168").LoreDeviceCredentialLifetime(); got != 168*time.Hour {
		t.Fatalf("environment duration = %s", got)
	}
	if got := open("").LoreDeviceCredentialLifetime(); got != 3*time.Hour {
		t.Fatalf("saved duration = %s", got)
	}
}
