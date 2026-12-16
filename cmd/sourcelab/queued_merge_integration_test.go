package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/store"
	"github.com/google/uuid"
)

func TestOfficialLoreQueuedProtectedMergeAfterRestart(t *testing.T) {
	bin, daemon := os.Getenv("SOURCELAB_TEST_LORE"), os.Getenv("SOURCELAB_TEST_LORESERVER")
	if bin == "" || daemon == "" {
		t.Skip("official stock Lore binaries not supplied")
	}
	d := startMirrorInstance(t, bin, daemon)
	repo := d.create(t, "queued-protected")
	d.seed(t, repo, "base.txt", []byte("protected target"))
	base := d.seed(t, repo, "CODEOWNERS", []byte("feature.txt @queuewriter\n"))
	repoURL := "/api/v1/repos/" + repo.ID
	native := d.loreURL + "/" + repo.Native
	home := filepath.Join(t.TempDir(), "owner")
	mirrorLogin(t, bin, t.TempDir(), home, d.ca, d.webURL, native, d.owner.createManagedToken(t, "queued-merge-owner"))
	dir := filepath.Join(t.TempDir(), "native")
	mirrorCLI(t, bin, t.TempDir(), home, d.ca, "clone", native, dir)
	branch := mirrorField(t, mirrorCLI(t, bin, dir, home, d.ca, "repository", "info", native), "repositoryData", "defaultBranch")
	mirrorCLI(t, bin, dir, home, d.ca, "branch", "create", "feature", "--scope", "default")
	mirrorCLI(t, bin, dir, home, d.ca, "branch", "switch", "feature")
	mirrorWrite(t, filepath.Join(dir, "feature.txt"), []byte("reviewed addition"))
	mirrorCLI(t, bin, dir, home, d.ca, "stage", "feature.txt")
	mirrorCLI(t, bin, dir, home, d.ca, "commit", "Add reviewed feature")
	mirrorCLI(t, bin, dir, home, d.ca, "push")
	raw := mirrorCLI(t, bin, dir, home, d.ca, "--remote", "branch", "info", "feature")
	source := mirrorField(t, raw, "branchInfo", "id")
	head := mirrorField(t, raw, "branchInfo", "latestRemote")
	mirrorCLI(t, bin, dir, home, d.ca, "--remote", "branch", "protect", branch)

	writer := newSessionClient(t, d.webURL)
	writerID := writer.register(t, "queuewriter", "queuewriter@example.test", "disposable-strong-password")
	code, _ := d.owner.request(t, http.MethodPost, repoURL+"/collaborators", map[string]any{"user_id": writerID, "role": "write"})
	if code != 201 {
		t.Fatalf("write collaborator: %d", code)
	}
	writerHome := filepath.Join(t.TempDir(), "writer")
	mirrorLogin(t, bin, t.TempDir(), writerHome, d.ca, d.webURL, native, writer.createManagedToken(t, "queued-merge-writer"))
	direct := filepath.Join(t.TempDir(), "direct")
	mirrorCLI(t, bin, t.TempDir(), writerHome, d.ca, "clone", "--branch", branch, native, direct)
	mirrorWrite(t, filepath.Join(direct, "direct.txt"), []byte("must not push"))
	mirrorCLI(t, bin, direct, writerHome, d.ca, "stage", "direct.txt")
	mirrorCLI(t, bin, direct, writerHome, d.ca, "commit", "Try ordinary protected push")
	if _, err := e2eLoreRunErr(bin, direct, writerHome, d.ca, "push", branch); err == nil {
		t.Fatal("ordinary writer bypassed protected branch")
	}
	pullBody := map[string]any{"title": "Queued exact pins", "source": source, "target": branch}
	code, body := d.owner.request(t, http.MethodPost, repoURL+"/pulls", pullBody)
	var pull struct{ ID string }
	if code != 201 || json.Unmarshal(body, &pull) != nil || pull.ID == "" {
		t.Fatalf("open pull: %d %s", code, body)
	}
	path := repoURL + "/pulls/" + pull.ID + "/merge-job"
	pins := map[string]string{"head_revision": head, "base_revision": base}
	type jobResponse struct {
		Enabled bool
		Job     *struct {
			ID, State, Revision, Reason string
			SourceBranchDeleted         bool   `json:"source_branch_deleted"`
			SourceBranchDeleteError     string `json:"source_branch_delete_error"`
		}
	}
	read := func(client *sessionClient, method, url string, input any, want int) jobResponse {
		t.Helper()
		got, body := client.request(t, method, url, input)
		var out jobResponse
		if got != want || (want < 300 && json.Unmarshal(body, &out) != nil) {
			t.Fatalf("%s %s: %d want %d %s", method, url, got, want, body)
		}
		return out
	}
	if out := read(d.owner, "GET", path, nil, 200); out.Enabled || out.Job != nil {
		t.Fatal("feature started enabled")
	}
	read(d.owner, "POST", path, pins, 409)
	d.stop()
	config := filepath.Join(d.root, "sourcelab.toml")
	data, err := os.ReadFile(config)
	if err != nil {
		t.Fatal(err)
	}
	next := strings.Replace(string(data), "background_pull_merges = false", "background_pull_merges = true", 1)
	if next == string(data) {
		t.Fatal("missing feature flag")
	}
	mirrorWrite(t, config, []byte(next))
	d.stop = startMirrorProcess(t, d.root, d.webURL, config)
	db, err := store.Open(t.Context(), "sqlite:"+d.dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	code, body = d.owner.request(t, http.MethodPatch, repoURL+"/pull-settings", map[string]bool{"require_code_owner_approval": true})
	if code != http.StatusOK {
		t.Fatalf("enable pinned Code Owner rule: %d %s", code, body)
	}
	read(d.owner, "POST", path, pins, http.StatusConflict)
	review := uuid.NewString()
	if _, err = db.Exec(`INSERT INTO pull_request_discussion(id,pull_request_id,author_id,body,kind,verdict,head_revision,occurred_at)
	VALUES(?,?,?,'Pinned owner approves','review','approve',?,?)`, review, pull.ID, writerID, base, time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
		t.Fatal(err)
	}
	read(d.owner, "POST", path, pins, http.StatusConflict)
	if _, err = db.Exec("UPDATE pull_request_discussion SET head_revision=? WHERE id=?", head, review); err != nil {
		t.Fatal(err)
	}

	// Prevent claims while the first browser request disconnects and SourceLab
	// restarts, making the durable queue prerequisite deterministic.
	const holdClaim = `CREATE TRIGGER hold_disposable_merge_claim BEFORE UPDATE ON web_merge_jobs
		WHEN NEW.state='preparing' BEGIN SELECT RAISE(ABORT,'fixture worker hold'); END`
	const releaseClaim = "DROP TRIGGER hold_disposable_merge_claim"
	if _, err = db.Exec(holdClaim); err != nil {
		t.Fatal(err)
	}
	read(d.owner, "POST", path, map[string]string{"head_revision": strings.Repeat("a", 64), "base_revision": base}, 409)
	first := read(d.owner, "POST", path, pins, 202)
	if first.Job == nil || first.Job.State != "queued" {
		t.Fatalf("not queued: %+v", first)
	}
	duplicate := read(d.owner, "POST", path, pins, 202)
	if duplicate.Job == nil || duplicate.Job.ID != first.Job.ID {
		t.Fatal("duplicate request created a second job")
	}
	read(writer, "DELETE", path+"?job_id="+first.Job.ID, nil, 409)
	cancelled := read(d.owner, "DELETE", path+"?job_id="+first.Job.ID, nil, 200)
	if cancelled.Job == nil || cancelled.Job.State != "cancelled" {
		t.Fatal("queued cancellation was not persisted")
	}
	// Tightening the live instance policy after admission must be observed by
	// the actual background worker, not just by the HTTP server.
	setInstancePolicy := func(t *testing.T, key string, value any) {
		t.Helper()
		const endpoint = "/api/v1/admin/configuration"
		var snapshot instanceconfig.Snapshot
		drillJSON(t, d.owner, http.MethodGet, endpoint, nil, &snapshot, http.StatusOK)
		drillJSON(t, d.owner, http.MethodPatch, endpoint, map[string]any{
			"revision": snapshot.Revision, "changes": map[string]any{key: value},
		}, nil, http.StatusOK)
	}
	for _, change := range []struct {
		key           string
		enable, reset any
	}{
		// The exact-head Code Owner approval above already satisfies a minimum of one.
		{instanceconfig.MinimumWebMergeApprovalsKey, 2, 0},
		{instanceconfig.RequiredWebMergeChecksKey, []string{"ci/instance-required"}, []string{}},
	} {
		t.Run(change.key, func(t *testing.T) {
			var requested jobResponse
			drillJSON(t, d.owner, http.MethodPost, path, pins, &requested, http.StatusAccepted)
			if requested.Job == nil || requested.Job.State != "queued" {
				t.Fatalf("policy regression fixture did not queue: %+v", requested)
			}
			setInstancePolicy(t, change.key, change.enable)
			if _, err = db.Exec(releaseClaim); err != nil {
				t.Fatal(err)
			}
			deadline := time.Now().Add(12 * time.Second)
			for {
				var result jobResponse
				drillJSON(t, d.owner, http.MethodGet, path, nil, &result, http.StatusOK)
				if result.Job == nil || result.Job.ID != requested.Job.ID {
					t.Fatal("worker replaced durable identity")
				}
				if result.Job.State == "failed" {
					if result.Job.Revision != "" || !strings.Contains(result.Job.Reason, "review requirements changed") {
						t.Fatalf("policy change was not enforced before publication: %+v", result.Job)
					}
					break
				}
				if result.Job.State != "queued" && result.Job.State != "preparing" || time.Now().After(deadline) {
					t.Fatalf("worker did not stop on changed instance policy: %+v", result.Job)
				}
				time.Sleep(100 * time.Millisecond)
			}
			raw := mirrorCLI(t, bin, dir, home, d.ca, "--remote", "branch", "info", branch)
			if actual := mirrorField(t, raw, "branchInfo", "latestRemote"); actual != base {
				t.Fatal("native target advanced despite changed instance policy")
			}
			if _, err = db.Exec(holdClaim); err != nil {
				t.Fatal(err)
			}
			setInstancePolicy(t, change.key, change.reset)
		})
		if t.Failed() {
			t.FailNow()
		}
	}
	setInstancePolicy(t, instanceconfig.RequiredWebMergeChecksKey, []string{"ci/queue-proof"})
	read(d.owner, "POST", path, pins, http.StatusConflict)
	waitPins := map[string]any{"head_revision": head, "base_revision": base, "wait_for_required_checks": true, "delete_source_branch": true}
	// External checks are not the sole blocker until the exact Code Owner
	// review is present. An explicit waiting request must respect both.
	if _, err = db.Exec("UPDATE pull_request_discussion SET head_revision=? WHERE id=?", base, review); err != nil {
		t.Fatal(err)
	}
	read(d.owner, "POST", path, waitPins, http.StatusConflict)
	if _, err = db.Exec("UPDATE pull_request_discussion SET head_revision=? WHERE id=?", head, review); err != nil {
		t.Fatal(err)
	}
	waiting := read(d.owner, "POST", path, waitPins, http.StatusAccepted)
	if waiting.Job == nil || waiting.Job.State != "waiting_checks" {
		t.Fatal("explicit exact wait was not durably recorded")
	}
	cancelWait := read(d.owner, "DELETE", path+"?job_id="+waiting.Job.ID, nil, http.StatusOK)
	if cancelWait.Job == nil || cancelWait.Job.State != "cancelled" {
		t.Fatal("waiting job could not be cancelled")
	}
	var credential struct{ Token string }
	drillJSON(t, d.owner, http.MethodPost, repoURL+"/revision-status-credentials", map[string]any{
		"context": "ci/queue-proof", "expires_in_days": 30,
	}, &credential, http.StatusCreated)
	second := read(d.owner, "POST", path, waitPins, 202)
	if second.Job == nil || second.Job.ID == first.Job.ID {
		t.Fatal("explicit new request did not create new receipt")
	}
	read(d.owner, "DELETE", path+"?job_id="+first.Job.ID, nil, 409)
	read(d.owner, "POST", strings.TrimSuffix(path, "-job"), map[string]any{}, 409)
	d.stop()
	d.stop = startMirrorProcess(t, d.root, d.webURL, config)
	out := read(d.owner, "GET", path, nil, 200)
	if out.Job == nil || out.Job.ID != second.Job.ID || out.Job.State != "waiting_checks" {
		t.Fatal("exact waiting receipt did not survive restart")
	}
	// Hold the web receipt after Lore has accepted the push. This makes the
	// restart fixture exercise read-back, not a second execution.
	if _, err = db.Exec(`CREATE TRIGGER hold_disposable_merge_receipt BEFORE UPDATE ON pull_requests
		WHEN NEW.state='merged' BEGIN SELECT RAISE(ABORT,'fixture receipt hold'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(releaseClaim); err != nil {
		t.Fatal(err)
	}
	// The official native source revision must receive the authenticated report;
	// preparation is still subject to the ordinary publication path below.
	statusPayload, err := json.Marshal(map[string]string{"branch_id": source, "revision": head, "state": "success", "description": "Exact native wait completed"})
	if err != nil {
		t.Fatal(err)
	}
	report, err := http.NewRequestWithContext(t.Context(), http.MethodPost, d.webURL+"/api/v1/ci/revision-status", bytes.NewReader(statusPayload))
	if err != nil {
		t.Fatal(err)
	}
	report.Header.Set("Authorization", "Bearer "+credential.Token)
	report.Header.Set("Content-Type", "application/json")
	reported, err := (&http.Client{Timeout: 10 * time.Second}).Do(report)
	if err != nil {
		t.Fatal(err)
	}
	_ = reported.Body.Close()
	if reported.StatusCode != http.StatusNoContent {
		t.Fatalf("native check report was not accepted: %d", reported.StatusCode)
	}
	// This independent owner request uses the pre-existing synchronous
	// readiness reader (transparent stock branch-info), not job state.
	nativeConfirmed := func(expected string) bool {
		code, raw := d.owner.request(t, "GET", strings.TrimSuffix(path, "-job"), nil)
		var response struct{ State, Reason, Revision string }
		return code == 200 && json.Unmarshal(raw, &response) == nil && response.State == "pending" &&
			response.Revision == expected && strings.Contains(response.Reason, "Lore has the merge revision")
	}

	deadline := time.Now().Add(30 * time.Second)
	var accepted string
	for time.Now().Before(deadline) {
		out = read(d.owner, "GET", path, nil, 200)
		if out.Job != nil && out.Job.State == "publishing" && out.Job.Revision != "" && nativeConfirmed(out.Job.Revision) {
			accepted = out.Job.Revision
			break
		}
		if out.Job != nil && (out.Job.State == "indeterminate" || out.Job.State == "failed") {
			t.Fatalf("job did not publish: %s: %s", out.Job.State, out.Job.Reason)
		}
		time.Sleep(150 * time.Millisecond)
	}
	if accepted == "" {
		t.Fatal("native push was not verified before simulated restart")
	}
	read(d.owner, "DELETE", path+"?job_id="+second.Job.ID, nil, 409)
	d.stop()
	if _, err = db.Exec("DROP TRIGGER hold_disposable_merge_receipt"); err != nil {
		t.Fatal(err)
	}
	// Simulate wall-clock expiry of the crashed publish lease, without
	// modifying the saved identity, exact pins, or candidate.
	if _, err = db.Exec("UPDATE web_merge_jobs SET next_at=0 WHERE id=?", second.Job.ID); err != nil {
		t.Fatal(err)
	}
	d.stop = startMirrorProcess(t, d.root, d.webURL, config)
	deadline = time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		out = read(d.owner, "GET", path, nil, 200)
		if out.Job == nil || out.Job.ID != second.Job.ID {
			t.Fatal("durable identity changed")
		}
		switch out.Job.State {
		case "merged":
			if out.Job.Revision != accepted || out.Job.Revision == base || out.Job.Revision == head {
				t.Fatal("verified merge has invalid revision")
			}
			if !out.Job.SourceBranchDeleted || out.Job.SourceBranchDeleteError != "" {
				t.Fatalf("queued merge did not confirm the requested archive: %+v", out.Job)
			}
			var recorded string
			if err := db.QueryRow("SELECT merged_revision FROM pull_requests WHERE id=?", pull.ID).Scan(&recorded); err != nil || recorded != accepted {
				t.Fatalf("receipt did not record verified native revision: %v", err)
			}
			archivedSource := mirrorCLI(t, bin, dir, home, d.ca, "--remote", "branch", "info", source)
			if !strings.Contains(archivedSource, `"archived":true`) || !strings.Contains(archivedSource, head) {
				t.Fatalf("queued merge did not archive the source branch while keeping its history: %s", archivedSource)
			}
			read(d.owner, "DELETE", path+"?job_id="+second.Job.ID, nil, 409)
			return
		case "failed", "indeterminate":
			t.Fatalf("unexpected terminal state %s: %s", out.Job.State, out.Job.Reason)
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for durable merge: %+v", out.Job)
}
