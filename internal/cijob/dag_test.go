package cijob

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func dagFixture(t *testing.T) (*gorm.DB, string, DAGRun) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "queue.sqlite")
	db, err := gorm.Open(sqlite.Open(path), &gorm.Config{TranslateError: true})
	if err != nil {
		t.Fatal(err)
	}
	conn, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	conn.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = conn.Close() })
	if err := db.AutoMigrate(&DAGRun{}, &DeploymentTarget{}); err != nil {
		t.Fatal(err)
	}
	run, err := NewDAGRun(uuid.NewString(), uuid.NewString(), strings.Repeat("a", 32), strings.Repeat("b", 32), strings.Repeat("c", 64), strings.Repeat("d", 64),
		[]DAGJobSpec{{Name: "deploy", Stage: 1, Needs: []string{"unit"}}, {Name: "report", Needs: []string{"unit"}}, {Name: "lint"}, {Name: "unit"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&run).Error; err != nil {
		t.Fatal(err)
	}
	return db, path, run
}

func TestDAGJobsPersistAndRunInParallel(t *testing.T) {
	db, path, run := dagFixture(t)
	ctx := context.Background()
	claim := func(name string, tick int64) DAGAssignment {
		t.Helper()
		a, err := ClaimDAGJob(ctx, db, run.RepositoryID, run.ID, name, tick, tick+5)
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	finish := func(a DAGAssignment, name string, tick int64) {
		t.Helper()
		if err := FinishDAGJob(ctx, db, run.RepositoryID, run.ID, a.Job, name, a.Lease, "passed", tick); err != nil {
			t.Fatal(err)
		}
	}
	lint, unit := claim("A", 10), claim("B", 10)
	if lint.Job != "lint" || unit.Job != "unit" || lint.Lease == unit.Lease || unit.Revision != run.Revision ||
		unit.Branch != run.Branch || unit.NativeID != run.NativeID || claim("C", 10).Job != "" {
		t.Fatalf("bad independent assignments: %+v %+v", lint, unit)
	}
	if a := claim("A", 10); a.Job != "" {
		t.Fatalf("active worker received a second job: %+v", a)
	}
	finish(unit, "B", 11)
	finish(unit, "B", 15) // finish retry is idempotent even after its lease deadline
	report := claim("C", 11)
	if report.Job != "report" || claim("D", 11).Job != "" {
		t.Fatalf("explicit need or stage barrier not enforced: %+v", report)
	}
	finish(report, "C", 12)
	finish(lint, "A", 12)
	original, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	if err := original.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = gorm.Open(sqlite.Open(path), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sql, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer sql.Close()
	deploy := claim("D", 13)
	if deploy.Job != "deploy" {
		t.Fatalf("stage progress not persisted across database reopen: %+v", deploy)
	}
}

func TestDAGLeaseReplacementAndFailurePropagation(t *testing.T) {
	db, _, run := dagFixture(t)
	ctx := context.Background()
	claim := func(worker string, at int64) DAGAssignment {
		t.Helper()
		job, err := ClaimDAGJob(ctx, db, run.RepositoryID, run.ID, worker, at, at+2)
		if err != nil {
			t.Fatal(err)
		}
		return job
	}
	lint, first := claim("lint-worker", 1), claim("lost", 1)
	if err := FinishDAGJob(ctx, db, run.RepositoryID, run.ID, lint.Job, "lint-worker", lint.Lease, "passed", 2); err != nil {
		t.Fatal(err)
	}
	replacement := claim("replacement", 3)
	if first.Job != "unit" || replacement.Job != first.Job || replacement.Lease == first.Lease {
		t.Fatalf("expired job not reassigned: %+v %+v", first, replacement)
	}
	for _, tc := range []struct{ worker, lease string }{{"lost", first.Lease}, {"other", replacement.Lease}} {
		if err := FinishDAGJob(ctx, db, run.RepositoryID, run.ID, first.Job, tc.worker, tc.lease, "passed", 4); !errors.Is(err, ErrDAGLease) {
			t.Fatalf("stale worker could finish: %v", err)
		}
	}
	last := claim("last", 5)
	if last.Job != "unit" {
		t.Fatalf("not a job retry: %+v", last)
	}
	if next := claim("own-worker", 7); next.Job != "" {
		t.Fatalf("exhausted retry made a child eligible: %+v", next)
	}
	var stored DAGRun
	if err := db.First(&stored, "id=?", run.ID).Error; err != nil {
		t.Fatal(err)
	}
	for _, state := range []string{`"name":"unit","stage":0,"state":"failed"`, `"name":"report","stage":0,"needs":["unit"],"state":"skipped"`, `"name":"deploy","stage":1,"needs":["unit"],"state":"skipped"`} {
		if !strings.Contains(stored.JobsJSON, state) {
			t.Fatalf("state %s absent in %s", state, stored.JobsJSON)
		}
	}
	if _, err := ClaimDAGJob(ctx, db, uuid.NewString(), run.ID, "outside", 9, 11); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("cross-repository claim: %v", err)
	}
}

func TestDAGConcurrentClaimsDontDuplicateJobs(t *testing.T) {
	db, _, run := dagFixture(t)
	ctx := context.Background()
	var wg sync.WaitGroup
	jobs := make(chan DAGAssignment, 16)
	for range 16 {
		wg.Go(func() {
			worker := uuid.NewString()
			for range 16 {
				job, err := ClaimDAGJob(ctx, db, run.RepositoryID, run.ID, worker, 1, 3)
				if errors.Is(err, ErrDAGChanged) {
					continue
				}
				if err != nil {
					t.Errorf("claim: %v", err)
				}
				if job.Job != "" {
					jobs <- job
				}
				return
			}
			t.Error("claim never converged")
		})
	}
	wg.Wait()
	close(jobs)
	seen := map[string]bool{}
	for assignment := range jobs {
		if seen[assignment.Job] {
			t.Fatalf("duplicate job: %s", assignment.Job)
		}
		seen[assignment.Job] = true
	}
	if !seen["lint"] || !seen["unit"] || len(seen) != 2 {
		t.Fatalf("unexpected assigned jobs: %v", seen)
	}
}

func TestDAGRejectsInvalidGraphs(t *testing.T) {
	for name, jobs := range map[string][]DAGJobSpec{
		"cycle":          {{Name: "test", Needs: []string{"lint"}}, {Name: "lint", Needs: []string{"test"}}},
		"unknown":        {{Name: "test", Needs: []string{"lint"}}, {Name: "docs"}},
		"gap":            {{Name: "test"}, {Name: "deploy", Stage: 2}},
		"forward":        {{Name: "test", Needs: []string{"lint"}}, {Name: "lint", Stage: 1}},
		"duplicate":      {{Name: "test"}, {Name: "test"}},
		"duplicate need": {{Name: "test", Needs: []string{"lint", "lint"}}, {Name: "lint"}, {Name: "docs"}},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := NewDAGRun(uuid.NewString(), uuid.NewString(), strings.Repeat("a", 32), strings.Repeat("b", 32), strings.Repeat("c", 64), strings.Repeat("d", 64), jobs)
			if !errors.Is(err, errInvalidDAG) {
				t.Fatalf("accepted invalid graph: %v", err)
			}
		})
	}
}

