package loremigrate

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"
)

func TestReadMetadata(t *testing.T) {
	db := openTestDatabase(t)
	defer db.Close()

	statements := []string{
		`CREATE TABLE "seaql_migrations" ("version" varchar NOT NULL PRIMARY KEY, "applied_at" integer NOT NULL)`,
		`CREATE TABLE "app_metadata" ("key" varchar(255) NOT NULL PRIMARY KEY, "value" text NOT NULL, "updated_at" timestamp_text NOT NULL)`,
		`CREATE TABLE "app_schema_version" ("version" varchar(255) NOT NULL PRIMARY KEY, "applied_at" timestamp_text NOT NULL, "checksum" varchar(64) NOT NULL)`,
		`CREATE TABLE "repositories" (
			"id" varchar(36) NOT NULL PRIMARY KEY,
			"storage_id" varchar(36) NOT NULL,
			"lore_repository_id" text NULL,
			"lore_remote_name" text NOT NULL,
			"provisioning_state" text NOT NULL
		)`,
	}
	for _, statement := range statements {
		if _, err := db.Exec(statement); err != nil {
			t.Fatalf("exec schema: %v", err)
		}
	}
	if _, err := db.Exec(`INSERT INTO "seaql_migrations" ("version", "applied_at") VALUES ('m1', 1), ('m2', 2)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO "app_metadata" ("key", "value", "updated_at") VALUES ('b', '2', 'now'), ('a', '1', 'now')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO "app_schema_version" ("version", "applied_at", "checksum") VALUES ('2', 'now', 'x'), ('1', 'now', 'y')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO "repositories" ("id", "storage_id", "lore_repository_id", "lore_remote_name", "provisioning_state")
		VALUES ('r1', ?, ?, 'owner/repo', 'active'), ('r2', 'aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee', NULL, 'owner/other', 'failed')`,
		flatStorageID, flatRepoID); err != nil {
		t.Fatal(err)
	}

	metadata, err := ReadMetadata(context.Background(), db)
	if err != nil {
		t.Fatalf("ReadMetadata: %v", err)
	}
	if len(metadata.Ledger) != 2 || metadata.Ledger[0] != "m1" {
		t.Errorf("ledger = %v", metadata.Ledger)
	}
	if len(metadata.AppMetadataKeys) != 2 ||
		metadata.AppMetadataKeys[0] != "a" || metadata.AppMetadataKeys[1] != "b" {
		t.Errorf("app metadata keys = %v", metadata.AppMetadataKeys)
	}
	if len(metadata.SchemaVersions) != 2 || metadata.SchemaVersions[0] != "1" {
		t.Errorf("schema versions = %v", metadata.SchemaVersions)
	}
	if len(metadata.Repositories) != 2 {
		t.Fatalf("repositories = %+v", metadata.Repositories)
	}
	if metadata.Repositories[0].StorageID != flatStorageID ||
		metadata.Repositories[1].StorageID != "aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee" {
		t.Errorf("repositories are not ordered by storage id: %+v", metadata.Repositories)
	}
	if metadata.Repositories[0].LoreRepositoryID != flatRepoID {
		t.Errorf("lore repository id = %q, want %q", metadata.Repositories[0].LoreRepositoryID, flatRepoID)
	}
}

func TestReadMetadataRejectsNilDatabase(t *testing.T) {
	if _, err := ReadMetadata(context.Background(), nil); err == nil {
		t.Fatal("ReadMetadata accepted a nil database")
	}
}

func TestCheckAcceptsMatchingLayout(t *testing.T) {
	inventory, err := Inspect(syntheticFlatRoot(t))
	if err != nil {
		t.Fatalf("Inspect: %v", err)
	}
	metadata := Metadata{
		Ledger: []string{"m1"},
		Repositories: []ExpectedRepository{{
			ID:                "repo-1",
			StorageID:         flatStorageID,
			LoreRepositoryID:  flatRepoID,
			ProvisioningState: "active",
		}},
	}

	report := Check(inventory, metadata)
	if !report.Supported {
		t.Fatalf("report is not supported: %+v", report.Issues)
	}
	if hasErrors(report.Issues) {
		t.Fatalf("unexpected errors: %+v", report.Issues)
	}
}

