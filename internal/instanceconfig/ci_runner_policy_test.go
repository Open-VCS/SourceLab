package instanceconfig

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
)

func TestCIRunnerClaimsPolicyEnvironmentOverride(t *testing.T) {
	const env = "SOURCELAB_CI_RUNNER_CLAIMS_ENABLED"
	file := filepath.Join(t.TempDir(), "sourcelab.toml")
	cfg, err := Open(file, Options{Getenv: func(name string) (string, bool) {
		if name == env {
			return "false", true
		}
		return "", false
	}})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Value(CIRunnerClaimsEnabledKey) != false {
		t.Fatal("environment override did not pause claims")
	}
	for _, setting := range cfg.Snapshot().Settings {
		if setting.Key == CIRunnerClaimsEnabledKey {
			if setting.Source != "environment" || setting.Editable || setting.ReadOnlyReason == "" || setting.RestartRequired {
				t.Fatalf("wrong override metadata: %+v", setting)
			}
			_, err := cfg.Update(cfg.Snapshot().Revision, map[string]json.RawMessage{CIRunnerClaimsEnabledKey: json.RawMessage("true")})
			if !errors.Is(err, ErrInvalid) || cfg.Value(CIRunnerClaimsEnabledKey) != false {
				t.Fatalf("web edit bypassed the environment override: %v", err)
			}
			return
		}
	}
	t.Fatal("CI runner claim policy missing from the settings schema")
}
