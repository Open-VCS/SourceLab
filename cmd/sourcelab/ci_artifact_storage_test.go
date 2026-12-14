package main

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/cijob"
	"github.com/Open-VCS/SourceLab/internal/packageblob"
	"github.com/Open-VCS/SourceLab/internal/store"
	"github.com/google/uuid"
)

func TestCIArtifactStorageBindingsDoNotSilentlySwitchNamespace(t *testing.T) {
	db, err := store.Open(t.Context(), "sqlite:"+filepath.Join(t.TempDir(), "artifacts.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := store.Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	if remote, err := openRemoteCIArtifactStore(t.Context(), db, packageblob.S3Config{}); remote != nil || err != nil {
		t.Fatalf("default SQL configuration refused: %v", err)
	}
	cfg := packageblob.S3Config{
		Region: "us-east-1", Bucket: "artifact-fixture", Prefix: "this-instance-ci",
		AccessKey: "fixture-not-a-real-key", SecretKey: "fixture-not-a-real-secret",
	}
	remote, err := openRemoteCIArtifactStore(t.Context(), db, cfg)
	if err != nil || remote == nil || remote.Scope() == "" {
		t.Fatalf("valid namespace did not build offline: %v", err)
	}
	if _, err := db.ExecContext(t.Context(), "INSERT INTO ci_artifact_objects(id,repository_id,scope,job_id,lease,size_bytes,keep_until,state) VALUES(?,?,?,?,?,?,?,?)",
		uuid.NewString(), uuid.NewString(), remote.Scope(), uuid.NewString(), uuid.NewString(), 17, 20, "pending"); err != nil {
		t.Fatal(err)
	}
	rotated := cfg
	rotated.SecretKey = "rotated-fixture-secret"
	if found, err := openRemoteCIArtifactStore(t.Context(), db, rotated); err != nil || found.Scope() != remote.Scope() {
		t.Fatalf("rotation changed object storage identity: %v", err)
	}
	other := cfg
	other.Prefix = "different-prefix"
	for _, incompatible := range []packageblob.S3Config{{}, other} {
		if found, err := openRemoteCIArtifactStore(t.Context(), db, incompatible); err == nil || found != nil {
			t.Fatal("existing cleanup receipt did not bind startup configuration")
		}
	}
}

func testCIArtifactDatabaseReceipts(t *testing.T, db *sql.DB) {
	t.Helper()
	const digest = "5da34345e7830e471a64e5cfe23a1a208e3c581146ca58c9a7d6233a1fad20de"
	cfg := packageblob.S3Config{Region: "us-east-1", Bucket: "matrix-fixture", Prefix: "private-ci", AccessKey: "fixture-key", SecretKey: "fixture-secret"}
	remote, err := openRemoteCIArtifactStore(t.Context(), db, cfg)
	if err != nil {
		t.Fatal(err)
	}
	orm, err := store.OpenGORMFromDB(db)
	if err != nil {
		t.Fatal(err)
	}
	id, repo, job, lease := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	t.Cleanup(func() {
		_ = orm.Where("job_id=?", job).Delete(&cijob.Output{}).Error
		_ = orm.Where("id=?", id).Delete(&cijob.ArtifactObject{}).Error
	})
	if err := orm.Create(&cijob.ArtifactObject{ID: id, RepositoryID: repo, Scope: remote.Scope(), JobID: job, Lease: lease, SizeBytes: 17, KeepUntil: 10, State: "pending"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := orm.Create(&cijob.Output{JobID: job, Kind: "artifact", RepositoryID: repo, Lease: lease, ObjectID: id, StorageScope: remote.Scope(), Digest: digest, SizeBytes: 17, ExpiresAt: 12, Content: []byte{}}).Error; err != nil {
		t.Fatalf("external receipt without inline bytes: %v", err)
	}
	var row cijob.Output
	if err := orm.Where("job_id=? AND kind='artifact'", job).Take(&row).Error; err != nil || row.ObjectID != id || len(row.Content) != 0 || row.StorageScope != remote.Scope() {
		t.Fatalf("external object receipt did not round-trip: %v", err)
	}
	stale := cfg
	stale.Prefix += "/other"
	if _, err := openRemoteCIArtifactStore(t.Context(), db, stale); err == nil || !strings.Contains(err.Error(), "still require") {
		t.Fatalf("wrong remote scope did not produce the expected guard: %v", err)
	}
	// The production cleanup predicate must not claim a referenced object,
	// and an output deletion must leave a durable independent receipt.
	q := orm.Model(&cijob.ArtifactObject{}).Where("id=? AND scope=? AND keep_until<=?", id, remote.Scope(), 20).
		Where("NOT EXISTS (SELECT 1 FROM ci_job_outputs o WHERE o.object_id=ci_artifact_objects.id)")
	claim := q.Updates(map[string]any{"state": "deleting", "keep_until": 30})
	if claim.Error != nil || claim.RowsAffected != 0 {
		t.Fatalf("cleanup claimed referenced artifact: %d %v", claim.RowsAffected, claim.Error)
	}
	if err := orm.Where("job_id=?", job).Delete(&cijob.Output{}).Error; err != nil {
		t.Fatal(err)
	}
	claim = q.Updates(map[string]any{"state": "deleting", "keep_until": 30})
	if claim.Error != nil || claim.RowsAffected != 1 {
		t.Fatalf("detached receipt not eligible to reconcile: %d %v", claim.RowsAffected, claim.Error)
	}
}
