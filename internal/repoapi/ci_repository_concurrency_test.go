package repoapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/cijob"
	"github.com/Open-VCS/SourceLab/internal/revisionstatus"
	"github.com/Open-VCS/SourceLab/internal/store"
	"github.com/google/uuid"
)

func TestRepositoryCIConcurrencyAcrossWorkerProtocols(t *testing.T) {
	f := newCISharedAdminFixture(t)
	f.s.issueRunnerCheckoutToken = func(context.Context, string) (string, error) { return "disposable-checkout-token", nil }
	f.s.registerCIRepositoryConcurrency(f.mux)
	f.mux.HandleFunc("POST "+CIWorkerPath, f.s.ciWorker)
	f.mux.HandleFunc("POST "+CIPoolWorkerPath, f.s.dispatchCIPoolWorker)
	f.mux.HandleFunc("POST /api/v1/repos/{repo_id}/ci-pool-runners", f.s.registerCIPoolRunner)
	f.mux.HandleFunc("POST /api/v1/repos/{repo_id}/ci-pipelines/{run_id}/cancel", f.s.cancelCIPoolRun)

	base := "/api/v1/repos/" + f.repoID
	limit := base + "/ci-concurrency"
	owner := f.seed.OwnerID
	input := func(max int) map[string]int { return map[string]int{"max_active": max} }
	f.request(t, "GET", limit, "", nil, 401)
	f.request(t, "GET", limit, f.seed.OutsiderID, nil, 403)
	f.request(t, "PUT", limit, f.seed.OutsiderID, input(1), 403)
	f.request(t, "PUT", limit, owner, input(-1), 422)
	f.request(t, "PUT", limit, owner, input(65), 422)
	if data := f.request(t, "GET", limit, owner, nil, 200); !strings.Contains(data, `"max_active":0`) {
		t.Fatalf("existing work should be unlimited by default: %s", data)
	}
	conditional := func(max, expected int) map[string]int {
		return map[string]int{"max_active": max, "expected_max_active": expected}
	}
	f.request(t, "PUT", limit, owner, conditional(1, -1), 422)
	f.request(t, "PUT", limit, owner, conditional(1, 65), 422)
	// Both administrators open the same unlimited policy.
	second := f.seed.OutsiderID
	f.exec(t, "INSERT INTO memberships(id,team_id,user_id,role,created_at) VALUES (?,?,?,'owner',?)", uuid.NewString(), f.seed.TeamNamespaceID, second, nowTimestamp())
	f.request(t, "GET", limit, second, nil, 200)
	f.request(t, "PUT", limit, owner, conditional(1, 0), 200)
	f.request(t, "PUT", limit, second, conditional(1, 0), 409) // stale even if the requested value matches
	f.request(t, "PUT", limit, owner, conditional(1, 1), 200)  // matching no-op is idempotent

	now := time.Now().Unix()
	pin := strings.Repeat("b", 64)
	makePool := func() cijob.PoolRun {
		t.Helper()
		row := cijob.PoolRun{ID: uuid.NewString(), RepositoryID: f.repoID, NativeID: f.nativeID, ActorID: owner, Branch: f.nativeID, Revision: pin, State: "queued", SerialApprovalPolicy: ciSerialApprovalPolicy, Created: now}
		if err := f.orm.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
		return row
	}
	makeDAG := func() cijob.PoolRun {
		t.Helper()
		graph, err := cijob.NewDAGRun(uuid.NewString(), f.repoID, f.nativeID, f.nativeID, pin, strings.Repeat("d", 64), []cijob.DAGJobSpec{{Name: "Compile"}})
		if err != nil {
			t.Fatal(err)
		}
		run := cijob.PoolRun{ID: graph.ID, RepositoryID: f.repoID, NativeID: f.nativeID, ActorID: owner, Branch: f.nativeID, Revision: pin, State: "queued", Created: now, DAGRole: ciDAGRoot, Executor: "docker"}
		if err := f.orm.Create(&graph).Error; err != nil {
			t.Fatal(err)
		}
		if err := f.orm.Create(&run).Error; err != nil {
			t.Fatal(err)
		}
		return run
	}
	parent := makeDAG()
	plain := makePool()
	secondPlain := makePool()

	reg := func(path string, body any) string {
		t.Helper()
		var res struct{ Token string }
		data := f.request(t, "POST", base+path, owner, body, 201)
		if err := json.Unmarshal([]byte(data), &res); err != nil || res.Token == "" {
			t.Fatal("registration failed")
		}
		return res.Token
	}
	sharedReg := func(name string) string {
		return reg("/ci-shared-runners", ciSharedRunnerInput{Name: name, Executor: "docker", OS: "linux", Arch: "amd64", RunUntagged: true, ExpiresInDays: 1})
	}
	dagToken, serialToken := sharedReg("DAG worker"), sharedReg("Shared serial worker")
	projectToken := reg("/ci-pool-runners", map[string]any{"name": "Project worker", "expires_in_days": 1})

	id, secret, digest, err := revisionstatus.Issue()
	if err != nil {
		t.Fatal(err)
	}
	runner := cijob.Runner{ID: id, Digest: digest, RepositoryID: f.repoID, ActorID: owner, NativeID: f.nativeID, Branch: f.nativeID, Context: "ci/fixture", ExpiresAt: now + 600}
	if err = f.orm.Create(&runner).Error; err != nil {
		t.Fatal(err)
	}
	if err = enqueueCI(f.orm, runner, pin, now); err != nil {
		t.Fatal(err)
	}
	checkToken := ciSecret(secret)

	send := func(path, token string, data map[string]string) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(data)
		req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(raw))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		f.mux.ServeHTTP(rec, req)
		return rec
	}
	claim := map[string]string{"action": "claim"}
	shared := map[string]string{"action": "claim", "executor": "docker", "os": "linux", "arch": "amd64"}
	graph := map[string]string{"action": "claim", "executor": "docker", "os": "linux", "arch": "amd64", "pipeline_protocol": ciDAGProtocol}
	type worker struct {
		path, token string
		request     map[string]string
	}
	workers := []worker{{CIWorkerPath, checkToken, claim}, {CIPoolWorkerPath, dagToken, graph}}
	start := make(chan struct{})
	var wg sync.WaitGroup
	var replies [2]*httptest.ResponseRecorder
	for i, next := range workers {
		wg.Add(1)
		go func() { defer wg.Done(); <-start; replies[i] = send(next.path, next.token, next.request) }()
	}
	close(start)
	wg.Wait()
	occupied := 0
	for i, reply := range replies {
		switch reply.Code {
		case 200:
			occupied++
		case 204: // other protocol used the only lease
		case 503:
			// SQLite may reject a concurrent reader gaining the writer
			// lock. Retrying now must find the winner's durable lease.
			if retry := send(workers[i].path, workers[i].token, workers[i].request); retry.Code != 204 {
				t.Fatalf("claim retry escaped fence: %d", retry.Code)
			}
		default:
			t.Fatalf("claim returned HTTP %d: %s", reply.Code, reply.Body)
		}
	}
	if occupied != 1 {
		t.Fatalf("one cap allowed %d simultaneous cross-protocol claims", occupied)
	}
	// The second administrator cannot accidentally widen the first one's cap:
	// no policy change or audit entry, and the next job still cannot claim.
	f.request(t, "PUT", limit, second, conditional(8, 0), 409)
	if data := f.request(t, "GET", limit, second, nil, 200); !strings.Contains(data, `"max_active":1`) {
		t.Fatalf("stale edit changed the committed cap: %s", data)
	}
	var events int64
	if err := f.orm.Model(&store.RepositoryAuditEvent{}).Where("repository_id=? AND action=?", f.repoID, "save_ci_repository_concurrency").Count(&events).Error; err != nil || events != 1 {
		t.Fatalf("stale or no-op edit was audited: count=%d, err=%v", events, err)
	}
	if reply := send(CIPoolWorkerPath, serialToken, shared); reply.Code != 204 {
		t.Fatalf("shared serial bypassed cap: %d", reply.Code)
	}
	if reply := send(CIPoolWorkerPath, projectToken, claim); reply.Code != 204 {
		t.Fatalf("legacy project pool bypassed cap: %d", reply.Code)
	}

	// Preserve any active lease while lowering the limit. Cancel and expire
	// actual queue rows on their native paths before verifying next admission.
	f.request(t, "PUT", limit, owner, input(2), 200)
	if reply := send(CIPoolWorkerPath, projectToken, claim); reply.Code != 200 {
		t.Fatalf("second lease was not admitted: %d", reply.Code)
	}
	f.request(t, "PUT", limit, owner, input(1), 200)
	var activePlain cijob.PoolRun
	if err := f.orm.Where("id IN ? AND state='running' AND finished=0", []string{plain.ID, secondPlain.ID}).Take(&activePlain).Error; err != nil {
		t.Fatal("lowering the cap cancelled an existing job", err)
	}
	if reply := send(CIPoolWorkerPath, serialToken, shared); reply.Code != 204 {
		t.Fatalf("lowered cap allowed a new claim: %d", reply.Code)
	}
	f.request(t, "POST", base+"/ci-pipelines/"+activePlain.ID+"/cancel", owner, nil, 200)
	if reply := send(CIPoolWorkerPath, serialToken, shared); reply.Code != 204 {
		t.Fatalf("remaining lease did not consume the lowered cap: %d", reply.Code)
	}
	if replies[1].Code == 200 {
		f.request(t, "POST", base+"/ci-pipelines/"+parent.ID+"/cancel", owner, nil, 200)
	} else if err := f.orm.Model(&cijob.Job{}).Where("runner_id=? AND state='running'", id).Update("lease_until", now-1).Error; err != nil {
		t.Fatal(err)
	}
	if reply := send(CIPoolWorkerPath, serialToken, shared); reply.Code != 200 {
		t.Fatalf("expired/cancelled capacity did not reopen: %d", reply.Code)
	}
}