func TestDAGHeartbeatAndCancellation(t *testing.T) {
	db, _, run := dagFixture(t)
	ctx := context.Background()
	a, err := ClaimDAGJob(ctx, db, run.RepositoryID, run.ID, "worker", 1, 3)
	if err != nil || a.Job == "" {
		t.Fatalf("initial claim: %+v %v", a, err)
	}
	if err := RenewDAGJob(ctx, db, run.RepositoryID, run.ID, a.Job, "worker", a.Lease, 2, 5); err != nil {
		t.Fatal(err)
	}
	b, err := ClaimDAGJob(ctx, db, run.RepositoryID, run.ID, "other", 4, 6)
	if err != nil || b.Job == "" || a.Job == b.Job {
		t.Fatalf("live job was reassigned: %+v %v", b, err)
	}
	if err := CancelDAGRun(ctx, db, run.RepositoryID, run.ID); err != nil {
		t.Fatal(err)
	}
	if err := CancelDAGRun(ctx, db, run.RepositoryID, run.ID); err != nil {
		t.Fatal(err)
	}
	if err := RenewDAGJob(ctx, db, run.RepositoryID, run.ID, a.Job, "worker", a.Lease, 4, 8); !errors.Is(err, ErrDAGLease) {
		t.Fatalf("cancelled lease renewed: %v", err)
	}
	if err := FinishDAGJob(ctx, db, run.RepositoryID, run.ID, b.Job, "other", b.Lease, "passed", 4); !errors.Is(err, ErrDAGLease) {
		t.Fatalf("cancelled lease completed: %v", err)
	}
	if c, err := ClaimDAGJob(ctx, db, run.RepositoryID, run.ID, "other", 6, 8); err != nil || c.Job != "" {
		t.Fatalf("cancelled run remained eligible: %+v %v", c, err)
	}
}

// A competing transition may read before a cancellation commits. It must
// not overwrite the cancellation or send the stale assignment to its caller.
func TestDAGCompareAndSwapDoesNotResurrectCancellation(t *testing.T) {
	db, _, run := dagFixture(t)
	ctx := context.Background()
	read, resume := make(chan struct{}), make(chan struct{})
	outcome := make(chan error, 1)
	go func() {
		outcome <- updateDAG(ctx, db, run.RepositoryID, run.ID, func(_ DAGRun, jobs []dagJob) (bool, error) {
			close(read)
			<-resume
			jobs[0].State, jobs[0].Worker, jobs[0].Lease, jobs[0].Until = "running", "stale", uuid.NewString(), 50
			return true, nil
		})
	}()
	select {
	case <-read:
	case err := <-outcome:
		t.Fatalf("concurrent load did not start: %v", err)
	}
	err := CancelDAGRun(ctx, db, run.RepositoryID, run.ID)
	close(resume)
	if err != nil {
		t.Fatal(err)
	}
	if err := <-outcome; !errors.Is(err, ErrDAGChanged) {
		t.Fatalf("stale transition did not lose CAS: %v", err)
	}
	if a, err := ClaimDAGJob(ctx, db, run.RepositoryID, run.ID, "worker", 4, 6); err != nil || a.Job != "" {
		t.Fatalf("cancelled pipeline accepted work: %+v %v", a, err)
	}
}

func TestDAGJobLeaseBindsDefinitionDigest(t *testing.T) {
	ctx := context.Background()
	db, _, run := dagFixture(t)
	got, err := ClaimDAGJob(ctx, db, run.RepositoryID, run.ID, uuid.NewString(), 5, 25)
	if err != nil || got.PlanSHA256 != run.PlanSHA256 || got.Lease == "" {
		t.Fatalf("claim digest=%q; want %q; error=%v", got.PlanSHA256, run.PlanSHA256, err)
	}
	if _, err := NewDAGRun(run.ID, run.RepositoryID, run.NativeID, run.Branch, run.Revision, "",
		[]DAGJobSpec{{Name: "lint", Stage: 0}}); err == nil {
		t.Fatal("DAG accepted a missing definition digest")
	}
}
