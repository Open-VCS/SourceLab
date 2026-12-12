package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-VCS/VersionLab/internal/store"
)

func TestParseCommandFlags(t *testing.T) {
	var dryRun, overwrite bool
	positional, help, err := parseCommandFlags(
		[]string{"--dry-run", "archive.tar.gz", "--overwrite"},
		map[string]*bool{"dry-run": &dryRun, "overwrite": &overwrite},
	)
	if err != nil {
		t.Fatal(err)
	}
	if help || !dryRun || !overwrite || len(positional) != 1 || positional[0] != "archive.tar.gz" {
		t.Fatalf("parsed help=%v dry=%v overwrite=%v positional=%v", help, dryRun, overwrite, positional)
	}
	if _, _, err := parseCommandFlags([]string{"--unknown"}, map[string]*bool{}); !errors.Is(err, errUsage) {
		t.Fatalf("unknown flag error = %v, want errUsage", err)
	}
	if _, _, err := parseCommandFlags([]string{"--confirm=true"}, map[string]*bool{}); !errors.Is(err, errUsage) {
		t.Fatalf("value flag error = %v, want errUsage", err)
	}
	if _, _, err := parseCommandFlags([]string{"-x"}, map[string]*bool{}); !errors.Is(err, errUsage) {
		t.Fatalf("short flag error = %v, want errUsage", err)
	}
	if _, help, err := parseCommandFlags([]string{"--help"}, map[string]*bool{}); err != nil || !help {
		t.Fatalf("help = %v, %v", help, err)
	}
}

func TestBackupCommandsRequirePaths(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if err := run(context.Background(), []string{"backup"}, &stdout, &stderr); !errors.Is(err, errUsage) {
		t.Fatalf("backup error = %v, want errUsage", err)
	}
	if err := run(context.Background(), []string{"restore"}, &stdout, &stderr); !errors.Is(err, errUsage) {
		t.Fatalf("restore error = %v, want errUsage", err)
	}
	if err := run(context.Background(), []string{"verify"}, &stdout, &stderr); !errors.Is(err, errUsage) {
		t.Fatalf("verify error = %v, want errUsage", err)
	}
}

func TestBackupRestoreCLI(t *testing.T) {
	t.Run("gzip_default", func(t *testing.T) { testBackupRestoreCLI(t, ".tar.gz") })
	t.Run("xz_maximum", func(t *testing.T) { testBackupRestoreCLI(t, ".tar.xz", "--compression-level=maximum") })
}

func testBackupRestoreCLI(t *testing.T, suffix string, flags ...string) {
	t.Helper()
	ctx := context.Background()
	work := t.TempDir()
	dbPath := filepath.Join(work, "data", "versionlab.db")
	repoRoot := filepath.Join(work, "repos")
	loreRoot := filepath.Join(work, "lore")
	for _, dir := range []string{filepath.Dir(dbPath), filepath.Join(repoRoot, "repo"), loreRoot} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(repoRoot, "repo", "file.txt"), []byte("cli restore"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(loreRoot, "config.toml"), []byte("x = 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("VERSIONLAB_DATABASE_URL", "sqlite://"+dbPath)
	t.Setenv("VERSIONLAB_REPOSITORY_ROOT", repoRoot)
	t.Setenv("VERSIONLAB_LORE_DATA_ROOT", loreRoot)

	db, err := store.Open(ctx, "sqlite://"+dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO app_metadata (key, value, updated_at) VALUES (?, ?, ?)`,
		"install", "cli", "2026-12-06T00:00:00Z"); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()

	archivePath := filepath.Join(work, "backup"+suffix)
	var stdout, stderr bytes.Buffer
	if err := run(ctx, append([]string{"backup", archivePath}, flags...), &stdout, &stderr); err != nil {
		t.Fatalf("backup: %v (%s)", err, stderr.String())
	}
	if _, err := os.Stat(archivePath); err != nil {
		t.Fatalf("archive missing: %v", err)
	}
	if !strings.Contains(stdout.String(), "versionlab_version: "+version) {
		t.Fatalf("backup output = %q", stdout.String())
	}

	stdout.Reset()
	if err := run(ctx, []string{"verify", archivePath}, &stdout, &stderr); err != nil {
		t.Fatalf("verify: %v", err)
	}
	if !strings.Contains(stdout.String(), "checksums match") {
		t.Fatalf("verify output = %q", stdout.String())
	}

	restoreDB := filepath.Join(work, "restored", "versionlab.db")
	restoreRepos := filepath.Join(work, "restored-repos")
	restoreLore := filepath.Join(work, "restored-lore")
	t.Setenv("VERSIONLAB_DATABASE_URL", "sqlite://"+restoreDB)
	t.Setenv("VERSIONLAB_REPOSITORY_ROOT", restoreRepos)
	t.Setenv("VERSIONLAB_LORE_DATA_ROOT", restoreLore)

	if err := run(ctx, []string{"restore", archivePath}, &stdout, &stderr); !errors.Is(err, errUsage) {
		t.Fatalf("restore without --confirm error = %v, want errUsage", err)
	}
	stdout.Reset()
	if err := run(ctx, []string{"restore", archivePath, "--dry-run"}, &stdout, &stderr); err != nil {
		t.Fatalf("restore dry run: %v", err)
	}
	if _, err := os.Stat(restoreDB); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("restore dry run created %s", restoreDB)
	}
	if err := run(ctx, []string{"restore", archivePath, "--confirm"}, &stdout, &stderr); err != nil {
		t.Fatalf("restore: %v", err)
	}
	restored, err := store.Open(ctx, "sqlite://"+restoreDB)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = restored.Close() }()
	var value string
	if err := restored.QueryRowContext(ctx, `SELECT value FROM app_metadata WHERE key = ?`, "install").Scan(&value); err != nil {
		t.Fatal(err)
	}
	if value != "cli" {
		t.Fatalf("restored value = %q", value)
	}
	if data, err := os.ReadFile(filepath.Join(restoreRepos, "repo", "file.txt")); err != nil || string(data) != "cli restore" {
		t.Fatalf("restored repo file = %q, %v", data, err)
	}
	if data, err := os.ReadFile(filepath.Join(restoreLore, "config.toml")); err != nil || string(data) != "x = 1\n" {
		t.Fatalf("restored lore file = %q, %v", data, err)
	}
}

func TestBackupUnknownCommandFlag(t *testing.T) {
	var stdout, stderr bytes.Buffer
	err := run(context.Background(), []string{"backup", "x.tar.gz", "--bogus"}, &stdout, &stderr)
	if !errors.Is(err, errUsage) {
		t.Fatalf("error = %v, want errUsage", err)
	}
}

func TestBackupRejectsInvalidCompressionFlag(t *testing.T) {
	for _, flags := range [][]string{
		{"--compression-level"}, {"--compression-level=9"}, {"--compression-level=fast", "--compression-level", "maximum"},
	} {
		var stdout, stderr bytes.Buffer
		if err := run(context.Background(), append([]string{"backup", "unused.tar.xz"}, flags...), &stdout, &stderr); !errors.Is(err, errUsage) {
			t.Fatalf("invalid options %v accepted: %v", flags, err)
		}
	}
}
