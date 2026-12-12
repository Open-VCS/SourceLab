//go:build linux

package backup

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Open-VCS/VersionLab/internal/packageblob"
	"github.com/Open-VCS/VersionLab/internal/store"
	"github.com/Open-VCS/VersionLab/internal/testfixture"
	"github.com/google/uuid"
)

func TestS3PackagesArchivingAndRecovery(t *testing.T) {
	s3PackageArchiveAndRecovery(t, "", "", "")
}

var fixturePostgresDB = regexp.MustCompile(`^/versionlab_fixture_[a-z0-9_]+$`)

// Require a closed set of URI components so neither pgx nor libpq can be
// redirected with host, hostaddr, service or search_path query parameters.
func s3RecoveryFixtureDatabase(raw string) (*url.URL, bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "postgres" || !net.ParseIP(u.Hostname()).IsLoopback() || u.Port() == "" ||
		u.User == nil || u.User.Username() != "versionlab_fixture" || !fixturePostgresDB.MatchString(u.Path) ||
		u.RawPath != "" || u.Fragment != "" || u.RawQuery != "sslmode=disable" {
		return nil, false
	}
	return u, true
}

func TestS3RecoveryFixtureDatabaseRefusesAmbiguousTargets(t *testing.T) {
	const prefix = "postgres://versionlab_fixture:fixture@"
	for _, address := range []string{"127.0.0.1:5432", "[::1]:5432"} {
		if _, ok := s3RecoveryFixtureDatabase(prefix + address + "/versionlab_fixture_db?sslmode=disable"); !ok {
			t.Errorf("did not accept explicit loopback address %q", address)
		}
	}
	for _, target := range []string{
		prefix + "example.invalid:5432/versionlab_fixture_db?sslmode=disable",
		prefix + "127.0.0.1/versionlab_fixture_db?sslmode=disable",
		prefix + "127.0.0.1:5432/existing_db?sslmode=disable",
		prefix + "127.0.0.1:5432/versionlab_fixture_db?sslmode=disable&host=192.0.2.1",
		prefix + "127.0.0.1:5432/versionlab_fixture_db?sslmode=disable&options=-csearch_path%3Delsewhere",
	} {
		if _, ok := s3RecoveryFixtureDatabase(target); ok {
			t.Error("accepted a non-disposable database target")
		}
	}
}

func TestS3PackagesPostgresArchivingAndRecovery(t *testing.T) {
	source := os.Getenv("VERSIONLAB_TEST_S3_PG_SOURCE")
	full := os.Getenv("VERSIONLAB_TEST_S3_PG_FULL")
	standalone := os.Getenv("VERSIONLAB_TEST_S3_PG_STANDALONE")
	if source == "" && full == "" && standalone == "" {
		t.Skip("requires three disposable PostgreSQL databases and the local TLS S3 fixture")
	}
	// Opt-in PostgreSQL configuration without its S3 endpoint is an error,
	// not a passing drill that silently skipped the only test.
	if os.Getenv("VERSIONLAB_TEST_S3_ENDPOINT") == "" {
		t.Fatal("configure a disposable TLS S3 endpoint for the PostgreSQL drill")
	}
	for _, bin := range []string{"pg_dump", "psql"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Fatalf("%s is required for the PostgreSQL drill", bin)
		}
	}
	names := make(map[string]bool)
	for _, raw := range []string{source, full, standalone} {
		u, ok := s3RecoveryFixtureDatabase(raw)
		if !ok || names[u.Path] {
			t.Fatal("use three distinctly named versionlab_fixture_* PostgreSQL databases with the disposable role on explicit loopback ports")
		}
		names[u.Path] = true
	}
	for _, raw := range []string{source, full, standalone} {
		assertExternalRecoveryDatabaseEmpty(t, raw)
	}
	s3PackageArchiveAndRecovery(t, source, full, standalone)
}

