package instanceconfig

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
)

func TestPasswordPolicyResolvesEnvironmentAndRejectsInvalidBounds(t *testing.T) {
	path := filepath.Join(t.TempDir(), "versionlab.toml")
	noEnv := Options{Getenv: func(string) (string, bool) { return "", false }}
	manager := open(t, path, noEnv)
	if manager.MinimumPasswordLength() != DefaultMinimumPasswordLength {
		t.Fatal("wrong password minimum for fresh instance")
	}
	for _, value := range []string{"7", "129", `"12"`} {
		if _, err := manager.Update(manager.Snapshot().Revision, map[string]json.RawMessage{MinimumPasswordLengthKey: json.RawMessage(value)}); !errors.Is(err, ErrInvalid) {
			t.Fatalf("invalid password minimum accepted: %v", err)
		}
	}
	if _, err := manager.Update(manager.Snapshot().Revision, map[string]json.RawMessage{MinimumPasswordLengthKey: json.RawMessage("18")}); err != nil {
		t.Fatal(err)
	}
	effective := open(t, path, Options{Getenv: func(name string) (string, bool) {
		return "24", name == "VERSIONLAB_MINIMUM_PASSWORD_LENGTH"
	}})
	if manager.MinimumPasswordLength() != 18 || effective.MinimumPasswordLength() != 24 || effective.Configured(MinimumPasswordLengthKey) != int64(18) {
		t.Fatal("environment should override TOML without rewriting it")
	}
}
