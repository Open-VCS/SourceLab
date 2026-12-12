package instanceconfig

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
)

func TestRepositoryTokenLifetimeUsesLiveTOMLAndEnvironmentPrecedence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "versionlab.toml")
	override := ""
	m := open(t, path, Options{Getenv: func(string) (string, bool) { return "", false }})
	opts := Options{Getenv: func(key string) (string, bool) {
		return override, key == "VERSIONLAB_REPOSITORY_TOKEN_MAX_DAYS" && override != ""
	}}
	if got := m.RepositoryTokenMaxDays(); got != 365 {
		t.Fatalf("default = %d", got)
	}
	update := func(value string) error {
		_, err := m.Update(m.Snapshot().Revision, map[string]json.RawMessage{RepositoryTokenMaxDaysKey: json.RawMessage(value)})
		return err
	}
	for _, bad := range []string{"0", "366", "2.5", "null"} {
		if err := update(bad); !errors.Is(err, ErrInvalid) {
			t.Fatalf("accepted %q: %v", bad, err)
		}
	}
	if err := update("7"); err != nil || m.RepositoryTokenMaxDays() != 7 {
		t.Fatalf("live config: %v, %d", err, m.RepositoryTokenMaxDays())
	}
	if actual := open(t, path, opts).RepositoryTokenMaxDays(); actual != 7 {
		t.Fatalf("reopened lifetime=%d", actual)
	}
	override = "2"
	m = open(t, path, opts)
	if m.RepositoryTokenMaxDays() != 2 || m.Configured(RepositoryTokenMaxDaysKey) != int64(7) {
		t.Fatal("environment override did not preserve TOML intent")
	}
	if err := update("3"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("edited an environment override: %v", err)
	}
}
