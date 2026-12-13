package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
)

func TestDatabaseMigrationTimeoutUsesInstanceConfig(t *testing.T) {
	const envKey = "SOURCELAB_DATABASE_MIGRATION_TIMEOUT_SECONDS"
	path := filepath.Join(t.TempDir(), "sourcelab.toml")
	for _, tc := range []struct {
		name, toml, env string
		want            time.Duration
	}{
		{name: "existing installation without setting", toml: "[database]\n", want: 120 * time.Second},
		{name: "TOML", toml: "[database]\nmigration_timeout_seconds = 75\n", want: 75 * time.Second},
		{name: "environment override", toml: "[database]\nmigration_timeout_seconds = 75\n", env: "150", want: 150 * time.Second},
		{name: "rejects out of range", toml: "[database]\n", env: "0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.WriteFile(path, []byte(tc.toml), 0o600); err != nil {
				t.Fatal(err)
			}
			manager, err := instanceconfig.Open(path, instanceconfig.Options{ReadOnly: true, Getenv: func(key string) (string, bool) {
				return tc.env, tc.env != "" && key == envKey
			}})
			if tc.want == 0 {
				if err == nil {
					t.Fatal("accepted an invalid migration budget")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got := configFromManager(manager, path).databaseMigrationTimeout; got != tc.want {
				t.Fatalf("database migration timeout = %s, want %s", got, tc.want)
			}
		})
	}
}
