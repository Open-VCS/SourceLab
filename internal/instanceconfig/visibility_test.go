package instanceconfig

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"testing"
)

func TestDefaultRepositoryVisibilityChoicesPersistAndRespectEnvironment(t *testing.T) {
	const key = "repositories.default_visibility"
	const override = "SOURCELAB_DEFAULT_REPOSITORY_VISIBILITY"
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
