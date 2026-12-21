//go:build linux

package backup

import (
	"bytes"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/packageblob"
	"github.com/Open-VCS/SourceLab/internal/store"
)

// The MySQL-family launcher passes only identifiers for its two new local
// servers. Never accept a general package DSN in that mode, even by accident.
func localPackageDrillURLs(engine, nonce, password, from, to string) ([4]string, error) {
	var urls [4]string
	validHex := func(s string, n int) bool {
		b, err := hex.DecodeString(s)
		return err == nil && len(b) == n && hex.EncodeToString(b) == s
	}
	validPort := func(s string) bool {
		n, err := strconv.ParseUint(s, 10, 16)
		return err == nil && n >= 1024 && strconv.FormatUint(n, 10) == s
	}
	if (engine != "mysql" && engine != "mariadb") || !validHex(nonce, 12) || !validHex(password, 24) ||
		!validPort(from) || !validPort(to) || from == to {
		return urls, errors.New("expected a disposable local SQL package fixture")
	}
	for i, role := range [...]string{"source", "full", "restic", "standalone"} {
		port := to
		if i == 0 {
			port = from
		}
		urls[i] = fmt.Sprintf("%s://drill_%s:%s@127.0.0.1:%s/drill_%s_pkg_%s?timeout=5s", engine, nonce[:12], password, port, nonce, role)
	}
	return urls, nil
}

func TestLocalPackageDrillOnlyUsesItsOwnDatabases(t *testing.T) {
	id, secret := strings.Repeat("ab", 12), strings.Repeat("12", 24)
	for _, engine := range []string{"mysql", "mariadb"} {
		got, err := localPackageDrillURLs(engine, id, secret, "32001", "32002")
		if err != nil {
			t.Fatal(err)
		}
		for i, role := range []string{"source", "full", "restic", "standalone"} {
			port := "32002"
			if i == 0 {
				port = "32001"
			}
			want := engine + "://drill_abababababab:" + secret + "@127.0.0.1:" + port + "/drill_" + id + "_pkg_" + role + "?timeout=5s"
			if got[i] != want {
				t.Fatal("unexpected fixture hostname, port, account, schema or connection options for", role)
			}
		}
	}
	for _, tc := range [][5]string{
		{"postgres", id, secret, "32001", "32002"}, {"mysql", "", secret, "32001", "32002"},
		{"mysql", id, "wrong", "32001", "32002"}, {"mysql", id, secret, "3306", "3306"},
		{"mysql", id, secret, "external:3306", "32002"}, {"mysql", id, secret, "32001", "443"},
	} {
		if _, err := localPackageDrillURLs(tc[0], tc[1], tc[2], tc[3], tc[4]); err == nil {
			t.Fatal("accepted an invalid fixture configuration")
		}
	}
}

