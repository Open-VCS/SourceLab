package repoapi

import (
	"errors"
	"os"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/cijob"
	"github.com/Open-VCS/SourceLab/internal/packageblob"
	"github.com/Open-VCS/SourceLab/internal/testfixture"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func TestCIPoolDAGS3KeeperReconcilesUnpublishedReceipts(t *testing.T) {
	cfg := testfixture.S3(t, "sourcelab-ci-artifacts")
	remote, err := packageblob.NewS3(cfg)
	if err != nil {
		t.Fatal(err)
	}
	f := newCISharedAdminFixture(t)
	f.s.ciArtifactS3 = remote
	body := []byte("verified fixture bytes")
	job := cijob.PoolRun{ID: uuid.NewString(), RepositoryID: f.repoID, Lease: uuid.NewString()}
	checks := 0
	scope := func(_ *gorm.DB, _ int64) (cijob.PoolRun, error) {
		checks++
		if checks > 1 {
			return cijob.PoolRun{}, errStatusScope
		}
		return job, nil
	}
	if err := f.s.publishDAGArtifact(t.Context(), f.orm, body, scope); !errors.Is(err, errStatusScope) || checks != 2 {
		t.Fatalf("scope revocation after transfer was not fenced: %v (%d checks)", err, checks)
	}
	var receipt cijob.ArtifactObject
	if err := f.orm.Where("job_id=? AND state='pending'", job.ID).Take(&receipt).Error; err != nil {
		t.Fatal(err)
	}
	var count int64
	if err := f.orm.Model(&cijob.Output{}).Where("job_id=?", job.ID).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("revoked transfer became visible: %d %v", count, err)
	}
	digest := "3ef993776411f75268188669a50e9192517feec13436b90e97802c0f4f5e299a"
	// Preserve published-but-unlinked bytes until the bounded grace elapses.
	f.s.retireDAGArtifacts(t.Context(), f.orm, time.Now().Unix())
	if got, err := remote.ReadVerifiedBytes(t.Context(), receipt.ID, int64(len(body)), 1<<20, digest); err != nil || string(got) != string(body) {
		t.Fatalf("pending object was not published or was removed too early: %v", err)
	}
	// A different operator prefix cannot delete this installation's receipts.
	cfg.Prefix += "/unrelated"
	other, err := packageblob.NewS3(cfg)
	if err != nil {
		t.Fatal(err)
	}
	f.s.ciArtifactS3 = other
	f.s.retireDAGArtifacts(t.Context(), f.orm, receipt.KeepUntil+1)
	if err := f.orm.Where("id=?", receipt.ID).Take(&receipt).Error; err != nil {
		t.Fatalf("unrelated scope removed receipt: %v", err)
	}
	f.s.ciArtifactS3 = remote
	f.s.retireDAGArtifacts(t.Context(), f.orm, receipt.KeepUntil+1)
	if err := remote.CheckObject(t.Context(), receipt.ID, int64(len(body)), digest); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("receipt did not clean up orphan: %v", err)
	}
	if err := f.orm.Where("id=?", receipt.ID).Take(&receipt).Error; !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("receipt retained after confirmed remote removal: %v", err)
	}
}
