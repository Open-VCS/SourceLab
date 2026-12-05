package lore

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestUpstreamCLI(t *testing.T) {
	binary := os.Getenv("SOURCELAB_TEST_LORE")
	if binary == "" {
		t.Skip("set SOURCELAB_TEST_LORE to the upstream Lore executable")
	}
	cli, err := Open(binary)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	version, err := cli.Version(ctx)
	if err != nil || (version != "lore 0.15.0" && !strings.HasPrefix(version, "lore 0.15.0+")) {
		t.Fatalf("expected Lore v0.15.0, got %q (%v)", version, err)
	}
	t.Log(version)
	dir := t.TempDir()
	id, err := cli.Create(ctx, dir, "sourcelab-integration")
	if err != nil {
		t.Fatal(err)
	}
	if reopened, err := cli.ID(ctx, dir); err != nil || reopened != id {
		t.Fatalf("reopen returned %q (%v), want %q", reopened, err, id)
	}
	if history, err := cli.History(ctx, dir, 1); err != nil || history != "" {
		t.Fatalf("new repository history = %q (%v)", history, err)
	}
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("hello\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := cli.run(ctx, dir, "stage", "--", "README.md"); err != nil {
		t.Fatal(err)
	}
	if _, err := cli.run(ctx, dir, "commit", "--", "initial commit"); err != nil {
		t.Fatal(err)
	}
	if history, err := cli.History(ctx, dir, 1); err != nil || !strings.Contains(history, "initial commit") {
		t.Fatalf("committed repository history = %q (%v)", history, err)
	}
}
