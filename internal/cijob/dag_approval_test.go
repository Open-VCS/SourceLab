package cijob

import (
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func approvalDAGFixture(t *testing.T) (*gorm.DB, string, DAGRun, DAGApprovalPin) {
	t.Helper()
	db, path, original := dagFixture(t)
	run, err := NewDAGRun(uuid.NewString(), original.RepositoryID, original.NativeID, original.Branch, original.Revision, original.PlanSHA256,
		[]DAGJobSpec{{Name: "build"}, {Name: "deploy", Stage: 1, RequiresApproval: true}, {Name: "check", Stage: 2}})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&run).Error; err != nil {
		t.Fatal(err)
	}
	createDeploymentPolicyRepositoryFixture(t, db, run.RepositoryID, run.NativeID)
	return db, path, run, DAGApprovalPin{run.NativeID, run.Branch, run.Revision, run.PlanSHA256}
}

func TestDAGApprovalIsPinnedDurableAndSingleAttempt(t *testing.T) {
	ctx := t.Context()
	db, path, run, pin := approvalDAGFixture(t)
	actor, author, worker := uuid.NewString(), uuid.NewString(), "worker"
	refresh := func() DAGRun {
		t.Helper()
		var current DAGRun
		if err := db.First(&current, "id=?", run.ID).Error; err != nil {
			t.Fatal(err)
		}
		return current
	}
	claim := func(at, until int64, job string) DAGAssignment {
		t.Helper()
		result, err := ClaimApprovedDAGJob(ctx, db, run.RepositoryID, run.ID, worker, at, until)
		if err != nil || result.Job != job {
			t.Fatalf("claim %q: %+v / %v", job, result, err)
		}
		return result
	}
	approve := func(at, until int64) string {
		t.Helper()
		id, err := ApproveDAGJob(ctx, db, run.RepositoryID, run.ID, "deploy", actor, author, pin, at, until)
		if err != nil || !approvalUUID(id) {
			t.Fatalf("approve: %q / %v", id, err)
		}
		return id
	}

	if old, err := ClaimDAGJob(ctx, db, run.RepositoryID, run.ID, worker, 1, 8); err != nil || old.Job != "" {
		t.Fatalf("legacy scheduler read an approval-aware graph: %+v / %v", old, err)
	}
	build := claim(1, 10, "build")
	if build.ApprovalID != "" {
		t.Fatalf("preparatory job claimed a deployment approval: %+v", build)
	}
	if err := FinishDAGJob(ctx, db, run.RepositoryID, run.ID, build.Job, worker, build.Lease, "passed", 2); err != nil {
		t.Fatal(err)
	}
	claim(2, 10, "")
	states, err := refresh().JobStates(2)
	if err != nil || len(states) != 3 || states[1].State != "awaiting_approval" {
		t.Fatalf("deployment did not report awaiting approval: %+v / %v", states, err)
	}
	wrong := pin
	wrong.Revision = strings.Repeat("e", 64)
	if _, err := ApproveDAGJob(ctx, db, run.RepositoryID, run.ID, "deploy", actor, author, wrong, 2, 10); !errors.Is(err, ErrDAGApproval) {
		t.Fatalf("different pin approved: %v", err)
	}
	if _, err := ApproveDAGJob(ctx, db, run.RepositoryID, run.ID, "deploy", author, author, pin, 2, 10); !errors.Is(err, ErrDAGApproval) {
		t.Fatalf("queueing actor approved their own job: %v", err)
	}
	first := approve(2, 5)
	sql, err := db.DB()
	if err != nil || sql.Close() != nil {
		t.Fatalf("close original database: %v", err)
	}
	db, err = gorm.Open(sqlite.Open(path), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()

	deployment := claim(3, 20, "deploy")
	if deployment.ApprovalID != first || deployment.Until != 5 {
		t.Fatalf("approval not persisted or lease outlived approval: %+v", deployment)
	}
	if err := RenewDAGJob(ctx, db, run.RepositoryID, run.ID, deployment.Job, worker, deployment.Lease, 4, 30); err != nil {
		t.Fatal(err)
	}
	doc := refresh()
	if got, ok := doc.FindDAGApproval(pin, "deploy", worker, deployment.Lease, first, 4); !ok || got != actor {
		t.Fatalf("wrong live approver: %q / %v", got, ok)
	}
	if _, ok := doc.FindDAGApproval(pin, "deploy", worker, deployment.Lease, first, 5); ok {
		t.Fatal("expired approval could still authorize checkout")
	}
	if err := FinishDAGJob(ctx, db, run.RepositoryID, run.ID, "deploy", worker, deployment.Lease, "passed", 5); !errors.Is(err, ErrDAGLease) {
		t.Fatalf("expired attempt accepted completion: %v", err)
	}
	// A newly approved retry does not depend on a runner polling first.
	second := approve(5, 30)
	if _, err := RevokeDAGJobApproval(ctx, db, run.RepositoryID, run.ID, "deploy", first, pin); !errors.Is(err, ErrDAGApproval) {
		t.Fatalf("stale revocation replaced a current decision: %v", err)
	}
	next := claim(6, 12, "deploy")
	if next.ApprovalID != second || next.Lease == deployment.Lease {
		t.Fatalf("second attempt did not require a fresh approval: %+v", next)
	}
	if lease, err := RevokeDAGJobApproval(ctx, db, run.RepositoryID, run.ID, "deploy", second, pin); err != nil || lease != next.Lease {
		t.Fatalf("current revocation did not fence its attempt: %q / %v", lease, err)
	}
	if _, ok := refresh().FindDAGApproval(pin, "deploy", worker, next.Lease, second, 7); ok {
		t.Fatal("revoked decision still authorized checkout")
	}
	claim(7, 15, "")
	latest := approve(7, 22)
	final := claim(8, 20, "deploy")
	if final.ApprovalID != latest || final.Job != "deploy" {
		t.Fatalf("replacement decision did not admit final attempt: %+v", final)
	}
	if err := CancelDAGRun(ctx, db, run.RepositoryID, run.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok := refresh().FindDAGApproval(pin, "deploy", worker, final.Lease, latest, 9); ok {
		t.Fatal("cancelled attempt still authorized checkout")
	}
	states, err = refresh().JobStates(9)
	raw, marshalErr := json.Marshal(states)
	if err != nil || marshalErr != nil || strings.Contains(string(raw), actor) || strings.Contains(string(raw), latest) || strings.Contains(string(raw), final.Lease) {
		t.Fatalf("unsafe job history: %s / %v / %v", raw, err, marshalErr)
	}
}

func TestDAGApprovalConcurrentDecisionsCannotReplaceEachOther(t *testing.T) {
	db, _, run, pin := approvalDAGFixture(t)
	author := uuid.NewString()
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Go(func() {
			_, err := ApproveDAGJob(t.Context(), db, run.RepositoryID, run.ID, "deploy", uuid.NewString(), author, pin, 1, 10)
			results <- err
		})
	}
	wg.Wait()
	close(results)
	count := 0
	for err := range results {
		switch {
		case err == nil:
			count++
		case errors.Is(err, ErrDAGApproval), errors.Is(err, ErrDAGChanged):
		default:
			t.Fatal(err)
		}
	}
	if count != 1 {
		t.Fatalf("want one durable approval, got %d", count)
	}
}
