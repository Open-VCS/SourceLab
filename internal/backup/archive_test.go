package backup

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/store"
)

func TestCreateVerifyRestoreSQLite(t *testing.T) {
	ctx := context.Background()
	work := t.TempDir()
	dbPath := filepath.Join(work, "app", "sourcelab.db")
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(ctx, "sqlite://"+dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO app_metadata (key, value, updated_at) VALUES (?, ?, ?)`,
		"install", "backup-roundtrip", "2026-12-06T00:00:00Z"); err != nil {
		t.Fatal(err)
	}
	packageBytes := []byte{0, 0xff, 0x80, '\n', 0x1a, 0x27}
	digest := fmt.Sprintf("%x", sha256.Sum256(packageBytes))
	if _, err := db.ExecContext(ctx, `INSERT INTO repository_packages
		(id, repository_id, name, version, version_key, filename, sha256, size_bytes, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, "package-1", "repo-1", "artifact", "1.0", "1.0",
		"artifact.bin", digest, len(packageBytes), "2026-12-06T00:00:00Z"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO repository_package_blobs (package_id, payload) VALUES (?, ?)`,
		"package-1", packageBytes); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	repoRoot := filepath.Join(work, "repos")
	loreRoot := filepath.Join(work, "lore")
	if err := os.MkdirAll(filepath.Join(repoRoot, "repo-1", "objects"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(loreRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repoRoot, "repo-1", "README.md"), []byte("hello backup"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(loreRoot, "server.toml"), []byte("port = 41337\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("README.md", filepath.Join(repoRoot, "repo-1", "README.link")); err != nil {
		t.Fatal(err)
	}

	archivePath := filepath.Join(work, "backup.tar.gz")
	created, err := Create(ctx, CreateOptions{
		DatabaseURL:      "sqlite://" + dbPath,
		Roots:            []Root{{Kind: RootKindRepositories, Path: repoRoot}, {Kind: RootKindLoreData, Path: loreRoot}},
		OutputPath:       archivePath,
		SourceLabVersion: "0.1.0",
		LoreVersion:      "0.15.0",
	})
	if err != nil {
		t.Fatal(err)
	}
	if created.Database.Backend != BackendSQLite || created.Database.Path != "database/sourcelab.db" {
		t.Fatalf("database manifest = %+v", created.Database)
	}
	if len(created.Entries) == 0 {
		t.Fatal("manifest has no entries")
	}
	if got := rootByKind(created, RootKindRepositories); got.Files != 2 {
		t.Fatalf("repository file count = %d, want 2", got.Files)
	}

	verified, err := Verify(ctx, archivePath)
	if err != nil {
		t.Fatal(err)
	}
	if verified.Database.Backend != BackendSQLite {
		t.Fatalf("verified backend = %q", verified.Database.Backend)
	}

	restoreDB := filepath.Join(work, "restored", "sourcelab.db")
	restoreRepos := filepath.Join(work, "restored-repos")
	restoreLore := filepath.Join(work, "restored-lore")
	if _, err := Restore(ctx, RestoreOptions{
		ArchivePath: archivePath,
		DatabaseURL: "sqlite://" + restoreDB,
		Roots:       []Root{{Kind: RootKindRepositories, Path: restoreRepos}, {Kind: RootKindLoreData, Path: restoreLore}},
	}); err == nil {
		t.Fatal("restore without confirmation succeeded")
	}
	if _, err := Restore(ctx, RestoreOptions{
		ArchivePath: archivePath,
		DatabaseURL: "sqlite://" + restoreDB,
		Roots:       []Root{{Kind: RootKindRepositories, Path: restoreRepos}, {Kind: RootKindLoreData, Path: restoreLore}},
		Confirm:     true,
	}); err != nil {
		t.Fatal(err)
	}

	restored, err := store.Open(ctx, "sqlite://"+restoreDB)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = restored.Close() }()
	var value string
	if err := restored.QueryRowContext(ctx, `SELECT value FROM app_metadata WHERE key = ?`, "install").Scan(&value); err != nil && !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	} else if value != "backup-roundtrip" {
		t.Fatalf("restored metadata = %q", value)
	}
	var restoredBytes []byte
	var restoredDigest string
	if err := restored.QueryRowContext(ctx, `SELECT b.payload, p.sha256
		FROM repository_package_blobs b JOIN repository_packages p ON p.id = b.package_id
		WHERE p.id = ?`, "package-1").Scan(&restoredBytes, &restoredDigest); err != nil ||
		restoredDigest != digest || !bytes.Equal(restoredBytes, packageBytes) {
		t.Fatalf("package bytes or digest did not survive backup/restore: %v", err)
	}
	if data, err := os.ReadFile(filepath.Join(restoreRepos, "repo-1", "README.md")); err != nil || string(data) != "hello backup" {
		t.Fatalf("restored repository file = %q, %v", data, err)
	}
	if target, err := os.Readlink(filepath.Join(restoreRepos, "repo-1", "README.link")); err != nil || target != "README.md" {
		t.Fatalf("restored symlink = %q, %v", target, err)
	}
	if data, err := os.ReadFile(filepath.Join(restoreLore, "server.toml")); err != nil || string(data) != "port = 41337\n" {
		t.Fatalf("restored Lore data = %q, %v", data, err)
	}
}

func rootByKind(m *Manifest, kind string) RootManifest {
	for _, root := range m.Roots {
		if root.Kind == kind {
			return root
		}
	}
	return RootManifest{}
}

func TestCreateDryRunDoesNotWrite(t *testing.T) {
	ctx := context.Background()
	work := t.TempDir()
	dbPath := filepath.Join(work, "sourcelab.db")
	db, err := store.Open(ctx, "sqlite://"+dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()

	archivePath := filepath.Join(work, "backup.tar.gz")
	manifest, err := Create(ctx, CreateOptions{
		DatabaseURL:      "sqlite://" + dbPath,
		Roots:            []Root{{Kind: RootKindRepositories, Path: filepath.Join(work, "repos")}},
		OutputPath:       archivePath,
		SourceLabVersion: "0.1.0",
		LoreVersion:      "0.15.0",
		DryRun:           true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if manifest.Database.Backend != BackendSQLite {
		t.Fatalf("dry-run backend = %q", manifest.Database.Backend)
	}
	if _, err := os.Stat(archivePath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("dry run created %s", archivePath)
	}
}

func TestCreateRefusesOutputInsideStorageRoot(t *testing.T) {
	ctx := context.Background()
	work := t.TempDir()
	dbPath := filepath.Join(work, "sourcelab.db")
	db, err := store.Open(ctx, "sqlite://"+dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	repoRoot := filepath.Join(work, "repos")
	if err := os.MkdirAll(repoRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	_, err = Create(ctx, CreateOptions{
		DatabaseURL:      "sqlite://" + dbPath,
		Roots:            []Root{{Kind: RootKindRepositories, Path: repoRoot}},
		OutputPath:       filepath.Join(repoRoot, "backup.tar.gz"),
		SourceLabVersion: "0.1.0",
		LoreVersion:      "0.15.0",
	})
	if err == nil || !strings.Contains(err.Error(), "inside storage root") {
		t.Fatalf("error = %v, want storage-root rejection", err)
	}
}

func TestVerifyRejectsPathTraversal(t *testing.T) {
	archivePath := filepath.Join(t.TempDir(), "evil.tar.gz")
	writeRawArchive(t, archivePath, []rawEntry{
		{name: "../escape", typ: tar.TypeReg, body: []byte("x"), mode: 0o644},
	})
	if _, err := Verify(context.Background(), archivePath); err == nil {
		t.Fatal("Verify accepted a traversal entry")
	}
}

func TestVerifyRejectsChecksumMismatch(t *testing.T) {
	manifest := &Manifest{
		FormatVersion:    FormatVersion,
		CreatedAt:        time.Now().UTC(),
		SourceLabVersion: "0.1.0",
		LoreVersion:      "0.15.0",
		Database: DatabaseManifest{
			Backend: BackendSQLite,
			Method:  "sqlite-vacuum-into",
			Path:    "database/sourcelab.db",
		},
		Entries: []EntryManifest{
			{Path: "database/sourcelab.db", Type: EntryFile, Size: 4, Mode: 0o600, SHA256: HashBytes([]byte("good"))},
		},
	}
	payload, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	archivePath := filepath.Join(t.TempDir(), "bad.tar.gz")
	writeRawArchive(t, archivePath, []rawEntry{
		{name: "database/sourcelab.db", typ: tar.TypeReg, body: []byte("evil"), mode: 0o600},
		{name: ManifestName, typ: tar.TypeReg, body: payload, mode: 0o600},
	})
	if _, err := Verify(context.Background(), archivePath); err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Fatalf("error = %v, want checksum mismatch", err)
	}
}

type rawEntry struct {
	name string
	typ  byte
	body []byte
	mode int64
	link string
}

func writeRawArchive(t *testing.T, destination string, entries []rawEntry) {
	t.Helper()
	file, err := os.Create(destination)
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(file)
	tw := tar.NewWriter(gz)
	for _, entry := range entries {
		header := &tar.Header{
			Name:     entry.name,
			Mode:     entry.mode,
			Size:     int64(len(entry.body)),
			Typeflag: entry.typ,
			Linkname: entry.link,
			Format:   tar.FormatPAX,
		}
		if entry.typ == tar.TypeSymlink {
			header.Size = 0
		}
		if err := tw.WriteHeader(header); err != nil {
			t.Fatal(err)
		}
		if len(entry.body) > 0 {
			if _, err := tw.Write(entry.body); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestManifestJSONRoundTrip(t *testing.T) {
	original := validManifest()
	payload, err := marshalManifest(original)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := unmarshalManifest(payload)
	if err != nil {
		t.Fatal(err)
	}
	if err := decoded.Validate(); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal([]byte(decoded.SourceLabVersion), []byte(original.SourceLabVersion)) {
		t.Fatalf("version changed: %q", decoded.SourceLabVersion)
	}
}

type recordedCommand struct {
	name string
	args []string
	env  []string
}

type fakeRunner struct {
	tools map[string]string
	calls []recordedCommand
}

func (f *fakeRunner) LookPath(name string) (string, error) {
	if path, ok := f.tools[name]; ok {
		return path, nil
	}
	return "", fmt.Errorf("%s not found", name)
}

func (f *fakeRunner) Run(_ context.Context, name string, args, env []string, _ io.Reader, stdout, _ io.Writer) error {
	f.calls = append(f.calls, recordedCommand{name: name, args: append([]string(nil), args...), env: append([]string(nil), env...)})
	if stdout != nil {
		_, err := io.WriteString(stdout, "-- dump\n")
		return err
	}
	return nil
}

func TestDumpMySQLKeepsPasswordOutOfArguments(t *testing.T) {
	runner := &fakeRunner{tools: map[string]string{"mysqldump": "/usr/bin/mysqldump"}}
	databaseURL := fmt.Sprintf("%s://%s:%s@%s", "mysql", "user", "pw", "db.internal:3307/sourcelab?parseTime=true")
	manifest, err := dumpDatabase(context.Background(), store.DialectMySQL,
		databaseURL, t.TempDir(), runner)
	if err != nil {
		t.Fatal(err)
	}
	if manifest.Backend != BackendMySQL {
		t.Fatalf("backend = %q", manifest.Backend)
	}
	if len(runner.calls) != 2 || !slices.Equal(runner.calls[0].args, []string{"--version"}) || len(runner.calls[0].env) != 0 {
		t.Fatalf("calls = %d", len(runner.calls))
	}
	call := runner.calls[1]
	if !slices.Contains(call.args, "--hex-blob") || !slices.Contains(call.args, "--max-allowed-packet=64M") {
		t.Fatal("MySQL backup should preserve binary artifact payloads")
	}
	for _, arg := range call.args {
		if strings.Contains(arg, "pw") {
			t.Fatalf("password leaked into argument %q", arg)
		}
	}
	foundEnv := false
	for _, value := range call.env {
		if value == "MYSQL_PWD=pw" {
			foundEnv = true
		}
	}
	if !foundEnv {
		t.Fatalf("MYSQL_PWD missing from env %v", call.env)
	}
	if data, err := os.ReadFile(manifest.Path); err != nil || string(data) != "-- dump\n" {
		t.Fatalf("dump = %q, %v", data, err)
	}
}