func TestFilesystemPackagesExternalSQLRoundTrip(t *testing.T) {
	urls := [4]string{os.Getenv("SOURCELAB_PACKAGE_TEST_SOURCE_DB"), os.Getenv("SOURCELAB_PACKAGE_TEST_FULL_DB"),
		os.Getenv("SOURCELAB_PACKAGE_TEST_RESTIC_DB"), os.Getenv("SOURCELAB_PACKAGE_TEST_STANDALONE_DB")}
	if engine := os.Getenv("SOURCELAB_DRILL_SQL_ENGINE"); engine != "" {
		if urls != ([4]string{}) {
			t.Fatal("refusing an externally supplied package DSN in a local MySQL-family drill")
		}
		var err error
		urls, err = localPackageDrillURLs(engine, os.Getenv("SOURCELAB_DRILL_SQL_NONCE"), os.Getenv("SOURCELAB_DRILL_SQL_PASSWORD"),
			os.Getenv("SOURCELAB_DRILL_SQL_FROM_PORT"), os.Getenv("SOURCELAB_DRILL_SQL_TO_PORT"))
		if err != nil {
			t.Fatal(err)
		}
	}
	sourceURL, fullURL, resticURL, standaloneURL := urls[0], urls[1], urls[2], urls[3]
	if sourceURL == "" && fullURL == "" && resticURL == "" && standaloneURL == "" {
		t.Skip("requires four dedicated empty external SQL databases")
	}
	dialect, _, err := store.DatabaseLocation(sourceURL)
	if err != nil || (dialect != store.DialectPostgres && dialect != store.DialectMySQL) || fullURL == "" || resticURL == "" ||
		standaloneURL == "" || sourceURL == fullURL || sourceURL == resticURL || fullURL == resticURL ||
		standaloneURL == sourceURL || standaloneURL == fullURL || standaloneURL == resticURL {
		t.Fatal("configure four distinct dedicated empty databases on one external SQL backend")
	}
	ctx := t.Context()
	for _, dsn := range []string{sourceURL, fullURL, resticURL, standaloneURL} {
		target, _, err := store.DatabaseLocation(dsn)
		if err != nil || target != dialect {
			t.Fatal("fixture database backends do not match")
		}
		db, err := store.Open(ctx, dsn)
		if err != nil {
			t.Fatal(err)
		}
		n, _, err := store.SchemaStatus(ctx, db)
		_ = db.Close()
		if err != nil || n != 0 {
			t.Fatalf("database fixture must be empty: tables=%d err=%v", n, err)
		}
	}
	restic, err := exec.LookPath("restic")
	if err != nil {
		t.Fatal("restic is required when running the SQL package restore fixture")
	}
	dir := t.TempDir()
	makeRoots := func(prefix string) []Root {
		return []Root{{RootKindRepositories, filepath.Join(dir, prefix+"-repos")}, {RootKindLoreData, filepath.Join(dir, prefix+"-lore")}}
	}
	cfg := CreateOptions{DatabaseURL: sourceURL, PackageRoot: filepath.Join(dir, "packages"), OutputPath: filepath.Join(dir, "full.tar.gz"),
		Scope: ScopeFull, SourceLabVersion: "package-sql-test", LoreVersion: "0.15.0", Roots: makeRoots("source")}
	for _, root := range cfg.Roots {
		if err := os.Mkdir(root.Path, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root.Path, "tracked"), []byte(root.Kind), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	vol, err := packageblob.Open(cfg.PackageRoot)
	if err != nil {
		t.Fatal(err)
	}
	defer vol.Close()
	payload := bytes.Repeat([]byte{1, 3, 5, 7, 0, 0xff}, 2<<20)
	oldPayload := []byte{0, '\n', '\'', 0xff, 0x1a, 37}
	ref := PackageObject{ID: packageFixtureID, Size: int64(len(payload)), SHA256: HashBytes(payload)}
	if err := publishRestoredPackage(ctx, vol, ref, bytes.NewReader(payload)); err != nil {
		t.Fatal(err)
	}
	if err := publishRestoredPackage(ctx, vol, PackageObject{ID: packageOrphanID, Size: ref.Size, SHA256: ref.SHA256}, bytes.NewReader(payload)); err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(ctx, sourceURL)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := store.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	orm, err := store.OpenGORMFromDB(db)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range []struct {
		id, version, backend string
		data                 []byte
	}{{ref.ID, "2", "filesystem", payload}, {"legacy-blob", "1", "database", oldPayload}} {
		err := orm.Table("repository_packages").Create(map[string]any{
			"id": row.id, "repository_id": "repo", "name": "artifact", "version": row.version, "version_key": row.version,
			"filename": "asset.bin", "sha256": HashBytes(row.data), "size_bytes": len(row.data), "created_at": time.Now().UTC().Format(time.RFC3339),
			"storage_backend": row.backend,
		}).Error
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := orm.Table("repository_package_blobs").Create(map[string]any{"package_id": "legacy-blob", "payload": oldPayload}).Error; err != nil {
		t.Fatal(err)
	}
	// The recovery drill must not repair or rewrite either input archive.
	preserveArchive := func(t *testing.T, path string) {
		t.Helper()
		digest := func() string {
			t.Helper()
			b, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			return HashBytes(b)
		}
		before := digest()
		t.Cleanup(func() {
			if after := digest(); after != before {
				t.Fatalf("input archive changed: before %s after %s", before, after)
			}
		})
	}
	verifyPayload := func(t *testing.T, vol *packageblob.Store) {
		t.Helper()
		f, err := vol.OpenVerified(ctx, ref.ID, ref.Size, ref.SHA256)
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(f)
		_ = f.Close()
		if err != nil || !bytes.Equal(b, payload) {
			t.Fatalf("package bytes changed: %v", err)
		}
		t.Logf("verified filesystem package: %d bytes SHA-256 %s; legacy SQL BLOB: %d bytes", ref.Size, ref.SHA256, len(oldPayload))
	}
	verify := func(t *testing.T, opts RestoreOptions) {
		t.Helper()
		got, err := snapshotPackageObjects(ctx, opts.DatabaseURL)
		if err != nil || !slices.Equal(got, []PackageObject{ref}) {
			t.Fatalf("restored refs = %+v, %v", got, err)
		}
		target, err := store.Open(ctx, opts.DatabaseURL)
		if err != nil {
			t.Fatal(err)
		}
		defer target.Close()
		var b []byte
		if err := target.QueryRowContext(ctx, "SELECT payload FROM repository_package_blobs WHERE package_id = 'legacy-blob'").Scan(&b); err != nil || !bytes.Equal(b, oldPayload) {
			t.Fatalf("legacy payload changed: %x %v", b, err)
		}
		vol, err := packageblob.OpenExisting(opts.PackageRoot)
		if err != nil {
			t.Fatal(err)
		}
		defer vol.Close()
		verifyPayload(t, vol)
		if _, err := os.Lstat(filepath.Join(vol.ObjectsPath(), packageOrphanID)); !os.IsNotExist(err) {
			t.Fatalf("orphan carried into restoration: %v", err)
		}
		for _, root := range opts.Roots {
			b, err := os.ReadFile(filepath.Join(root.Path, "tracked"))
			if err != nil || string(b) != root.Kind {
				t.Fatalf("storage tree not restored: %s %v", root.Kind, err)
			}
		}
	}
	t.Run("full_archive", func(t *testing.T) {
		if _, err := Create(ctx, cfg); err != nil {
			t.Fatal(err)
		}
		preserveArchive(t, cfg.OutputPath)
		target := RestoreOptions{ArchivePath: cfg.OutputPath, DatabaseURL: fullURL, PackageRoot: filepath.Join(dir, "full-packages"),
			Confirm: true, Roots: makeRoots("full")}
		if _, err := Restore(ctx, target); err != nil {
			t.Fatal(err)
		}
		verify(t, target)
	})
	t.Run("paired_restic", func(t *testing.T) {
		password := filepath.Join(dir, "password")
		if err := os.WriteFile(password, []byte("local-sql-fixture\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		repo := filepath.Join(dir, "restic")
		run := func(args ...string) {
			t.Helper()
			task := exec.CommandContext(ctx, restic, append([]string{"--no-cache", "--repo", repo, "--password-file", password}, args...)...)
			if out, err := task.CombinedOutput(); err != nil {
				t.Fatalf("restic %v: %v: %s", args, err, out)
			}
		}
		run("init")
		sched := Schedule{StateFile: filepath.Join(dir, "schedule"), CreateOptions: cfg,
			Policy: Policy{Enabled: true, Mode: ModeIncremental, Scope: ScopeFull, ResticPasswordFile: password}}
		id, err := sched.incremental(ctx, ScopeFull, repo)
		if err != nil {
			t.Fatal(err)
		}
		out := filepath.Join(dir, "extraction")
		if err := os.Mkdir(out, 0o700); err != nil {
			t.Fatal(err)
		}
		run("restore", id, "--target", out, "--verify")
		opts := ExtractedIncrementalOptions{ExtractionRoot: out,
			ManifestPath:   strings.TrimPrefix(filepath.ToSlash(filepath.Join(sched.StateFile+".restic-stage", ManifestName)), "/"),
			RestoreOptions: RestoreOptions{DatabaseURL: resticURL, PackageRoot: filepath.Join(dir, "restic-packages"), Confirm: true, Roots: makeRoots("restic")}}
		if _, err := RestoreExtractedIncremental(ctx, opts); err != nil {
			t.Fatal(err)
		}
		verify(t, opts.RestoreOptions)
	})
	t.Run("fresh_standalone_sql", func(t *testing.T) {
		cfg.Scope, cfg.Roots = ScopeDatabase, nil
		cfg.OutputPath = filepath.Join(dir, "database-only.tar.gz")
		if _, err := Create(ctx, cfg); err != nil {
			t.Fatal(err)
		}
		preserveArchive(t, cfg.OutputPath)
		// Restore the operator's independent volume onto a fresh target. Never
		// mutate the source to simulate loss: the original remains recoverable.
		targetPath := filepath.Join(dir, "standalone-packages")
		recovered, err := packageblob.Open(targetPath)
		if err != nil {
			t.Fatal(err)
		}
		defer recovered.Close()
		copyObject := func() {
			t.Helper()
			source, err := vol.OpenVerified(ctx, ref.ID, ref.Size, ref.SHA256)
			if err != nil {
				t.Fatal(err)
			}
			defer source.Close()
			if err := publishRestoredPackage(ctx, recovered, ref, source); err != nil {
				t.Fatal(err)
			}
		}
		copyObject()
		opts := RestoreOptions{ArchivePath: cfg.OutputPath, DatabaseURL: standaloneURL,
			PackageRoot: targetPath, Confirm: true, DatabaseOnly: true}
		target, err := store.Open(ctx, standaloneURL)
		if err != nil {
			t.Fatal(err)
		}
		defer target.Close()
		dry := opts
		dry.DryRun = true
		if _, err := Restore(ctx, dry); err != nil {
			t.Fatal(err)
		}
		if tables, _, err := store.SchemaStatus(ctx, target); err != nil || tables != 0 {
			t.Fatalf("dry run touched database: tables=%d %v", tables, err)
		}
		overwrite := opts
		overwrite.Overwrite = true
		if _, err := Restore(ctx, overwrite); err == nil || !strings.Contains(err.Error(), "--overwrite is not allowed") {
			t.Fatalf("overwrite was not refused: %v", err)
		}
		if _, err := target.ExecContext(ctx, "CREATE TABLE existing_inventory (id INTEGER PRIMARY KEY)"); err != nil {
			t.Fatal(err)
		}
		if _, err := target.ExecContext(ctx, "INSERT INTO existing_inventory VALUES (100)"); err != nil {
			t.Fatal(err)
		}
		if _, err := Restore(ctx, opts); err == nil || !strings.Contains(err.Error(), "dedicated empty database") {
			t.Fatalf("existing non-SourceLab database was not refused: %v", err)
		}
		var sentinel int
		if err := target.QueryRowContext(ctx, "SELECT id FROM existing_inventory").Scan(&sentinel); err != nil || sentinel != 100 {
			t.Fatalf("existing data changed: %d %v", sentinel, err)
		}
		if _, err := target.ExecContext(ctx, "DROP TABLE existing_inventory"); err != nil {
			t.Fatal(err)
		}
		fixtureObject := filepath.Join(recovered.ObjectsPath(), ref.ID)
		if err := os.Remove(fixtureObject); err != nil {
			t.Fatal(err)
		}
		if _, err := Restore(ctx, opts); err == nil || !strings.Contains(err.Error(), "absent or invalid") {
			t.Fatalf("missing volume object did not block SQL import: %v", err)
		}
		if tables, _, err := store.SchemaStatus(ctx, target); err != nil || tables != 0 {
			t.Fatalf("failed preflight touched database: tables=%d %v", tables, err)
		}
		copyObject()
		if _, err := Restore(ctx, opts); err != nil {
			t.Fatal(err)
		}
		got, err := snapshotPackageObjects(ctx, opts.DatabaseURL)
		if err != nil || !slices.Equal(got, []PackageObject{ref}) {
			t.Fatalf("standalone restored references: %+v %v", got, err)
		}
		var b []byte
		if err := target.QueryRowContext(ctx, "SELECT payload FROM repository_package_blobs WHERE package_id = 'legacy-blob'").Scan(&b); err != nil || !bytes.Equal(b, oldPayload) {
			t.Fatalf("legacy data changed after standalone recovery: %x %v", b, err)
		}
		verifyPayload(t, recovered)
		verifyPayload(t, vol) // Original input remains independently readable.
	})

}
