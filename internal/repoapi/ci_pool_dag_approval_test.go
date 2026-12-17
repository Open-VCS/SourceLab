package repoapi

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/cijob"
	"github.com/Open-VCS/SourceLab/internal/civariable"
	"github.com/Open-VCS/SourceLab/internal/lore"
	"github.com/Open-VCS/SourceLab/internal/revisionstatus"
	"github.com/Open-VCS/sourcelab-runner/pipeline"
	"github.com/glebarez/sqlite"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func TestCIPoolDAGApprovalRevocationFencesExactDispatch(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "approval.sqlite")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	conn, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	if err := db.AutoMigrate(&cijob.PoolRun{}, &cijob.DAGRun{}, &cijob.DeploymentTarget{}); err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	pin := cijob.DAGApprovalPin{NativeID: strings.Repeat("a", 32), Branch: strings.Repeat("b", 32), Revision: strings.Repeat("c", 64), PlanSHA256: strings.Repeat("d", 64)}
	parent := cijob.PoolRun{ID: uuid.NewString(), RepositoryID: uuid.NewString(), ActorID: uuid.NewString(),
		NativeID: pin.NativeID, Branch: pin.Branch, Revision: pin.Revision, DAGRole: ciDAGApprovalRoot, State: "running"}
	if err := db.Exec("CREATE TABLE repositories (id TEXT PRIMARY KEY, lore_repository_id TEXT)").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("INSERT INTO repositories (id,lore_repository_id) VALUES (?,?)", parent.RepositoryID, parent.NativeID).Error; err != nil {
		t.Fatal(err)
	}
	graph, err := cijob.NewDAGRun(parent.ID, parent.RepositoryID, pin.NativeID, pin.Branch, pin.Revision, pin.PlanSHA256,
		[]cijob.DAGJobSpec{{Name: "deploy", RequiresApproval: true}, {Name: "tests"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&graph).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&parent).Error; err != nil {
		t.Fatal(err)
	}
	approver, worker := uuid.NewString(), uuid.NewString()
	approve := func(actor string, candidate cijob.DAGApprovalPin) (decision string, err error) {
		err = db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			root, loadErr := lockCIPoolDAG(tx, parent.RepositoryID, parent.ID)
			if loadErr != nil {
				return loadErr
			}
			decision, loadErr = approveCIPoolDAGDecision(ctx, tx, root, "deploy", actor, candidate, 10, 80)
			return loadErr
		})
		return decision, err
	}
	if _, err := approve(parent.ActorID, pin); !errors.Is(err, cijob.ErrDAGApproval) {
		t.Fatalf("queueing identity approved its own decision: %v", err)
	}
	wrong := pin
	wrong.Revision = strings.Repeat("e", 64)
	if _, err := approve(approver, wrong); !errors.Is(err, cijob.ErrDAGApproval) {
		t.Fatalf("stale branch pin approved: %v", err)
	}
	decision, err := approve(approver, pin)
	if err != nil {
		t.Fatal(err)
	}
	attempt, err := cijob.ClaimApprovedDAGJob(ctx, db, parent.RepositoryID, parent.ID, worker, 11, 70)
	if err != nil || attempt.Job != "deploy" {
		t.Fatalf("claim: %+v / %v", attempt, err)
	}
	revoke := func(id string) error {
		return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			root, err := lockCIPoolDAG(tx, parent.RepositoryID, parent.ID)
			if err != nil {
				return err
			}
			return revokeCIPoolDAGDecision(ctx, tx, root, "deploy", id, pin, 12)
		})
	}
	insert := func(job, lease string) cijob.PoolRun {
		t.Helper()
		row := cijob.PoolRun{ID: uuid.NewString(), RepositoryID: parent.RepositoryID, NativeID: pin.NativeID, Branch: pin.Branch,
			Revision: pin.Revision, DAGRole: ciDAGJob, DAGParent: parent.ID, DAGJob: job, DAGDigest: pin.PlanSHA256, State: "running",
			Lease: lease, LeaseUntil: 70, GrantID: uuid.NewString(), RunnerID: worker}
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
		return row
	}
	decisionLive := func() bool {
		t.Helper()
		var current cijob.DAGRun
		if err := db.Take(&current, "id=?", graph.ID).Error; err != nil {
			t.Fatal(err)
		}
		actor, live := current.FindDAGApproval(pin, "deploy", worker, attempt.Lease, decision, 12)
		return live && actor == approver
	}
	sibling := insert("tests", uuid.NewString())
	if err := revoke(decision); !errors.Is(err, cijob.ErrDAGChanged) || !decisionLive() {
		t.Fatalf("missing dispatch did not roll back graph: %v", err)
	}
	child := insert("deploy", attempt.Lease)
	if err := revoke(uuid.NewString()); !errors.Is(err, cijob.ErrDAGApproval) || !decisionLive() {
		t.Fatalf("stale decision changed graph: %v", err)
	}
	if err := revoke(decision); err != nil || decisionLive() {
		t.Fatalf("current decision not revoked: %v", err)
	}
	read := func(id string) cijob.PoolRun {
		t.Helper()
		var row cijob.PoolRun
		if err := db.Take(&row, "id=?", id).Error; err != nil {
			t.Fatal(err)
		}
		return row
	}
	if got := read(child.ID); got.State != "cancelled" || got.Finished != 12 || got.Lease != "" || got.LeaseUntil != 0 || got.GrantID != "" {
		t.Fatalf("matching attempt still active: %+v", got)
	}
	if got := read(sibling.ID); got != sibling {
		t.Fatalf("sibling attempt changed: %+v", got)
	}
}

