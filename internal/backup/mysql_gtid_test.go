package backup

import (
	"context"
	"io"
	"slices"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/store"
)

type mysqlFlavorRunner struct {
	fakeRunner
	banner string
}

func (r *mysqlFlavorRunner) Run(ctx context.Context, name string, args, env []string, in io.Reader, out, stderr io.Writer) error {
	if slices.Equal(args, []string{"--version"}) {
		_, err := io.WriteString(out, r.banner)
		return err
	}
	return r.fakeRunner.Run(ctx, name, args, env, in, out, stderr)
}

// No external package objects are required to reproduce the issue.
func TestSingleSchemaDumpNeverExportsServerWideGTIDs(t *testing.T) {
	for _, tc := range []struct {
		name, banner string
		oracle       bool
	}{
		{"oracle", "mysqldump Ver 8.4.9 for Linux", true},
		{"mariadb-alias", "mysqldump from 11.8.9-MariaDB", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := &mysqlFlavorRunner{fakeRunner: fakeRunner{tools: map[string]string{"mysqldump": "/fixture/mysqldump"}}, banner: tc.banner}
			_, err := dumpDatabase(context.Background(), store.DialectMySQL, "mysql://user@127.0.0.1:3337/drill", t.TempDir(), r)
			if err != nil {
				t.Fatal(err)
			}
			if len(r.calls) != 1 {
				t.Fatalf("expected one dump, got %d", len(r.calls))
			}
			if disabled := slices.Contains(r.calls[0].args, "--set-gtid-purged=OFF"); disabled != tc.oracle {
				t.Fatalf("Oracle-specific GTID suppression = %v, want %v for %s", disabled, tc.oracle, tc.name)
			}
		})
	}
}
