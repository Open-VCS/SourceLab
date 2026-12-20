package instanceconfig

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"testing"
)

func TestRequiredRevisionChecksConfigPrecedence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sourcelab.toml")
	manager := open(t, path, Options{Getenv: func(string) (string, bool) { return "", false }})
	if checks := RequiredWebMergeChecks(manager); len(checks) != 0 {
		t.Fatalf("default checks = %v", checks)
	}
	update := func(raw string) error {
		_, err := manager.Update(manager.Snapshot().Revision, map[string]json.RawMessage{RequiredWebMergeChecksKey: json.RawMessage(raw)})
		return err
	}
	if err := update(`["ci/toml"]`); err != nil {
		t.Fatal(err)
	}
	for _, malformed := range []string{`["CI/invalid"]`, `["ci/repeated","ci/repeated"]`, `["ci//invalid"]`} {
		if err := update(malformed); !errors.Is(err, ErrInvalid) {
			t.Fatalf("invalid check policy %s accepted: %v", malformed, err)
		}
	}
	if checks := RequiredWebMergeChecks(manager); !slices.Equal(checks, []string{"ci/toml"}) {
		t.Fatalf("invalid writes changed TOML policy: %v", checks)
	}
	overridden := open(t, path, Options{Getenv: func(name string) (string, bool) {
		if name == "SOURCELAB_REQUIRED_WEB_MERGE_CHECKS" {
			return "ci/env,ci/extra", true
		}
		return "", false
	}})
	if checks := RequiredWebMergeChecks(overridden); !slices.Equal(checks, []string{"ci/env", "ci/extra"}) {
		t.Fatalf("environment override = %v", checks)
	}
	if stored, ok := overridden.Configured(RequiredWebMergeChecksKey).([]string); !ok || !slices.Equal(stored, []string{"ci/toml"}) {
		t.Fatalf("stored policy changed under override: %v", stored)
	}
}

func TestMergeSourceRetentionConfigPrecedence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sourcelab.toml")
	m := open(t, path, Options{Getenv: func(string) (string, bool) { return "", false }})
	if RetainMergeSourceBranch(m) {
		t.Fatal("default unexpectedly retains source branches")
	}
	if _, err := m.Update(m.Snapshot().Revision, map[string]json.RawMessage{RetainMergeSourceBranchKey: json.RawMessage("true")}); err != nil {
		t.Fatal(err)
	}
	if !RetainMergeSourceBranch(m) {
		t.Fatal("TOML change did not apply live")
	}
	override := open(t, path, Options{Getenv: func(name string) (string, bool) { return "false", name == "SOURCELAB_RETAIN_MERGE_SOURCE_BRANCH" }})
	if RetainMergeSourceBranch(override) || override.Configured(RetainMergeSourceBranchKey) != true {
		t.Fatal("environment override failed or changed the saved TOML")
	}
}
