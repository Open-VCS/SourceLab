package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/cijob"
	"github.com/Open-VCS/SourceLab/internal/repoapi"
	"github.com/Open-VCS/SourceLab/internal/store"
	"github.com/Open-VCS/sourcelab-runner/pipeline"
	"github.com/google/uuid"
)

func TestOfficialLoreApprovalCheckoutBoundary(t *testing.T) {
	cli, daemon := os.Getenv("SOURCELAB_TEST_LORE"), os.Getenv("SOURCELAB_TEST_LORESERVER")
	if cli == "" || daemon == "" {
		t.Skip("stock Lore binaries not supplied")
	}
	web, browser := os.Getenv("SOURCELAB_TEST_CI_APPROVAL_WEB"), os.Getenv("SOURCELAB_TEST_CI_APPROVAL_BROWSER")
	d := startMirrorInstanceWithAuthAndWeb(t, cli, daemon, true, web)
	repo := d.create(t, "approval-pipeline")
	plan := []byte(`version: 2
stages: [deploy]
jobs:
  - name: Deploy
    stage: deploy
    requires_approval: true
    steps: [[/bin/sh, -ec, 'test -s .sourcelab-ci.yml; test ! -e .lore; test -z "${LORE_TOKEN:-}"; test -z "${SOURCELAB_ARTIFACT_DIR:-}"; printf "verified-approved-docker-job\n"']]
`)
	initial := d.seed(t, repo, pipeline.Filename, plan)
	roots, err := os.ReadFile(d.ca)
	if err != nil {
		t.Fatal(err)
	}
	auth, err := os.ReadFile(d.authCA)
	if err != nil {
		t.Fatal(err)
	}
	paths := t.TempDir()
	trust := filepath.Join(paths, "trust.pem")
	mirrorWrite(t, trust, append(roots, auth...))
	ownerHome := filepath.Join(paths, "owner")
	remote := d.loreURL + "/" + repo.Native
	mirrorLogin(t, cli, paths, ownerHome, trust, d.authURL, remote, d.owner.createManagedToken(t, "approval-owner"))
	branch := mirrorField(t, mirrorCLI(t, cli, paths, ownerHome, trust, "repository", "info", remote), "repositoryData", "defaultBranch")
	workspace := filepath.Join(paths, "checkout")
	mirrorCLI(t, cli, paths, ownerHome, trust, "clone", remote, workspace)
	base := "/api/v1/repos/" + repo.ID
	endpoint := base + "/ci-pipelines"
	digest := sha256.Sum256(plan)
	planSHA := hex.EncodeToString(digest[:])
	queue := map[string]any{"branch_id": branch, "revision": initial, "parallel": true, "approval_plan_sha256": planSHA}
	drillJSON(t, d.owner, http.MethodPost, endpoint, queue, nil, 409)
	mirrorCLI(t, cli, workspace, ownerHome, trust, "--remote", "branch", "protect", branch)
	revision := mirrorField(t, mirrorCLI(t, cli, workspace, ownerHome, trust, "--remote", "branch", "info", branch), "branchInfo", "latestRemote")
	other := newSessionClient(t, d.webURL)
	approver := other.register(t, "approver", "approver@example.test", "disposable-approver-password")
	db, err := store.OpenGORM(t.Context(), "sqlite://"+d.dbPath)
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	if _, err := sqlDB.Exec("INSERT INTO repository_collaborators (id, repository_id, user_id, role, created_at) VALUES (?,?,?,'admin',?)",
		uuid.NewString(), repo.ID, approver, time.Now().UTC().Format(time.RFC3339)); err != nil {
		t.Fatal(err)
	}
	previewPath := base + "/ci-pipeline-plan?branch=" + branch + "&revision=" + revision
	var preview struct {
		Digest string `json:"approval_plan_sha256"`
		Jobs   []struct {
			RequiresApproval bool `json:"requires_approval"`
		}
	}
	drillJSON(t, d.owner, http.MethodGet, previewPath, nil, &preview, 200)
	if preview.Digest != planSHA || len(preview.Jobs) != 1 || !preview.Jobs[0].RequiresApproval {
		t.Fatal("preview did not bind the deployment approval plan")
	}
	queue["revision"] = revision
	delete(queue, "approval_plan_sha256")
	drillJSON(t, d.owner, http.MethodPost, endpoint, queue, nil, 422)
	queue["parallel"] = false
	drillJSON(t, d.owner, http.MethodPost, endpoint, queue, nil, 422)
	queue["parallel"] = true
	queue["approval_plan_sha256"] = strings.Repeat("c", 64)
	drillJSON(t, d.owner, http.MethodPost, endpoint, queue, nil, 409)
	queue["approval_plan_sha256"] = preview.Digest
	queue["executor"] = "kubernetes"
	drillJSON(t, d.owner, http.MethodPost, endpoint, queue, nil, 422)
	delete(queue, "executor")
	var queued struct {
		ID               string
		RequiresApproval bool `json:"approval_required"`
	}
	drillJSON(t, d.owner, http.MethodPost, endpoint, queue, &queued, 201)
	if !queued.RequiresApproval || queued.ID == "" {
		t.Fatal("gated plan did not enter the approval-aware queue")
	}
	jobsURL := endpoint + "/" + queued.ID + "/jobs"
	decisionURL := jobsURL + "/Deploy/approval"
	type status struct {
		Context struct {
			Digest      string `json:"plan_sha256"`
			CanApprove  bool   `json:"can_approve"`
			QueuedByYou bool   `json:"queued_by_you"`
		} `json:"approval_context"`
		Jobs []struct {
			State    string
			Approval *struct{ ID string }
		}
	}
	var initialJobs status
	drillJSON(t, d.owner, http.MethodGet, jobsURL, nil, &initialJobs, 200)
	if initialJobs.Context.Digest != planSHA || initialJobs.Context.CanApprove || !initialJobs.Context.QueuedByYou || len(initialJobs.Jobs) != 1 || initialJobs.Jobs[0].State != "awaiting_approval" {
		t.Fatal("self-approval was offered")
	}
	var otherView status
	drillJSON(t, other, http.MethodGet, jobsURL, nil, &otherView, 200)
	if !otherView.Context.CanApprove || otherView.Context.QueuedByYou {
		t.Fatal("independent approval was not offered")
	}
	code, body := d.owner.request(t, http.MethodPost, "/api/v1/repos/"+repo.ID+"/ci-shared-runners", map[string]any{
		"name": "Approval fixture", "expires_in_days": 1, "executor": "docker", "os": "linux", "arch": "amd64", "run_untagged": true,
	})
	var worker struct{ Token string }
	if code != 201 || json.Unmarshal(body, &worker) != nil || !strings.HasPrefix(worker.Token, "sl_shared_runner_") {
		t.Fatalf("runner registration HTTP %d", code)
	}
	header := http.Header{}
	header.Set(pipeline.DAGApprovalHeader, pipeline.DAGApprovalHeaderValue)
	call := func(fields map[string]string, expected int) map[string]string {
		t.Helper()
		res, err := machineRequestWithHeaders(d.webURL+repoapi.CIPoolWorkerPath, worker.Token, fields, header)
		if err != nil || res.status != expected {
			t.Fatalf("%s status %d want %d: %v", fields["action"], res.status, expected, err)
		}
		var wire map[string]string
		if expected == 200 && json.Unmarshal(res.body, &wire) != nil {
			t.Fatal("invalid worker response")
		}
		return wire
	}
	claim := map[string]string{"action": "claim", "executor": "docker", "os": "linux", "arch": "amd64", "pipeline_protocol": "dag-v1"}
	call(claim, http.StatusNoContent)
	approve := map[string]string{"branch_id": branch, "revision": revision, "plan_sha256": planSHA}
	drillJSON(t, d.owner, http.MethodPut, decisionURL, approve, nil, 409)
	var receipt struct {
		ID string `json:"approval_id"`
	}
	drillJSON(t, other, http.MethodPut, decisionURL, approve, &receipt, 201)
	decision := receipt.ID
	var approved status
	drillJSON(t, other, http.MethodGet, jobsURL, nil, &approved, 200)
	if decision == "" || len(approved.Jobs) != 1 || approved.Jobs[0].Approval == nil || approved.Jobs[0].Approval.ID != decision {
		t.Fatal("approval receipt absent from admin inspection")
	}

	job := call(claim, http.StatusOK)
	if job["pipeline_protocol"] != pipeline.DAGApprovalProtocol || job["pipeline_approval"] != decision || job["revision"] != revision || job["pipeline_digest"] != planSHA || job["lore_token"] != "" {
		t.Fatal("unexpected claim authority")
	}
	checkout := map[string]string{"action": "checkout", "id": job["id"], "lease": job["lease"]}
	issued := call(checkout, http.StatusOK)
	token := issued["lore_token"]
	if token == "" || issued["pipeline_approval"] != decision {
		t.Fatal("missing live approved checkout")
	}
	runnerHome := filepath.Join(paths, "runner")
	mirrorLogin(t, cli, paths, runnerHome, trust, d.authURL, remote, token)
	materialized := filepath.Join(paths, "pinned")
	mirrorCLI(t, cli, paths, runnerHome, trust, "clone", "--revision", branch+"@"+revision, remote, materialized)
	raw, err := os.ReadFile(filepath.Join(materialized, pipeline.Filename))
	if err != nil || sha256.Sum256(raw) != digest {
		t.Fatal("native checkout did not return the approved plan")
	}
	drillJSON(t, other, http.MethodDelete, decisionURL+"/"+decision, nil, nil, 204)
	call(checkout, http.StatusConflict)
	// Stock CLI login can save credentials without acquiring a native
	// repository grant. Assert the denial at the clone authorization boundary.
	revokedHome := filepath.Join(paths, "revoked")
	mirrorLogin(t, cli, paths, revokedHome, trust, d.authURL, remote, token)
	denied := filepath.Join(paths, "denied-checkout")
	attempt := e2eLoreCommand(cli, paths, revokedHome, trust, "clone", "--revision", branch+"@"+revision, remote, denied)
	if out, err := attempt.CombinedOutput(); err == nil || !strings.Contains(string(out), "Not found") || !strings.Contains(string(out), "Failed to resolve repository") {
		t.Fatalf("fresh native clone did not conceal the private repository after revocation: %v (%s)", err, strings.ReplaceAll(string(out), token, "[redacted]"))
	}
	if _, err := os.Stat(filepath.Join(denied, pipeline.Filename)); !os.IsNotExist(err) {
		t.Fatalf("denied checkout returned data: %v", err)
	}
	// The same endpoint remains healthy and the same revision is still
	// visible to an independently entitled native user.
	mirrorCLI(t, cli, paths, ownerHome, trust, "clone", "--revision", branch+"@"+revision, remote, filepath.Join(paths, "owner-control"))
	t.Run("deployment_target_freeze", func(t *testing.T) {
		targets := base + "/ci-deployment-targets"
		var target cijob.DeploymentTarget
		drillJSON(t, d.owner, http.MethodPost, targets, map[string]string{
			"name": "Staging", "branch_id": branch, "revision": revision, "job_name": "Unknown",
		}, nil, 422)
		createTarget := map[string]string{"name": "Staging", "branch_id": branch, "revision": revision, "job_name": "Deploy"}
		proof := d.owner.csrf
		d.owner.csrf = ""
		status, _ := d.owner.request(t, http.MethodPost, targets, createTarget)
		d.owner.csrf = proof
		if status != 401 && status != 403 {
			t.Fatalf("target creation without browser mutation proof: %d", status)
		}
		drillJSON(t, d.owner, http.MethodPost, targets, createTarget, &target, 201)
		if target.ID == "" || target.Generation != 1 || target.Frozen || target.Job != "Deploy" {
			t.Fatal("did not create the exact approval target")
		}
		drillJSON(t, d.owner, http.MethodPost, targets, createTarget, nil, 409)
		targetURL := targets + "/" + target.ID
		toggle := func(frozen bool) {
			t.Helper()
			before := target.Generation
			drillJSON(t, d.owner, http.MethodPatch, targetURL, map[string]any{
				"frozen": frozen, "generation": before,
			}, &target, 200)
			if target.Frozen != frozen || target.Generation != before+1 {
				t.Fatal("freeze change did not commit the new policy generation")
			}
		}
		jobStatus := func(frozen bool, expected, decisionID string) {
			t.Helper()
			var observed struct {
				Jobs []struct {
					State  string
					Target *struct {
						Name   string
						Frozen bool
					} `json:"deployment_target"`
					Approval *struct{ ID string }
				}
			}
			drillJSON(t, other, http.MethodGet, jobsURL, nil, &observed, 200)
			if len(observed.Jobs) != 1 || observed.Jobs[0].State != expected ||
				observed.Jobs[0].Target == nil || observed.Jobs[0].Target.Frozen != frozen || observed.Jobs[0].Target.Name != "Staging" {
				t.Fatalf("unexpected deployment target view: %+v", observed)
			}
			approval := observed.Jobs[0].Approval
			if decisionID == "" && approval != nil || decisionID != "" && (approval == nil || approval.ID != decisionID) {
				t.Fatal("job view showed an incorrect approval decision")
			}
		}
		var stale struct {
			ID string `json:"approval_id"`
		}
		drillJSON(t, other, http.MethodPut, decisionURL, approve, &stale, 201)
		toggle(true)
		jobStatus(true, "awaiting_approval", "")
		drillJSON(t, other, http.MethodPut, decisionURL, approve, nil, 409)
		call(claim, http.StatusNoContent)
		drillJSON(t, d.owner, http.MethodPatch, targetURL, map[string]any{"frozen": false, "generation": 1}, nil, 409)
		toggle(false)
		jobStatus(false, "awaiting_approval", "")
		call(claim, http.StatusNoContent)
		var fresh struct {
			ID string `json:"approval_id"`
		}
		drillJSON(t, other, http.MethodPut, decisionURL, approve, &fresh, 201)
		if fresh.ID == "" || fresh.ID == stale.ID {
			t.Fatal("unfreeze reused an earlier approval")
		}
		jobStatus(false, "queued", fresh.ID)
		attempt := call(claim, http.StatusOK)
		workerRequest := func(action string) map[string]string {
			return map[string]string{"action": action, "id": attempt["id"], "lease": attempt["lease"]}
		}
		approved := call(workerRequest("checkout"), http.StatusOK)
		checkedToken := approved["lore_token"]
		if checkedToken == "" {
			t.Fatal("fresh independently approved lease has no checkout authority")
		}
		freezeUser := filepath.Join(paths, "freeze-controls")
		mirrorLogin(t, cli, paths, freezeUser, trust, d.authURL, remote, checkedToken)
		mirrorCLI(t, cli, paths, freezeUser, trust, "clone", "--revision", branch+"@"+revision, remote, filepath.Join(paths, "freeze-native-positive"))
		toggle(true)
		jobStatus(true, "running", "")
		call(workerRequest("checkout"), http.StatusConflict)
		call(workerRequest("heartbeat"), http.StatusConflict)
		finish := workerRequest("finish")
		finish["result"] = "success"
		call(finish, http.StatusConflict)
		native := e2eLoreCommand(cli, paths, freezeUser, trust, "clone", "--revision", branch+"@"+revision, remote, filepath.Join(paths, "freeze-native-denied"))
		if out, err := native.CombinedOutput(); err == nil || !strings.Contains(string(out), "Failed to resolve repository") {
			t.Fatalf("the frozen target issued fresh native checkout authority: %v", err)
		}
		toggle(false)
		call(workerRequest("heartbeat"), http.StatusConflict)
		call(workerRequest("checkout"), http.StatusConflict)
		var audit struct{ Items []struct{ Action string } }
		drillJSON(t, d.owner, http.MethodGet, base+"/audit-log", nil, &audit, 200)
		counts := map[string]int{}
		for _, item := range audit.Items {
			counts[item.Action]++
		}
		if counts["create_ci_deployment_target"] != 1 || counts["freeze_ci_deployment_target"] != 2 || counts["unfreeze_ci_deployment_target"] != 2 {
			t.Fatalf("deployment target audit does not match committed transitions: %+v", counts)
		}
	})
	if runner := os.Getenv("SOURCELAB_TEST_APPROVAL_DOCKER_RUNNER"); runner != "" {
		drillJSON(t, d.owner, http.MethodPost, endpoint+"/"+queued.ID+"/cancel", nil, nil, 200)
		runApprovedDockerWorkload(t, d, other, repo, worker.Token, runner, cli, trust, queue, approve)
	}
	if browser != "" {
		if web == "" {
			t.Fatal("native browser rehearsal needs the built web directory")
		}
		if os.Getenv("SOURCELAB_TEST_APPROVAL_DOCKER_RUNNER") == "" {
			drillJSON(t, d.owner, http.MethodPost, endpoint+"/"+queued.ID+"/cancel", nil, nil, 200)
		}
		child := exec.CommandContext(t.Context(), "node", browser, d.webURL, repo.ID, branch, revision, planSHA)
		if out, err := child.CombinedOutput(); err != nil {
			t.Fatalf("native approval browser: %v (%s)", err, out)
		} else {
			t.Logf("native approval browser: %s", out)
		}
	}
}