func TestCheckFlagsLoreIDMismatch(t *testing.T) {
	inventory, err := Inspect(syntheticFlatRoot(t))
	if err != nil {
		t.Fatalf("Inspect: %v", err)
	}
	metadata := Metadata{
		Ledger: []string{"m1"},
		Repositories: []ExpectedRepository{{
			ID:                "repo-1",
			StorageID:         flatStorageID,
			LoreRepositoryID:  "ffffffffffffffffffffffffffffffff",
			ProvisioningState: "active",
		}},
	}

	report := Check(inventory, metadata)
	if report.Supported {
		t.Fatal("report supported a mismatched Lore id")
	}
	if !hasIssue(report, "metadata-repository-id-mismatch") {
		t.Fatalf("issues = %+v", report.Issues)
	}
}

func TestCheckFlagsMissingPhysicalRepository(t *testing.T) {
	inventory, err := Inspect(syntheticFlatRoot(t))
	if err != nil {
		t.Fatalf("Inspect: %v", err)
	}
	metadata := Metadata{
		Ledger: []string{"m1"},
		Repositories: []ExpectedRepository{{
			ID:        "repo-1",
			StorageID: "aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee",
		}},
	}

	report := Check(inventory, metadata)
	if report.Supported {
		t.Fatal("report supported a missing physical repository")
	}
	if !hasIssue(report, "metadata-repository-missing") {
		t.Fatalf("issues = %+v", report.Issues)
	}
}

func TestCheckFlagsMissingLedger(t *testing.T) {
	inventory, err := Inspect(syntheticFlatRoot(t))
	if err != nil {
		t.Fatalf("Inspect: %v", err)
	}

	report := Check(inventory, Metadata{})
	if report.Supported {
		t.Fatal("report supported a missing ledger")
	}
	if !hasIssue(report, "metadata-ledger-empty") {
		t.Fatalf("issues = %+v", report.Issues)
	}
}

func TestCheckWarnsAboutOrphanRepository(t *testing.T) {
	inventory, err := Inspect(syntheticFlatRoot(t))
	if err != nil {
		t.Fatalf("Inspect: %v", err)
	}

	report := Check(inventory, Metadata{Ledger: []string{"m1"}})
	if !report.Supported {
		t.Fatalf("warnings should not block support: %+v", report.Issues)
	}
	if !hasIssue(report, "inventory-repository-orphan") {
		t.Fatalf("issues = %+v", report.Issues)
	}
}

func TestCheckFlagsNonStandaloneRepository(t *testing.T) {
	inventory := Inventory{
		Layout: LayoutFlat,
		Repositories: []Repository{{
			StorageID:    flatStorageID,
			RepositoryID: flatRepoID,
			RelativePath: flatStorageID,
			Standalone:   false,
		}},
	}

	report := Check(inventory, Metadata{Ledger: []string{"m1"}})
	if report.Supported {
		t.Fatal("report supported a non-standalone repository")
	}
	if !hasIssue(report, "repository-not-standalone") {
		t.Fatalf("issues = %+v", report.Issues)
	}
}

func openTestDatabase(t *testing.T) *sql.DB {
	t.Helper()
	path := filepath.Join(t.TempDir(), "metadata.db")
	db, err := sql.Open("sqlite", "file:"+path+"?mode=rwc")
	if err != nil {
		t.Fatalf("open test database: %v", err)
	}
	return db
}

func hasIssue(report Report, code string) bool {
	for _, issue := range report.Issues {
		if issue.Code == code {
			return true
		}
	}
	return false
}
