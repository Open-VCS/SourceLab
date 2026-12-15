package repoapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/cijob"
	"github.com/Open-VCS/SourceLab/internal/civariable"
	"github.com/Open-VCS/SourceLab/internal/revisionstatus"
	"github.com/google/uuid"
)

func TestCacheTransportAuthorityRequiresTheExactCurrentDAGAttempt(t *testing.T) {
	f := newCISharedAdminFixture(t)
	f.s.ciVariableVault = civariable.NewVault([]byte("disposable-cache-fixture-key"))
	f.s.registerCIVariables(f.mux)
	register := func(repo string) (string, string) {
		t.Helper()
		var response struct{ Token string }
		data := f.request(t, http.MethodPost, "/api/v1/repos/"+repo+"/ci-shared-runners", f.seed.OwnerID, ciSharedRunnerInput{
			Name: "Cache worker", ExpiresInDays: 1, Executor: "docker", OS: "linux", Arch: "amd64", RunUntagged: true,
		}, http.StatusCreated)
		if err := json.Unmarshal([]byte(data), &response); err != nil {
			t.Fatal(err)
		}
		id, secret, ok := revisionstatus.ParseBearer("Bearer " + strings.Replace(response.Token, ciSharedRunnerPrefix, "sl_status_", 1))
		if !ok {
			t.Fatal("fixture worker token could not be read")
		}
		return id, secret
	}
	worker, secret := register(f.repoID)
	other, otherSecret := register(f.siblingID)
	key := strings.Repeat("a", 64)
	pin, digest, image := strings.Repeat("b", 64), strings.Repeat("c", 64), strings.Repeat("d", 64)
	graph, err := cijob.NewDAGRun(uuid.NewString(), f.repoID, f.nativeID, f.nativeID, pin, digest, []cijob.DAGJobSpec{{Name: "Build", CacheKeyDigest: key}})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.orm.Create(&graph).Error; err != nil {
		t.Fatal(err)
	}
	now := time.Now().Unix()
	parent := cijob.PoolRun{ID: graph.ID, RepositoryID: f.repoID, NativeID: f.nativeID, ActorID: f.seed.OwnerID,
		Branch: graph.Branch, Revision: pin, State: "running", Executor: "docker", Created: now, DAGRole: ciCacheRoot, DAGCacheProtected: true}
	if err := f.orm.Create(&parent).Error; err != nil {
		t.Fatal(err)
	}
	claim, err := cijob.ClaimDAGJob(t.Context(), f.orm, f.repoID, parent.ID, worker, now, now+60)
	if err != nil || claim.Lease == "" {
		t.Fatalf("fixture did not acquire the durable job lease: %v", err)
	}
	job := cijob.PoolRun{ID: uuid.NewString(), RepositoryID: f.repoID, NativeID: f.nativeID, RunnerID: worker,
		Branch: graph.Branch, Revision: pin, State: "running", Executor: "docker", OS: "linux", Arch: "amd64", Created: now,
		Lease: claim.Lease, LeaseUntil: claim.Until, DAGRole: ciCacheJob, DAGParent: parent.ID, DAGJob: claim.Job,
		DAGDigest: digest, DAGCacheKey: key, DAGCacheImage: image, DAGCacheProtected: true}
	if err := f.orm.Create(&job).Error; err != nil {
		t.Fatal(err)
	}
	find := func(who, bearer string, at int64) (ciCacheAttempt, error) {
		return f.s.findCICacheAttempt(t.Context(), f.orm, who, bearer, job.ID, job.Lease, at, false)
	}
	if found, err := find(worker, secret, now); err != nil || !found.scope.Protected || found.scope.RepositoryID != f.repoID ||
		found.scope.BranchID != graph.Branch || found.scope.Key == key || found.actor != parent.ActorID {
		t.Fatalf("cache scope was not derived from the exact authorized lease: %v", err)
	}
	if _, err := find(other, otherSecret, now); err == nil {
		t.Fatal("sibling runner acquired cache scope")
	}
	if _, err := find(worker, secret, now+60); err == nil {
		t.Fatal("expired attempt acquired cache scope")
	}
	row := f.orm.Model(&cijob.PoolRun{}).Where("id=?", job.ID)
	if err := row.Update("dag_cache_key", strings.Repeat("e", 64)).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := find(worker, secret, now); err == nil {
		t.Fatal("cache scope ignored the actual graph's cached key")
	}
	if err := row.Update("dag_cache_key", key).Error; err != nil {
		t.Fatal(err)
	}
	if err := cijob.CancelDAGRun(t.Context(), f.orm, f.repoID, parent.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := find(worker, secret, now); err == nil {
		t.Fatal("cancelled durable graph still granted access")
	}
}