type approvalNativeFixtureTokens struct{ branchFixtureToken }
type approvalNativeFixtureCLI struct{ lore.CLI }

// This deliberately unauthenticated Lore daemon expects no wire token.
// Keep the HTTP server's token-provider assertion, but send the native
// command without bearer metadata only inside this fixture.
func (c approvalNativeFixtureCLI) RunWithAccessToken(ctx context.Context, dir, token string, args ...string) (string, error) {
	if token != "local-fixture-branch-token" {
		return "", errors.New("expected scoped test credential")
	}
	return c.CLI.Run(ctx, dir, false, args...)
}

// The isolated native server has no authentication provider. A nonempty
// fixture credential exercises the same branch-scoped CLI invocation.
func (approvalNativeFixtureTokens) LoreBranchReadToken(context.Context, string, string, string) (string, func(), error) {
	return "local-fixture-branch-token", func() {}, nil
}

func TestOfficialCIPoolDAGApprovalRequiresIndependentAdminAndProtectedPin(t *testing.T) {
	native := newNativeMergeTrial(t)
	t.Setenv("HOME", native.home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(native.home, ".config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(native.home, ".local", "share"))
	cli, err := lore.Open(native.bin)
	if err != nil {
		t.Fatal(err)
	}
	f := newCISharedAdminFixture(t)
	f.s.lore, f.s.root, f.s.remote, f.s.tokens = approvalNativeFixtureCLI{cli}, native.root, strings.TrimSuffix(native.remoteURL, "/owner/native-merge"), approvalNativeFixtureTokens{}
	f.s.registerCIPoolDAGApprovals(f.mux)
	storage := uuid.NewString()
	workspace := filepath.Join(native.root, storage)
	if err := os.Mkdir(workspace, 0o700); err != nil {
		t.Fatal(err)
	}
	native.run(workspace, "repository", "create", native.remoteURL)
	id, err := os.ReadFile(filepath.Join(workspace, ".lore", "id"))
	if err != nil {
		t.Fatal(err)
	}
	nativeID := hex.EncodeToString(id)
	f.exec(t, "UPDATE repositories SET storage_id=?, lore_repository_id=?, lore_remote_name='owner/native-merge' WHERE id=?", storage, nativeID, f.repoID)
	native.commit(workspace, "README.md", "fixture")
	tip := native.get(workspace, "main", true)
	digest := strings.Repeat("c", 64)
	graph, err := cijob.NewDAGRun(uuid.NewString(), f.repoID, nativeID, tip.ID, tip.Latest, digest, []cijob.DAGJobSpec{{Name: "deploy", RequiresApproval: true}})
	if err != nil {
		t.Fatal(err)
	}
	root := cijob.PoolRun{ID: graph.ID, RepositoryID: f.repoID, NativeID: nativeID, ActorID: f.seed.OwnerID,
		Branch: tip.ID, Revision: tip.Latest, DAGRole: ciDAGApprovalRoot, State: "queued", Created: time.Now().Unix()}
	for _, row := range []any{&graph, &root} {
		if err := f.orm.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	const grantRoute = "/ci-pipelines/"
	url := "/api/v1/repos/" + f.repoID + grantRoute + graph.ID + "/jobs/deploy/approval"
	input := ciDAGDecisionInput{Branch: tip.ID, Head: tip.Latest, Plan: digest}
	owner, other := f.seed.OwnerID, f.seed.OutsiderID
	f.request(t, "PUT", url, "", input, 401)
	f.request(t, "PUT", url, other, input, 403)
	f.request(t, "PUT", url, owner, input, 409)
	f.exec(t, "INSERT INTO repository_collaborators (id,repository_id,user_id,role,created_at) VALUES (?,?,?,'admin',?)",
		uuid.NewString(), f.repoID, other, nowTimestamp())
	f.request(t, "PUT", url, other, input, 409)
	native.run(workspace, "--remote", "branch", "protect", tip.ID)
	wrong := input
	wrong.Plan = strings.Repeat("a", 64)
	f.request(t, "PUT", url, other, wrong, 409)
	var decision struct {
		ID      string `json:"approval_id"`
		Expires int64  `json:"expires_at"`
	}
	if err := json.Unmarshal([]byte(f.request(t, "PUT", url, other, input, 201)), &decision); err != nil || !isUUID(decision.ID) || decision.Expires <= time.Now().Unix() {
		t.Fatalf("approval receipt: %+v / %v", decision, err)
	}
	f.request(t, "PUT", url, other, input, 409)
	workerID, secret, hash, err := revisionstatus.Issue()
	if err != nil {
		t.Fatal(err)
	}
	worker := cijob.SharedPoolRunner{ID: workerID, Scope: ciSharedRepository, ScopeID: f.repoID, NativeID: nativeID,
		ActorID: owner, Digest: hash, Executor: "docker", OS: "linux", Arch: "amd64", RunUntagged: true, ExpiresAt: time.Now().Add(10 * time.Minute).Unix()}
	if err := f.orm.Create(&worker).Error; err != nil {
		t.Fatal(err)
	}
	minted := 0
	var checkoutConflict bool
	f.s.issueRunnerCheckoutToken = func(ctx context.Context, lease string) (string, error) {
		if checkoutConflict {
			return "", cijob.ErrDeploymentTargetBusy
		}
		checkout, found, err := f.s.FindRunnerCheckout(ctx, lease)
		if err != nil {
			return "", err
		}
		if !found || checkout.ActorID != owner || checkout.RepositoryID != f.repoID || checkout.LeaseUntil.Unix() > decision.Expires {
			return "", errors.New("incorrect checkout grant")
		}
		minted++
		return "disposable-lease-token", nil
	}
	call := func(upgrade bool, body map[string]any, want int) map[string]any {
		t.Helper()
		payload, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/worker", bytes.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+strings.Replace(secret, "sl_status_", ciSharedRunnerPrefix, 1))
		if upgrade {
			req.Header.Set(pipeline.DAGApprovalHeader, pipeline.DAGApprovalHeaderValue)
		}
		reply := httptest.NewRecorder()
		f.s.dispatchCIPoolWorker(reply, req)
		if reply.Code != want || reply.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatalf("%s: %d, want %d: %s", body["action"], reply.Code, want, reply.Body)
		}
		if want == http.StatusServiceUnavailable && (!strings.Contains(reply.Body.String(), "retry with current state") ||
			strings.Contains(reply.Body.String(), "lore_token")) {
			t.Fatalf("conflicting checkout did not return a retry without authority: %s", reply.Body)
		}
		if reply.Code != 200 {
			return nil
		}
		var out map[string]any
		if err := json.Unmarshal(reply.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	claim := map[string]any{"action": "claim", "executor": "docker", "os": "linux", "arch": "amd64", "pipeline_protocol": ciDAGProtocol, "pipeline_output": ciDAGOutputCapability, "variables_version": ciVariableProtocol}
	call(false, claim, http.StatusNoContent)
	lease := call(true, claim, http.StatusOK)
	if lease["pipeline_approval"] != decision.ID || lease["pipeline_protocol"] != pipeline.DAGApprovalProtocol || lease["pipeline_job"] != "deploy" ||
		lease["output_capability"] != nil || lease["variables_version"] != nil || lease["variables"] != nil || lease["lore_token"] != nil {
		t.Fatalf("claim leaked non-applicable authority: %v", lease)
	}
	var child cijob.PoolRun
	if err := f.orm.Where("id=?", lease["id"]).Take(&child).Error; err != nil {
		t.Fatal(err)
	}
	now := time.Now().Unix()
	checkout := map[string]any{"action": "checkout", "id": child.ID, "lease": child.Lease}
	call(false, checkout, http.StatusConflict)
	checkout["variables_version"] = ciVariableProtocol
	call(true, checkout, http.StatusConflict)
	delete(checkout, "variables_version")
	checkoutConflict = true
	call(true, checkout, http.StatusServiceUnavailable)
	if minted != 0 {
		t.Fatal("snapshot conflict minted checkout authority")
	}
	checkoutConflict = false
	if got := call(true, checkout, http.StatusOK); got["lore_token"] != "disposable-lease-token" || got["pipeline_approval"] != decision.ID || got["repository_path"] != "owner/native-merge" || minted != 1 {
		t.Fatalf("checkout contract: %v / %d", got, minted)
	}
	heartbeat := map[string]any{"action": "heartbeat", "id": child.ID, "lease": child.Lease}
	call(true, heartbeat, http.StatusNoContent)
	if err := f.orm.Where("id=?", child.ID).Take(&child).Error; err != nil || child.LeaseUntil > decision.Expires {
		t.Fatalf("renewal escaped approval deadline: %v / %v", child.LeaseUntil, err)
	}
	if err := f.s.verifyApprovedCIPoolAttemptTip(t.Context(), f.orm, worker, child, now); err != nil {
		t.Fatalf("protected tip not recognized at dispatch: %v", err)
	}
	native.run(workspace, "--remote", "branch", "unprotect", tip.ID)
	if err := f.s.verifyApprovedCIPoolAttemptTip(t.Context(), f.orm, worker, child, now); !errors.Is(err, errStatusScope) {
		t.Fatalf("unprotected tip still eligible for lease operations: %v", err)
	}
	call(true, checkout, http.StatusConflict)
	call(true, heartbeat, http.StatusConflict)
	if minted != 1 {
		t.Fatal("unprotected source issued a new checkout credential")
	}
	native.commit(workspace, "README.md", "advanced fixture")
	f.request(t, "DELETE", url+"/"+uuid.NewString(), other, nil, 409)
	f.request(t, "DELETE", url+"/"+decision.ID, other, nil, 204)
	call(true, checkout, http.StatusConflict)
	if _, found, err := f.s.FindRunnerCheckout(t.Context(), child.Lease); found || err != nil {
		t.Fatalf("revoked attempt still resolves: %v / %v", found, err)
	}

	f.request(t, "PUT", url, other, input, 409)
	var events []string
	if err := f.orm.Table("repository_audit_events").Where("repository_id=?", f.repoID).Order("occurred_at").Pluck("action", &events).Error; err != nil ||
		!slices.Equal(events, []string{"approve_ci_pipeline_job", "revoke_ci_pipeline_job_approval"}) {
		t.Fatalf("approval audit events: %+v / %v", events, err)
	}
	// Retrying the old approval cannot publish a replacement. A distinct
	// run on the new protected revision can complete through the same worker.
	native.run(workspace, "--remote", "branch", "protect", tip.ID)
	freshTip, live := branchFromInfo(parseLoreEvents(native.run(workspace, "--remote", "branch", "info", tip.ID)), tip.ID)
	if !live || freshTip.Revision == tip.Latest {
		t.Fatal("fixture did not advance protected branch")
	}
	fresh, err := cijob.NewDAGRun(uuid.NewString(), f.repoID, nativeID, freshTip.ID, freshTip.Revision, digest,
		[]cijob.DAGJobSpec{{Name: "deploy", RequiresApproval: true}})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.orm.Create(&fresh).Error; err != nil {
		t.Fatal(err)
	}
	newer := root
	newer.ID, newer.Branch, newer.Revision = fresh.ID, freshTip.ID, freshTip.Revision
	if err := f.orm.Create(&newer).Error; err != nil {
		t.Fatal(err)
	}
	freshPin := cijob.DAGApprovalPin{NativeID: nativeID, Branch: freshTip.ID, Revision: freshTip.Revision, PlanSHA256: digest}
	if _, err := cijob.ApproveDAGJob(t.Context(), f.orm, f.repoID, fresh.ID, "deploy", other, owner, freshPin, time.Now().Unix(), time.Now().Add(time.Minute).Unix()); err != nil {
		t.Fatal(err)
	}
	second := call(true, claim, http.StatusOK)
	if second["revision"] != freshTip.Revision || second["pipeline_approval"] == decision.ID {
		t.Fatalf("wrong retry authority: %v", second)
	}
	finish := map[string]any{"action": "finish", "id": second["id"], "lease": second["lease"], "result": "success"}
	call(false, finish, http.StatusConflict)
	call(true, finish, http.StatusNoContent)
	call(true, finish, http.StatusNoContent)
	finish["result"] = "failure"
	call(true, finish, http.StatusConflict)
	if err := f.orm.Where("id=?", fresh.ID).Take(&newer).Error; err != nil || newer.State != "success" || newer.Finished == 0 {
		t.Fatalf("graph did not finish: %s / %v", newer.State, err)
	}
}

func TestCIPoolDAGApprovalClaimsBindSeparateAuthority(t *testing.T) {
	f := newCISharedAdminFixture(t)
	ctx, now := t.Context(), time.Now().Unix()
	author, approver := f.seed.OwnerID, f.seed.OutsiderID
	f.exec(t, "INSERT INTO repository_collaborators (id,repository_id,user_id,role,created_at) VALUES (?,?,?,'admin',?)",
		uuid.NewString(), f.repoID, approver, nowTimestamp())
	pin := cijob.DAGApprovalPin{NativeID: f.nativeID, Branch: f.nativeID, Revision: strings.Repeat("b", 64), PlanSHA256: strings.Repeat("c", 64)}
	graph, err := cijob.NewDAGRun(uuid.NewString(), f.repoID, pin.NativeID, pin.Branch, pin.Revision, pin.PlanSHA256,
		[]cijob.DAGJobSpec{{Name: "prepare"}, {Name: "deploy", Stage: 1, RequiresApproval: true}})
	if err != nil {
		t.Fatal(err)
	}
	parent := cijob.PoolRun{ID: graph.ID, RepositoryID: f.repoID, NativeID: pin.NativeID, Branch: pin.Branch, Revision: pin.Revision,
		ActorID: author, DAGRole: ciDAGApprovalRoot, State: "queued", Created: now, Executor: "docker"}
	worker := cijob.SharedPoolRunner{ID: uuid.NewString(), Scope: ciSharedRepository, ScopeID: f.repoID, NativeID: f.nativeID,
		ActorID: author, Executor: "docker", OS: "linux", Arch: "amd64", RunUntagged: true, ExpiresAt: now + 300}
	for _, row := range []any{&graph, &parent, &worker} {
		if err := f.orm.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	claim := func(worker cijob.SharedPoolRunner, gated bool, time int64) cijob.PoolRun {
		t.Helper()
		var run cijob.PoolRun
		err := f.orm.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			var err error
			if gated {
				run, err = f.s.claimApprovedCIPoolDAG(ctx, tx, worker, time)
			} else {
				run, err = f.s.claimCIPoolDAG(ctx, tx, worker, time, 0, "")
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return run
	}
	badWorker := worker
	badWorker.Scope, badWorker.Executor = ciSharedInstance, "kubernetes"
	if claim(worker, false, now).ID != "" || claim(badWorker, true, now).ID != "" {
		t.Fatal("legacy or unsupported worker was assigned the gated graph")
	}
	prepare := claim(worker, true, now)
	if prepare.DAGJob != "prepare" || !prepare.DAGApprovalProtocol || prepare.ActorID != "" || prepare.DAGApprovalID != "" || prepare.DAGOutputCapability != "" {
		t.Fatalf("incorrect preparatory dispatch: %+v", prepare)
	}
	if grant, found, err := f.s.FindRunnerCheckout(ctx, prepare.Lease); err != nil || !found || grant.ActorID != author {
		t.Fatalf("native resolver did not carry the preparatory attempt authority: %+v / %v / %v", grant, found, err)
	}
	authorize := func(child cijob.PoolRun, wantApprover string, at int64) {
		t.Helper()
		repo, who, proof, err := f.s.approvedCIPoolAttemptAuthority(ctx, f.orm, worker, child, at, false)
		if err != nil || repo.ID != f.repoID || who != author || proof.Approver != wantApprover {
			t.Fatalf("incorrect approval-aware authority: %s / %+v / %v", who, proof, err)
		}
	}
	authorize(prepare, "", now)
	if err := cijob.FinishDAGJob(ctx, f.orm, f.repoID, graph.ID, prepare.DAGJob, worker.ID, prepare.Lease, "passed", now+1); err != nil {
		t.Fatal(err)
	}
	f.exec(t, "UPDATE ci_pool_runs SET state='success', finished=? WHERE id=?", now+1, prepare.ID)
	if claim(worker, true, now+1).ID != "" {
		t.Fatal("deployment dispatched before approval")
	}
	f.s.ciVariableVault = civariable.NewVault([]byte("disposable-approval-test-material"))
	f.s.registerCIVariables(f.mux)
	const variable = "UNSUPPORTED_FIXTURE"
	varURL := "/api/v1/repos/" + f.repoID + "/ci-variables/" + variable
	f.request(t, "PUT", varURL, author, map[string]any{
		"visibility": "masked_and_hidden", "kind": "variable", "protected": true, "expand": false, "value": "disposable-variable-key",
	}, 200)
	approval, err := cijob.ApproveDAGJob(ctx, f.orm, f.repoID, graph.ID, "deploy", approver, author, pin, now+1, now+20)
	if err != nil {
		t.Fatal(err)
	}
	if claim(worker, true, now+2).ID != "" {
		t.Fatal("approval-aware graph cannot use unsupported managed variables")
	}
	f.request(t, "DELETE", varURL, author, nil, 204)
	deploy := claim(worker, true, now+2)
	if deploy.DAGJob != "deploy" || deploy.DAGApprovalID != approval || deploy.LeaseUntil != now+20 || deploy.ActorID != "" {
		t.Fatalf("deployment lost its exact approval or deadline: %+v", deploy)
	}
	authorize(deploy, approver, now+2)
	if grant, found, err := f.s.FindRunnerCheckout(ctx, deploy.Lease); err != nil || !found || grant.ActorID != author || grant.LeaseUntil.Unix() != now+20 {
		t.Fatalf("native resolver did not carry the approval deadline: %+v / %v / %v", grant, found, err)
	}
	assertDenied := func(child cijob.PoolRun, at int64) {
		t.Helper()
		if _, _, _, err := f.s.approvedCIPoolAttemptAuthority(ctx, f.orm, worker, child, at, false); !errors.Is(err, errStatusScope) {
			t.Fatalf("invalid approval authority was not denied: %v", err)
		}
	}
	altered := deploy
	altered.DAGApprovalID = uuid.NewString()
	assertDenied(altered, now+2)
	assertDenied(deploy, now+20)
	f.exec(t, "UPDATE users SET suspended=TRUE WHERE id=?", approver)
	assertDenied(deploy, now+2)
}