func assertExternalRecoveryDatabaseEmpty(t *testing.T, dsn string) {
	t.Helper()
	db, err := store.Open(t.Context(), dsn)
	if err != nil {
		t.Fatal("could not open the disposable PostgreSQL database")
	}
	defer db.Close()
	var n int
	err = db.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM information_schema.tables
		WHERE table_schema NOT IN ('pg_catalog', 'information_schema')`).Scan(&n)
	if err != nil || n != 0 {
		t.Fatalf("disposable PostgreSQL database must have an empty user schema, got %d tables", n)
	}
}

func s3PackageArchiveAndRecovery(t *testing.T, sourceDB, fullDB, sqlDB string) {
	sourceCfg := testfixture.S3(t, "versionlab-primary")
	destCfg := testfixture.S3(t, "versionlab-destination")
	ctx := t.Context()
	cfg, spool, fs, legacyBytes, _ := createPackageBackupFixtureForDatabase(t, sourceDB)
	cfg.PackageS3 = sourceCfg
	defer spool.Close()
	remote, err := packageblob.NewS3(sourceCfg)
	if err != nil {
		t.Fatal(err)
	}
	remoteDest, err := packageblob.NewS3(destCfg)
	if err != nil {
		t.Fatal(err)
	}
	data := bytes.Repeat([]byte("portable S3 object\x00"), 18000)
	obj := PackageObject{ID: uuid.NewString(), Size: int64(len(data)), SHA256: HashBytes(data), Backend: "s3"}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = remote.Delete(ctx, obj.ID)
		_ = remoteDest.Delete(ctx, obj.ID)
	})
	if err := publishRestoredPackageTo(ctx, spool, remote, obj, bytes.NewReader(data)); err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.ExecContext(ctx, `INSERT INTO repository_packages
		(id, repository_id, name, version, version_key, filename, sha256, size_bytes, created_at, storage_backend)
		VALUES (?, 'repo-1', 'artifact', '3.0', '3.0', 'artifact.bin', ?, ?, ?, 's3')`,
		obj.ID, obj.SHA256, obj.Size, time.Now().UTC().Format(time.RFC3339))
	db.Close()
	if err != nil {
		t.Fatal(err)
	}
	if err := checkIncrementalPackageInputs(ctx, cfg, ScopeFull); err == nil || !strings.Contains(err.Error(), "full tar") {
		t.Fatalf("S3 incremental guard: %v", err)
	}
	missingConfig := cfg
	missingConfig.PackageS3 = packageblob.S3Config{}
	if _, err := Create(ctx, missingConfig); err == nil || !strings.Contains(err.Error(), "S3 package references") {
		t.Fatalf("backup silently lost external objects: %v", err)
	}
	if _, err := Create(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	m, err := Verify(ctx, cfg.OutputPath)
	wanted := []PackageObject{fs, obj}
	slices.SortFunc(wanted, func(a, b PackageObject) int { return strings.Compare(a.ID, b.ID) })
	if err != nil || m.FormatVersion != ObjectPackageFormatVersion || !slices.Equal(wanted, m.PackageObjects) {
		t.Fatalf("mixed full archive manifest %+v: %v", m, err)
	}
	wantBackend := BackendSQLite
	if sourceDB != "" {
		wantBackend = BackendPostgres
	}
	if m.Database.Backend != wantBackend {
		t.Fatalf("archive SQL backend = %q, want %q", m.Database.Backend, wantBackend)
	}
	for _, note := range m.Notes {
		if strings.Contains(note, sourceCfg.SecretKey) || strings.Contains(note, sourceCfg.Endpoint) {
			t.Fatal("backup leaked storage settings")
		}
	}

	dir := t.TempDir()
	if fullDB == "" {
		fullDB = "sqlite://" + filepath.Join(dir, "restored.sqlite")
	}
	target := RestoreOptions{
		ArchivePath: cfg.OutputPath, DatabaseURL: fullDB, Confirm: true,
		Roots:       []Root{{RootKindRepositories, filepath.Join(dir, "repos")}, {RootKindLoreData, filepath.Join(dir, "lore")}},
		PackageRoot: filepath.Join(dir, "packages"),
	}
	if _, err := Restore(ctx, target); err == nil || !strings.Contains(err.Error(), "destination S3 package") {
		t.Fatalf("restore without remote config: %v", err)
	}
	target.PackageS3 = destCfg
	dry := target
	dry.DryRun = true
	if _, err := Restore(ctx, dry); err != nil {
		t.Fatalf("dry run of complete S3 archive: %v", err)
	}
	if sourceDB != "" {
		assertExternalRecoveryDatabaseEmpty(t, fullDB)
	}
	if err := remoteDest.CheckObject(ctx, obj.ID, obj.Size, obj.SHA256); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("dry run wrote destination S3 object or could not check absence: %v", err)
	}
	for _, root := range dry.Roots {
		if _, err := os.Lstat(root.Path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("dry run touched destination storage: %v", err)
		}
	}
	if _, err := Restore(ctx, target); err != nil {
		t.Fatal(err)
	}
	spoolDest, err := packageblob.Open(target.PackageRoot)
	if err != nil {
		t.Fatal(err)
	}
	defer spoolDest.Close()
	for _, check := range wanted {
		payload, err := openVerifiedPackageObject(ctx, spoolDest, remoteDest, check)
		if err != nil {
			t.Fatal(err)
		}
		got, err := io.ReadAll(payload)
		_ = payload.Close()
		if err != nil || int64(len(got)) != check.Size || HashBytes(got) != check.SHA256 {
			t.Fatalf("restored object bytes: %v", err)
		}
	}
	restoredDB, err := store.Open(ctx, target.DatabaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer restoredDB.Close()
	var gotLegacy []byte
	if err := restoredDB.QueryRowContext(ctx, "SELECT payload FROM repository_package_blobs WHERE package_id='legacy-blob'").Scan(&gotLegacy); err != nil || !bytes.Equal(legacyBytes, gotLegacy) {
		t.Fatalf("database payload changed: %v", err)
	}
	if refs, err := snapshotPackageObjects(ctx, target.DatabaseURL); err != nil || !slices.Equal(refs, wanted) {
		t.Fatalf("database references changed: %+v %v", refs, err)
	}

	sqlOnly := cfg
	sqlOnly.Scope, sqlOnly.Roots = ScopeDatabase, nil
	sqlOnly.OutputPath = filepath.Join(t.TempDir(), "db-only.tar.gz")
	m, err = Create(ctx, sqlOnly)
	if err != nil || len(m.Roots) != 0 || !slices.Equal(wanted, m.PackageObjects) {
		t.Fatalf("database-only inventory %+v %v", m, err)
	}
	sqlTargetPath := filepath.Join(t.TempDir(), "restored.sqlite")
	if sqlDB == "" {
		sqlDB = "sqlite://" + sqlTargetPath
	}
	sqlTarget := RestoreOptions{ArchivePath: sqlOnly.OutputPath, DatabaseURL: sqlDB,
		DatabaseOnly: true, Confirm: true, PackageRoot: cfg.PackageRoot, PackageS3: destCfg}
	// The same byte-identical S3 objects in a verified recovered bucket are
	// sufficient, but a missing object must stop before SQL is installed.
	if err := remoteDest.Delete(ctx, obj.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := Restore(ctx, sqlTarget); err == nil || !strings.Contains(err.Error(), "absent or invalid") {
		t.Fatalf("missing S3 data did not stop database restore: %v", err)
	}
	if sourceDB != "" {
		assertExternalRecoveryDatabaseEmpty(t, sqlDB)
	} else if _, err := os.Stat(sqlTargetPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("database installed before object verification: %v", err)
	}
	sqlTarget.PackageS3 = sourceCfg
	if _, err := Restore(ctx, sqlTarget); err != nil {
		t.Fatal(err)
	}
	if refs, err := snapshotPackageObjects(ctx, sqlTarget.DatabaseURL); err != nil || !slices.Equal(refs, wanted) {
		t.Fatalf("database-only recovery references changed: %+v %v", refs, err)
	}
	t.Logf("%s recovery preserved legacy SQL, filesystem and TLS S3 bytes; missing remote data stopped SQL import", wantBackend)
}
