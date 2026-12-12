package backup

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/store"
)

func TestCheckSQLRestoreTargetUsesRestoreInventory(t *testing.T) {
	cases := []struct {
		name      string
		tables    []string
		wantErr   string
		wantNoErr bool
		overwrite bool
	}{
		{
			name:      "empty",
			wantNoErr: true,
		},
		{
			name:    "partial source lab",
			tables:  []string{`CREATE TABLE users (id TEXT PRIMARY KEY)`},
			wantErr: "already contains 1 SourceLab tables (users)",
		},
		{
			name:    "legacy team schema",
			tables:  []string{`CREATE TABLE organisations (id TEXT PRIMARY KEY)`},
			wantErr: "already contains 1 SourceLab tables (organisations)",
		},
		{
			name:    "lore ledger only",
			tables:  []string{`CREATE TABLE seaql_migrations (version TEXT PRIMARY KEY)`},
			wantErr: "already contains 1 SourceLab tables (seaql_migrations)",
		},
		{
			name:      "unrelated table is ignored",
			tables:    []string{`CREATE TABLE unrelated_widgets (id TEXT PRIMARY KEY)`},
			wantNoErr: true,
		},
		{
			name:      "overwrite allows existing source lab tables",
			tables:    []string{`CREATE TABLE users (id TEXT PRIMARY KEY)`},
			overwrite: true,
			wantNoErr: true,
		},
	}

	ctx := context.Background()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			databaseURL := "sqlite://" + filepath.Join(t.TempDir(), "target.db")
			db, err := store.Open(ctx, databaseURL)
			if err != nil {
				t.Fatalf("Open: %v", err)
			}
			for _, statement := range tc.tables {
				if _, err := db.ExecContext(ctx, statement); err != nil {
					t.Fatalf("create fixture table: %v", err)
				}
			}
			if err := db.Close(); err != nil {
				t.Fatalf("Close: %v", err)
			}

			err = checkSQLRestoreTarget(ctx, databaseURL, tc.overwrite)
			if tc.wantNoErr {
				if err != nil {
					t.Fatalf("checkSQLRestoreTarget: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("checkSQLRestoreTarget = %v, want error containing %q", err, tc.wantErr)
			}
		})
	}
}
