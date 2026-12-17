package instanceconfig

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRepositoryWorkItemsPerPageLiveSetting(t *testing.T) {
	const envKey = "SOURCELAB_REPOSITORY_WORK_ITEMS_PER_PAGE"
	path := filepath.Join(t.TempDir(), "sourcelab.toml")
	env := map[string]string{}
	options := Options{Getenv: func(key string) (string, bool) {
		value, ok := env[key]
		return value, ok
	}}
	m := open(t, path, options)
	if got := m.RepositoryWorkItemsPerPage(); got != 20 {
		t.Fatalf("default page size = %d, want 20", got)
	}
	update := func(value string) error {
		_, err := m.Update(m.Snapshot().Revision, map[string]json.RawMessage{RepositoryWorkItemsPerPageKey: json.RawMessage(value)})
		return err
	}
	for _, value := range []string{"0", "-1", "101", "1.5", "null"} {
		if err := update(value); !errors.Is(err, ErrInvalid) {
			t.Errorf("accepted invalid page size %s: %v", value, err)
		}
	}
	if err := update("12"); err != nil {
		t.Fatal(err)
	}
	if got := m.RepositoryWorkItemsPerPage(); got != 12 {
		t.Errorf("valid setting not available without a restart: %d", got)
	}
	raw, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(raw), "work_items_per_page = 12") {
		t.Fatalf("setting not saved in TOML: %v", err)
	}
	env[envKey] = "30"
	m = open(t, path, options)
	if got := m.RepositoryWorkItemsPerPage(); got != 30 || m.Configured(RepositoryWorkItemsPerPageKey) != int64(12) {
		t.Errorf("environment override not effective or changed saved value: %v", got)
	}
	if err := update("15"); !errors.Is(err, ErrInvalid) {
		t.Errorf("editable despite environment override: %v", err)
	}
}
