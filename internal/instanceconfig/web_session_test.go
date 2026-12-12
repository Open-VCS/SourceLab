package instanceconfig

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
)

func TestWebSessionLifetimeIsValidatedLiveAndEnvironmentOwned(t *testing.T) {
	const override = "VERSIONLAB_WEB_SESSION_LIFETIME_MINUTES"
	values := map[string]string{}
	options := Options{Getenv: func(key string) (string, bool) { value, found := values[key]; return value, found }}
	path := filepath.Join(t.TempDir(), "instance.toml")
	m := open(t, path, options)
	field := func() State {
		t.Helper()
		for _, field := range m.Snapshot().Settings {
			if field.Key == WebSessionLifetimeKey {
				return field
			}
		}
		t.Fatal("missing session lifetime setting")
		return State{}
	}
	if got := field(); !got.Editable || got.RestartRequired || got.RestartPending || got.Value != int64(43_200) {
		t.Fatalf("unexpected default: %+v", got)
	}
	set := func(input string) error {
		_, err := m.Update(m.Snapshot().Revision, map[string]json.RawMessage{WebSessionLifetimeKey: json.RawMessage(input)})
		return err
	}
	for _, input := range []string{"0", "4", "43201", "5.5", `"5"`} {
		if err := set(input); !errors.Is(err, ErrInvalid) {
			t.Fatalf("session policy %s: got %v, want invalid", input, err)
		}
	}
	if err := set("60"); err != nil {
		t.Fatal(err)
	}
	if got := field(); got.RestartPending || got.Value != int64(60) {
		t.Fatalf("setting did not apply live: %+v", got)
	}
	if got := open(t, path, options).Value(WebSessionLifetimeKey); got != int64(60) {
		t.Fatalf("TOML value does not persist: %v", got)
	}
	values[override] = "15"
	m = open(t, path, options)
	if got := field(); got.Editable || got.Source != "environment" || got.Environment != override || got.Value != int64(15) {
		t.Fatalf("incorrect override metadata: %+v", got)
	}
	if got := m.Configured(WebSessionLifetimeKey); got != int64(60) {
		t.Fatalf("environment altered the persisted value: %v", got)
	}
	if err := set("120"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("environment-owned setting was editable: %v", err)
	}
	values[override] = "4"
	if _, err := Open(path, options); err == nil {
		t.Fatal("startup accepted an invalid environment lifetime")
	}
}
