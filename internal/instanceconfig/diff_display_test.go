package instanceconfig

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
)

func TestDiffDisplayLimitsValidationAndEnvironmentPrecedence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "versionlab.toml")
	env := map[string]string{}
	options := Options{Getenv: func(key string) (string, bool) {
		value, ok := env[key]
		return value, ok
	}}
	m := open(t, path, options)
	if got := m.DiffDisplayLimits(); got != (DiffDisplayLimits{}) {
		t.Fatalf("default diff limits = %+v", got)
	}
	for _, key := range []string{DiffMaxPatchBytesKey, DiffMaxFilesKey, DiffMaxLinesKey} {
		for _, bad := range []string{"-1", "16777217", "1.5", "null"} {
			if _, err := m.Update(m.Snapshot().Revision, map[string]json.RawMessage{key: json.RawMessage(bad)}); !errors.Is(err, ErrInvalid) {
				t.Fatalf("accepted %s=%s: %v", key, bad, err)
			}
		}
	}
	if _, err := m.Update(m.Snapshot().Revision, map[string]json.RawMessage{
		DiffMaxPatchBytesKey: json.RawMessage("256"),
		DiffMaxFilesKey:      json.RawMessage("10"),
		DiffMaxLinesKey:      json.RawMessage("50"),
	}); err != nil {
		t.Fatal(err)
	}
	if got := m.DiffDisplayLimits(); got != (DiffDisplayLimits{PatchBytes: 256, Files: 10, Lines: 50}) {
		t.Fatalf("live diff limits = %+v", got)
	}
	env["VERSIONLAB_DIFF_MAX_LINES"] = "8"
	m = open(t, path, options)
	if got := m.DiffDisplayLimits(); got != (DiffDisplayLimits{PatchBytes: 256, Files: 10, Lines: 8}) || m.Configured(DiffMaxLinesKey) != int64(50) {
		t.Fatalf("environment overrides must not rewrite saved configuration: %+v", got)
	}
	if _, err := m.Update(m.Snapshot().Revision, map[string]json.RawMessage{
		DiffMaxLinesKey: json.RawMessage("7"),
	}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("allowed web update of an environment override: %v", err)
	}
}
