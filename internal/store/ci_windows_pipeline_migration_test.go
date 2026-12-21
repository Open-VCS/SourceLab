package store

import (
	"testing"

	"github.com/Open-VCS/SourceLab/internal/cijob"
)

func TestWindowsPipelineMigrationPreservesLegacyRunnerAndActiveLease(t *testing.T) {
	ctx := t.Context()
	db, err := Open(ctx, "sqlite::memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	orm, err := OpenGORMFromDB(db)
	if err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{"ALTER TABLE ci_runners DROP COLUMN pipeline_protocol", "ALTER TABLE ci_runners DROP COLUMN pipeline_output", "ALTER TABLE ci_runner_jobs DROP COLUMN queued_by", "ALTER TABLE ci_runner_jobs DROP COLUMN pipeline_digest"} {
		if _, err := db.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	runner := cijob.Runner{ID: "legacy-reg", RepositoryID: "repo", ActorID: "owner", NativeID: "native", Branch: "main", Context: "ci/legacy", Digest: "digest", PullRequests: true, ExpiresAt: 42, ScanLease: "scan", NextScan: 24}
	job := cijob.Job{ID: "legacy-job", RunnerID: runner.ID, Revision: "old-pin", Lease: "active", Attempts: 1, LeaseUntil: 40, Created: 10, State: "running"}
	if err := orm.Omit("PipelineProtocol", "PipelineOutput").Create(&runner).Error; err != nil {
		t.Fatal(err)
	}
	if err := orm.Omit("QueuedBy", "PipelineDigest").Create(&job).Error; err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := Migrate(ctx, db); err != nil {
			t.Fatal(err)
		}
	}
	var got cijob.Runner
	var lease cijob.Job
	if e := orm.Take(&got, "id=?", runner.ID).Error; e != nil || got != runner {
		t.Fatalf("migrated registration changed: %+v, err %v", got, e)
	}
	if e := orm.Take(&lease, "id=?", job.ID).Error; e != nil || lease != job {
		t.Fatalf("migrated active lease changed: %+v, err %v", lease, e)
	}
}
