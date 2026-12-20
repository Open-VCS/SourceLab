package instanceconfig

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
)

func TestManagedRepositoryDeletionUsesLiveTOMLAndEnvironment(t *testing.T) {
	const env = "SOURCELAB_ALLOW_MANAGED_REPOSITORY_DELETION"
	path := filepath.Join(t.TempDir(), "sourcelab.toml")
	environment := map[string]string{}
	opt := Options{Getenv: func(key string) (string, bool) { v, ok := environment[key]; return v, ok }}
	m := open(t, path, opt)
	if !m.AllowManagedRepositoryDeletion() || !(*Manager)(nil).AllowManagedRepositoryDeletion() {
		t.Fatal("existing deployments should retain the default deletion behavior")
	}
	update := func(value string) error {
		_, err := m.Update(m.Snapshot().Revision, map[string]json.RawMessage{
			AllowManagedRepositoryDeletionKey: json.RawMessage(value),
		})
		return err
	}
	if err := update("false"); err != nil {
		t.Fatal(err)
	}
	if m.AllowManagedRepositoryDeletion() || open(t, path, opt).AllowManagedRepositoryDeletion() {
		t.Fatal("TOML policy was not persisted and enforced live")
	}
	environment[env] = "true"
	m = open(t, path, opt)
	if !m.AllowManagedRepositoryDeletion() || m.Configured(AllowManagedRepositoryDeletionKey) != false {
		t.Fatal("environment override did not preserve the saved TOML value")
	}
	if err := update("false"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("environment override did not lock the web setting: %v", err)
	}
}
