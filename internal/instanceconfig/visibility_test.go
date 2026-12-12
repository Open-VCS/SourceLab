package instanceconfig

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestDefaultRepositoryVisibilityChoicesPersistAndRespectEnvironment(t *testing.T) {
	const key = "repositories.default_visibility"
	const override = "VERSIONLAB_DEFAULT_REPOSITORY_VISIBILITY"
	path := filepath.Join(t.TempDir(), "instance.toml")
	vars := map[string]string{}
	options := Options{Getenv: func(key string) (string, bool) {
		value, ok := vars[key]
		return value, ok
	}}
	field := func(m *Manager) State {
		t.Helper()
		for _, field := range m.Snapshot().Settings {
			if field.Key == key {
				return field
			}
		}
		t.Fatal("missing repository visibility setting")
		return State{}
	}
	m := open(t, path, options)
	if got := field(m); !slices.Equal(got.Choices, []string{"private", "public"}) || !got.Editable || got.Value != "private" {
		t.Fatalf("visibility controls: %+v", got)
	}
	change := func(m *Manager, value string) error {
		_, err := m.Update(m.Snapshot().Revision, map[string]json.RawMessage{key: jsonValue(value)})
		return err
	}
	if err := change(m, `"internal"`); !errors.Is(err, ErrInvalid) {
		t.Fatalf("invalid visibility was not rejected: %v", err)
	}
	if err := change(m, `"public"`); err != nil {
		t.Fatal(err)
	}
	doc, err := parseDocument(read(t, path))
	if err != nil {
		t.Fatal(err)
	}
	if m.Value(key) != "public" || doc.values[key] != "public" {
		t.Fatal("public visibility was not applied immediately and written to TOML")
	}
	if got := open(t, path, options).Value(key); got != "public" {
		t.Fatalf("reopened value = %v, want public", got)
	}
	vars[override] = "private"
	m = open(t, path, options)
	if got := field(m); got.Editable || got.Source != "environment" || got.Environment != override || got.Value != "private" {
		t.Fatalf("override metadata: %+v", got)
	}
	if err := change(m, `"public"`); !errors.Is(err, ErrInvalid) {
		t.Fatalf("environment override must be read-only: %v", err)
	}
	if got := m.Configured(key); got != "public" {
		t.Fatalf("override replaced the saved TOML value: %v", got)
	}
}

func TestLivePolicyReadDoesNotWaitForConfigurationWriter(t *testing.T) {
	m := open(t, filepath.Join(t.TempDir(), "instance.toml"), Options{})
	m.mu.Lock()
	read := make(chan any, 1)
	go func() { read <- m.Value(AllowUserPublicVisibilityKey) }()
	select {
	case actual := <-read:
		m.mu.Unlock()
		if actual != true {
			t.Fatalf("live default = %v", actual)
		}
	case <-time.After(time.Second):
		m.mu.Unlock()
		t.Fatal("live policy read blocked on the configuration writer lock")
	}
	if _, err := m.Update(m.Snapshot().Revision, map[string]json.RawMessage{AllowUserPublicVisibilityKey: jsonValue("false")}); err != nil {
		t.Fatal(err)
	}
	if actual := m.Value(AllowUserPublicVisibilityKey); actual != false {
		t.Fatalf("live policy after update = %v", actual)
	}
}

func TestPublicVisibilityPolicyUsesAuthoritativeEnvironmentOverride(t *testing.T) {
	const env = "VERSIONLAB_ALLOW_USER_PUBLIC_VISIBILITY"
	m := open(t, filepath.Join(t.TempDir(), "instance.toml"), Options{Getenv: func(key string) (string, bool) {
		return "false", key == env
	}})
	if configured, live := m.Configured(AllowUserPublicVisibilityKey), m.Value(AllowUserPublicVisibilityKey); configured != true || live != false {
		t.Fatalf("configured %v, live %v", configured, live)
	}
	for _, item := range m.Snapshot().Settings {
		if item.Key == AllowUserPublicVisibilityKey {
			if item.Editable || item.RestartRequired || item.Environment != env || item.Value != false {
				t.Fatalf("override metadata did not preserve source and live behavior: %+v", item)
			}
			return
		}
	}
	t.Fatal("missing public visibility policy in instance configuration schema")
}
