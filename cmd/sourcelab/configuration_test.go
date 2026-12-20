package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/instance"
	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/store"
)

func TestProductionConfigMigratesLegacyPolicyAndRetainsDatabase(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "sourcelab.toml")
	databaseURL := "sqlite://" + filepath.Join(dir, "legacy.db") + "?mode=rwc"
	t.Setenv("SOURCELAB_DATABASE_URL", databaseURL)
	db, err := openMigratedDatabase(ctx, config{databaseURL: databaseURL})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	orm, err := store.OpenGORMFromDB(db)
	if err != nil {
		t.Fatal(err)
	}
	legacy := instance.Settings{
		InstanceName: "Legacy Forge", AllowPublicRegistration: false,
		RequireAuthentication: true, DefaultRepositoryVisibility: "public",
	}
	if err := instance.SaveSettings(ctx, orm, legacy); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO users (id, username, email, password_hash, created_at, is_admin)
		VALUES (?, ?, ?, ?, ?, ?)`,
		"00000000-0000-4000-8000-000000000035", "legacy", "legacy@example.test", "pre-upgrade-hash", "2026-01-01T00:00:00Z", true); err != nil {
		t.Fatal(err)
	}
	// An existing operator's policy wins over the DB for keys already present.
	const annotated = "[instance]\n# Retain this operator note.\nname = 'Configured Forge' # Existing TOML wins\n"
	if err := os.WriteFile(path, []byte(annotated), 0600); err != nil {
		t.Fatal(err)
	}
	restart := func() (config, error) {
		early, err := instanceconfig.Open(path, instanceconfig.Options{ReadOnly: true})
		if err != nil {
			return config{}, err
		}
		return reconcileConfiguration(ctx, db, configFromManager(early, path), io.Discard)
	}
	configured, err := restart()
	if err != nil {
		t.Fatal(err)
	}
	manager := configured.configuration
	got, err := instance.Policy(ctx, orm, manager)
	if err != nil {
		t.Fatal(err)
	}
	legacy.InstanceName = "Configured Forge"
	if got != legacy {
		t.Fatalf("migrated policy = %+v; expected %+v", got, legacy)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), annotated) {
		t.Fatal("legacy migration rewrote the operator's TOML/comment")
	}
	var passwordHash string
	if err := db.QueryRow(`SELECT password_hash FROM users WHERE username = 'legacy'`).Scan(&passwordHash); err != nil || passwordHash != "pre-upgrade-hash" {
		t.Fatalf("legacy account did not survive: %v", err)
	}
	if _, err := manager.Update(manager.Snapshot().Revision, map[string]json.RawMessage{
		instance.ConfigInstanceName: json.RawMessage(`"Renamed in admin"`),
	}); err != nil {
		t.Fatal(err)
	}
	// The archived DB settings are not authoritative after import, even if
	// an older tool changes them.
	legacy.AllowPublicRegistration = true
	if err := instance.SaveSettings(ctx, orm, legacy); err != nil {
		t.Fatal(err)
	}
	reopened, err := restart()
	if err != nil {
		t.Fatal(err)
	}
	got, err = instance.Policy(ctx, orm, reopened.configuration)
	if err != nil {
		t.Fatal(err)
	}
	if got.InstanceName != "Renamed in admin" || got.AllowPublicRegistration || !got.RequireAuthentication {
		t.Fatalf("restart did not retain TOML policy: %+v", got)
	}

	gate := authenticationGate(db, reopened.configuration)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	for _, tc := range []struct {
		path string
		want int
	}{
		{"/api/v1/repos", http.StatusUnauthorized},
		{"/api/v1/instance", http.StatusNoContent},
	} {
		w := httptest.NewRecorder()
		gate.ServeHTTP(w, httptest.NewRequest("GET", tc.path, nil))
		if w.Code != tc.want {
			t.Errorf("%s: got %d, want %d", tc.path, w.Code, tc.want)
		}
	}
	lost := filepath.Join(dir, "saved.toml")
	if err := os.Rename(path, lost); err != nil {
		t.Fatal(err)
	}
	if _, err := restart(); err == nil || !strings.Contains(err.Error(), "missing after migration") {
		t.Fatalf("lost configuration should fail closed, got %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("missing configuration was silently recreated")
	}
}

func TestProductionConfigGeneratesOnFreshDB(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "sourcelab.toml")
	databaseURL := "sqlite://" + filepath.Join(dir, "fresh.db") + "?mode=rwc"
	t.Setenv("SOURCELAB_DATABASE_URL", databaseURL)
	db, err := openMigratedDatabase(ctx, config{databaseURL: databaseURL})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	early, err := instanceconfig.Open(path, instanceconfig.Options{ReadOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	configured, err := reconcileConfiguration(ctx, db, configFromManager(early, path), io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) == 0 || strings.Contains(string(data), databaseURL) {
		t.Fatal("unexpected first-start file or persisted database override")
	}
	snapshot := configured.configuration.Snapshot()
	if len(snapshot.Settings) != len(instanceconfig.Schema) {
		t.Fatalf("first-start schema incomplete: %d of %d settings", len(snapshot.Settings), len(instanceconfig.Schema))
	}
}

func TestCommittedConfigurationExamplesMatchSchema(t *testing.T) {
	for _, tc := range []struct {
		file     string
		generate func() ([]byte, error)
	}{
		{"sourcelab.example.toml", instanceconfig.Example},
		{"sourcelab.container.example.toml", instanceconfig.ContainerExample},
	} {
		t.Run(tc.file, func(t *testing.T) {
			data, err := tc.generate()
			if err != nil {
				t.Fatal(err)
			}
			golden, err := os.ReadFile(filepath.Join("..", "..", "config", tc.file))
			if err != nil {
				t.Fatal(err)
			}
			if string(data) != string(golden) {
				t.Fatalf("%s is stale: regenerate with sourcelab config-example", tc.file)
			}
		})
	}
}
