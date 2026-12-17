package main

import (
	"context"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/cijob"
	"github.com/Open-VCS/SourceLab/internal/repoapi"
	"github.com/Open-VCS/SourceLab/internal/store"
)

func TestOfficialLoreProjectRunnerPool(t *testing.T) {
	bin, daemon := os.Getenv("SOURCELAB_TEST_LORE"), os.Getenv("SOURCELAB_TEST_LORESERVER")
	if bin == "" || daemon == "" {
		t.Skip("stock Lore binaries not supplied")
	}
	t.Setenv("NO_PROXY", "localhost,127.0.0.1,::1")
	t.Setenv("no_proxy", "localhost,127.0.0.1,::1")
	d := startMirrorInstance(t, bin, daemon)
	repo := d.create(t, "ci-pool")
	foreign := d.create(t, "ci-pool-unrelated")
	d.seed(t, repo, ".sourcelab-ci.yml", []byte("version: 1\nsteps:\n  - [printf, source-pinned-message]\n"))
	pin := d.seed(t, repo, "input.txt", []byte("original pin"))
	foreignPin := d.seed(t, foreign, "foreign.txt", []byte("not eligible"))
	remote := d.loreURL + "/" + repo.Native
	home, dir := filepath.Join(t.TempDir(), "home"), filepath.Join(t.TempDir(), "native")
	mirrorLogin(t, bin, t.TempDir(), home, d.ca, d.webURL, remote, d.owner.createManagedToken(t, "pool-native-writer"))
	mirrorCLI(t, bin, t.TempDir(), home, d.ca, "clone", remote, dir)
	branch := mirrorField(t, mirrorCLI(t, bin, dir, home, d.ca, "repository", "info", remote), "repositoryData", "defaultBranch")
	path := "/api/v1/repos/" + repo.ID
	admin := func(method, suffix string, fields any, status int) []byte {
		t.Helper()
		code, body := d.owner.request(t, method, path+suffix, fields)
		if code != status {
			t.Fatalf("%s %s: HTTP %d, want %d", method, suffix, code, status)
		}
		return body
	}
	input := func(rev string) map[string]string {
		return map[string]string{"branch_id": branch, "revision": rev}
	}
	// An unrelated native revision cannot be queued, and a valid job exists
	// independently of any registered Runner.
	admin(http.MethodPost, "/ci-pipelines", input(foreignPin), 422)
	var run cijob.PoolRun
	body := admin(http.MethodPost, "/ci-pipelines", input(pin), 201)
	if json.Unmarshal(body, &run) != nil || run.ID == "" || run.State != "queued" || run.RunnerID != "" || run.Revision != pin {
		t.Fatalf("manual pipeline did not queue verified immutable input")
	}
	var history struct {
		Items []struct{ ID, Revision, State string }
	}
	if b := admin(http.MethodGet, "/ci-pipeline-history", nil, 200); json.Unmarshal(b, &history) != nil ||
		len(history.Items) != 1 || history.Items[0].ID != run.ID || history.Items[0].Revision != pin || history.Items[0].State != "queued" {
		t.Fatalf("full repository router did not return the pinned pipeline history: %s", b)
	}
	// A new native push must not replace the manually requested exact source.
	d.seed(t, repo, ".sourcelab-ci.yml", []byte("version: 1\nsteps:\n  - [printf, advanced-unexpected-message]\n"))
	second := d.seed(t, repo, "input.txt", []byte("new branch tip"))
	if second == pin {
		t.Fatal("branch did not advance")
	}
	outsider := newSessionClient(t, d.webURL)
	outsider.register(t, "pooloutsider", "pooloutsider@example.test", "disposable-strong-password")
	credentials := map[string]any{"name": "Worker", "expires_in_days": 30}
	if code, _ := outsider.request(t, http.MethodPost, path+"/ci-pool-runners", credentials); code != 403 && code != 404 {
		t.Fatalf("outsider can register worker: HTTP %d", code)
	}
	if code, _ := outsider.request(t, http.MethodPost, path+"/ci-pipelines", input(second)); code != 403 && code != 404 {
		t.Fatalf("outsider can queue pipeline: HTTP %d", code)
	}
	if code, _ := outsider.request(t, http.MethodGet, path+"/ci-pipelines", nil); code != 403 && code != 404 {
		t.Fatalf("outsider can view pipeline: HTTP %d", code)
	}
	type worker struct{ ID, Token string }
	register := func(repoID, name string) worker {
		t.Helper()
		c, b := d.owner.request(t, http.MethodPost, "/api/v1/repos/"+repoID+"/ci-pool-runners", map[string]any{"name": name, "expires_in_days": 30})
		var x worker
		if c != 201 || json.Unmarshal(b, &x) != nil || x.ID == "" || !strings.HasPrefix(x.Token, "sl_pool_runner_") ||
			strings.Contains(string(b), "branch_id") || strings.Contains(string(b), "context") {
			t.Fatalf("project worker registration failed: HTTP %d", c)
		}
		return x
	}
	workers := []worker{register(repo.ID, "Worker A"), register(repo.ID, "Worker B")}
	other := register(foreign.ID, "Different repository")
	for _, runner := range workers {
		if b := admin(http.MethodGet, "/ci-pool-runners", nil, 200); strings.Contains(string(b), runner.Token) || !strings.Contains(string(b), runner.ID) {
			t.Fatal("runner list drops worker or leaks one-time credential")
		}
	}
	type machineResult struct {
		status int
		body   []byte
		err    error
	}
	machine := func(w worker, path string, fields map[string]string) machineResult {
		req, err := machineRequest(d.webURL+path, w.Token, fields)
		if err != nil {
			return machineResult{err: err}
		}
		return machineResult{req.status, req.body, nil}
	}
	expect := func(w worker, path string, fields map[string]string, status int) []byte {
		t.Helper()
		m := machine(w, path, fields)
		if m.status != status || m.err != nil {
			t.Fatalf("machine %s status=%d want=%d err=%v", fields["action"], m.status, status, m.err)
		}
		return m.body
	}
	claim := map[string]string{"action": "claim"}
	expect(other, repoapi.CIPoolWorkerPath, claim, 204)
	expect(workers[0], repoapi.CIWorkerPath, claim, 401)
	var legacy worker
	b := admin(http.MethodPost, "/ci-runners", map[string]any{"branch_id": branch, "context": "ci/legacy-pool-test", "expires_in_days": 5}, 201)
	if json.Unmarshal(b, &legacy) != nil || !strings.HasPrefix(legacy.Token, "sl_runner_") {
		t.Fatal("legacy registration no longer works")
	}
	expect(legacy, repoapi.CIPoolWorkerPath, claim, 401)
	admin(http.MethodPut, "/ci-concurrency", map[string]int{"max_active": 1}, 200)
	if code, _ := outsider.request(t, http.MethodPut, path+"/ci-concurrency", map[string]int{"max_active": 0}); code != 403 && code != 404 {
		t.Fatalf("outsider can remove repository cap: HTTP %d", code)
	}

	results := make([]machineResult, len(workers))
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i, w := range workers {
		wg.Go(func() {
			<-start
			results[i] = machine(w, repoapi.CIPoolWorkerPath, claim)
		})
	}
	close(start)
	wg.Wait()
	var winner, next worker
	var a, replacement, final map[string]string
	for i, result := range results {
		if result.err != nil {
			t.Fatal(result.err)
		}
		switch result.status {
		case 200:
			if winner.ID != "" || json.Unmarshal(result.body, &a) != nil {
				t.Fatal("more than one worker was granted the same run")
			}
			winner = workers[i]
		case 204:
			next = workers[i]
		default:
			t.Fatalf("claim race unexpected HTTP %d", result.status)
		}
	}
	if winner.ID == "" || next.ID == "" || a["id"] != run.ID || a["branch_id"] != branch || a["revision"] != pin || a["repository_id"] != repo.ID ||
		a["native_repository_id"] == "" || a["lease"] == "" || a["output_capability"] != "" {
		t.Fatal("one worker must get the original exact assignment, another no work")
	}
	update := func(action string, assignment map[string]string, result string) map[string]string {
		return map[string]string{"action": action, "id": assignment["id"], "lease": assignment["lease"], "result": result}
	}
	expect(next, repoapi.CIPoolWorkerPath, update("heartbeat", a, ""), 409)
	expect(other, repoapi.CIPoolWorkerPath, update("finish", a, "success"), 409)
	expect(winner, repoapi.CIPoolWorkerPath, update("heartbeat", a, ""), 204)
	expect(legacy, repoapi.CIWorkerPath, claim, 204) // legacy branch jobs cannot bypass the live pool lease
	db, err := store.Open(t.Context(), "sqlite:"+d.dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	expire := func(id string) {
		t.Helper()
		if _, err := db.Exec("UPDATE ci_pool_runs SET lease_until=1 WHERE id=?", id); err != nil {
			t.Fatal(err)
		}
	}
	expire(run.ID)
	// Both web lists must expose the same state before a worker reclaims it,
	// including when Administration filters for queued jobs.
	var listed []cijob.PoolRun
	reply := admin(http.MethodGet, "/ci-pipelines", nil, 200)
	if json.Unmarshal(reply, &listed) != nil || len(listed) != 1 || listed[0].ID != run.ID ||
		listed[0].State != "queued" || listed[0].RunnerID != "" || listed[0].Revision != pin ||
		listed[0].Branch != branch || listed[0].RepositoryID != repo.ID {
		t.Fatal("repository pipeline list lost the queued state or pinned run details")
	}
	var queue struct{ Jobs []cijob.PoolRun }
	code, reply := d.owner.request(t, http.MethodGet, "/api/v1/admin/background-jobs?queue=ci&state=queued", nil)
	if code != 200 || json.Unmarshal(reply, &queue) != nil || len(queue.Jobs) != 1 ||
		queue.Jobs[0].ID != run.ID || queue.Jobs[0].State != listed[0].State || queue.Jobs[0].RunnerID != listed[0].RunnerID {
		t.Fatalf("instance and repository queues disagree (HTTP %d)", code)
	}
	expect(winner, repoapi.CIPoolWorkerPath, update("finish", a, "success"), 409)
	b = expect(next, repoapi.CIPoolWorkerPath, claim, 200)
	if json.Unmarshal(b, &replacement) != nil || replacement["id"] != run.ID || replacement["lease"] == a["lease"] || replacement["revision"] != pin {
		t.Fatal("expired lease was not reassignable with same original source")
	}
	expect(winner, repoapi.CIPoolWorkerPath, update("heartbeat", a, ""), 409)
	admin(http.MethodDelete, "/ci-pool-runners/"+next.ID, nil, 204)
	expect(next, repoapi.CIPoolWorkerPath, update("finish", replacement, "success"), 401)
	b = expect(winner, repoapi.CIPoolWorkerPath, claim, 200)
	if json.Unmarshal(b, &final) != nil || final["id"] != run.ID || final["lease"] == replacement["lease"] || final["lease"] == a["lease"] || final["revision"] != pin {
		t.Fatal("revocation lost run or allowed lease reuse")
	}
	expect(winner, repoapi.CIPoolWorkerPath, update("heartbeat", a, ""), 409)
	expect(winner, repoapi.CIPoolWorkerPath, update("finish", final, "success"), 204)
	expect(winner, repoapi.CIPoolWorkerPath, update("finish", final, "success"), 204)
	expect(winner, repoapi.CIPoolWorkerPath, update("finish", final, "failure"), 409)
	expect(winner, repoapi.CIPoolWorkerPath, claim, 204)
	b = admin(http.MethodGet, "/ci-pipelines", nil, 200)
	var rows []cijob.PoolRun
	if json.Unmarshal(b, &rows) != nil || len(rows) != 1 || rows[0].State != "success" || rows[0].Revision != pin || rows[0].Attempts != 3 || rows[0].RunnerID != winner.ID {
		t.Fatal("visible run history changed across attempts")
	}
	if strings.Contains(string(b), final["lease"]) {
		t.Fatal("pipeline history leaked lease")
	}
	// Manual pool runs are not revision status reports. The separate legacy
	// registration above created its pending check only on the newer pin.
	if b := admin(http.MethodGet, "/revision-statuses?revision="+pin, nil, 200); strings.Contains(string(b), "success") {
		t.Fatal("manual pipeline wrote an unintended revision status")
	}
	t.Run("retry-finished-run", func(t *testing.T) {
		var failed, retried, duplicate cijob.PoolRun
		if err := json.Unmarshal(admin(http.MethodPost, "/ci-pipelines", input(pin), 201), &failed); err != nil {
			t.Fatal(err)
		}
		retryPath := "/ci-pipelines/" + failed.ID + "/retry"
		admin(http.MethodPost, retryPath, nil, 409)                        // work still queued
		admin(http.MethodPost, "/ci-pipelines/"+run.ID+"/retry", nil, 409) // successful run
		var attempt map[string]string
		if err := json.Unmarshal(expect(winner, repoapi.CIPoolWorkerPath, claim, 200), &attempt); err != nil || attempt["id"] != failed.ID {
			t.Fatalf("failed run assignment: %v", err)
		}
		expect(winner, repoapi.CIPoolWorkerPath, update("finish", attempt, "failure"), 204)
		if code, _ := outsider.request(t, http.MethodPost, path+retryPath, nil); code != 403 && code != 404 {
			t.Fatalf("outsider can retry pipeline: HTTP %d", code)
		}
		if code, _ := d.owner.request(t, http.MethodPost, "/api/v1/repos/"+foreign.ID+retryPath, nil); code != 404 {
			t.Fatalf("another repository can retry pipeline: HTTP %d", code)
		}
		if b := admin(http.MethodPost, retryPath, nil, 201); json.Unmarshal(b, &retried) != nil ||
			retried.ID == "" || retried.ID == failed.ID || retried.RetryOf != failed.ID ||
			retried.State != "queued" || retried.Revision != pin || retried.Branch != branch ||
			retried.Attempts != 0 || retried.RunnerID != "" || retried.Finished != 0 {
			t.Fatalf("retry did not create a fresh exact pipeline: %s", b)
		}
		if b := admin(http.MethodPost, retryPath, nil, 200); json.Unmarshal(b, &duplicate) != nil || duplicate.ID != retried.ID {
			t.Fatalf("duplicate retry created a second active pipeline: %s", b)
		}
		if binary := os.Getenv("SOURCELAB_TEST_POOL_RUNNER"); binary != "" {
			runCIPoolBinary(t, d, repo, bin, binary, winner.Token, final["native_repository_id"], retried.ID, pin)
		} else {
			var latestAttempt map[string]string
			if err := json.Unmarshal(expect(winner, repoapi.CIPoolWorkerPath, claim, 200), &latestAttempt); err != nil ||
				latestAttempt["id"] != retried.ID || latestAttempt["revision"] != pin || latestAttempt["lease"] == attempt["lease"] {
				t.Fatalf("worker received wrong retry pin or lease: %v", err)
			}
			expect(winner, repoapi.CIPoolWorkerPath, update("finish", latestAttempt, "success"), 204)
		}
		listed := map[string]cijob.PoolRun{}
		var history struct{ Items []cijob.PoolRun }
		if b := admin(http.MethodGet, "/ci-pipeline-history", nil, 200); json.Unmarshal(b, &history) != nil {
			t.Fatalf("could not read pipeline history: %s", b)
		}
		for _, row := range history.Items {
			listed[row.ID] = row
		}
		if listed[failed.ID].State != "failure" || listed[retried.ID].State != "success" || listed[retried.ID].RetryOf != failed.ID {
			t.Fatal("retry did not preserve and link the original result")
		}
		var audits int
		if err := db.QueryRow("SELECT COUNT(*) FROM repository_audit_events WHERE repository_id=? AND action='retry_ci_pool_run'", repo.ID).Scan(&audits); err != nil || audits != 1 {
			t.Fatalf("retry audit count: %d (%v)", audits, err)
		}
	})
	t.Run("retry-retains-runner-selection", func(t *testing.T) {
		var original, retried cijob.PoolRun
		if b := admin(http.MethodPost, "/ci-pipelines", map[string]any{
			"branch_id": branch, "revision": second, "executor": "docker", "tags": []string{"linux", "render"},
		}, 201); json.Unmarshal(b, &original) != nil || original.Executor != "docker" {
			t.Fatalf("could not queue a targeted pipeline: %s", b)
		}
		admin(http.MethodPost, "/ci-pipelines/"+original.ID+"/cancel", nil, 200)
		if b := admin(http.MethodPost, "/ci-pipelines/"+original.ID+"/retry", nil, 201); json.Unmarshal(b, &retried) != nil ||
			retried.Executor != original.Executor || retried.Revision != second {
			t.Fatalf("retry changed the selected executor or pin: %s", b)
		}
		var tags string
		if err := db.QueryRow("SELECT required_tags FROM ci_pool_runs WHERE id=?", retried.ID).Scan(&tags); err != nil || tags != `["linux","render"]` {
			t.Fatalf("retry changed runner tags: %q (%v)", tags, err)
		}
		admin(http.MethodPost, "/ci-pipelines/"+retried.ID+"/cancel", nil, 200)
	})
	if os.Getenv("SOURCELAB_TEST_POOL_RUNNER") != "" {
		t.Run("standalone-runner", func(t *testing.T) {
			b := admin(http.MethodPost, "/ci-pipelines", input(pin), 201)
			var real cijob.PoolRun
			if json.Unmarshal(b, &real) != nil || real.ID == "" {
				t.Fatal("invalid separate run for standalone runner test")
			}
			runCIPoolBinary(t, d, repo, bin, os.Getenv("SOURCELAB_TEST_POOL_RUNNER"), winner.Token, final["native_repository_id"], real.ID, pin)
		})
	}
}

type machineHTTPResponse struct {
	status int
	body   []byte
}

func machineRequest(url, token string, fields map[string]string) (machineHTTPResponse, error) {
	return machineRequestWithHeaders(url, token, fields, nil)
}
func machineRequestWithHeaders(url, token string, fields map[string]string, headers http.Header) (machineHTTPResponse, error) {
	raw, err := json.Marshal(fields)
	if err != nil {
		return machineHTTPResponse{}, err
	}
	req, err := http.NewRequest(http.MethodPost, url, strings.NewReader(string(raw)))
	if err != nil {
		return machineHTTPResponse{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	for name, values := range headers {
		for _, value := range values {
			req.Header.Add(name, value)
		}
	}
	res, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		return machineHTTPResponse{}, err
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, 32<<10))
	if err != nil {
		return machineHTTPResponse{}, fmt.Errorf("read machine response: %w", err)
	}
	return machineHTTPResponse{res.StatusCode, body}, nil
}

func runCIPoolBinary(t *testing.T, d mirrorInstance, repo mirrorRepo, lore, binary, token, native, runID, pin string) {
	t.Helper()
	target, err := url.Parse(d.webURL)
	if err != nil {
		t.Fatal(err)
	}
	proxy := httptest.NewTLSServer(httputil.NewSingleHostReverseProxy(target))
	defer proxy.Close()
	dir := t.TempDir()
	roots, err := os.ReadFile(d.ca)
	if err != nil {
		t.Fatal(err)
	}
	roots = append(roots, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: proxy.Certificate().Raw})...)
	ca, runnerSecret, loreSecret, docker := filepath.Join(dir, "ca.pem"), filepath.Join(dir, "runner"), filepath.Join(dir, "lore"), filepath.Join(dir, "docker")
	mirrorWrite(t, ca, roots)
	mirrorWrite(t, runnerSecret, []byte(token))
	mirrorWrite(t, loreSecret, []byte(d.scoped(t, repo, "")))
	// Real Runner, forge, TLS lease exchange and stock native checkout.
	// Only invocation of a local Docker engine is substituted in this test;
	// Runner's separate real-engine CI exercises its unchanged Docker path.
	if err := os.WriteFile(docker, []byte(`#!/bin/sh
shift 4
case "$1" in
  info) echo "linux 2 true true true true";;
  image) echo 'sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa';;
  run)
    plan=0
    pinned=0
    for a do case "$a" in
      --mount=type=bind,src=*,dst=/source,*) p=${a#--mount=type=bind,src=}; p=${p%%,dst=/source,*};;
      sourcelab-pipeline) plan=1;;
      source-pinned-message) pinned=1;;
      advanced-unexpected-message) exit 1;;
    esac; done
    test "$plan" = 1 && test "$pinned" = 1 && test -n "$p" &&
      test "$(cat "$p/input.txt")" = 'original pin' &&
      grep -Fq 'source-pinned-message' "$p/.sourcelab-ci.yml" &&
      test ! -e "$p/.lore";;
  rm) ;;
  *) exit 1;;
esac
`), 0700); err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(dir, "runner.toml")
	mirrorWrite(t, cfg, []byte(fmt.Sprintf(`
trigger="server_pool_jobs"
repository_pipeline=true
state_directory=%q
sourcelab_url=%q
lore_url=%q
lore_auth_url=%q
lore_binary=%q
docker_binary=%q
ca_file=%q
repository_id=%q
lore_repository_id=%q
runner_token_file=%q
lore_token_file=%q
image=%q
`, filepath.Join(dir, "state"), proxy.URL, d.loreURL+"/"+repo.Native, d.webURL, runnerLoreFixture(t, lore), docker, ca, repo.ID, native, runnerSecret, loreSecret, "sha256:"+strings.Repeat("a", 64))))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, "-config", cfg)
	cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = 15 * time.Second
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	defer func() { cancel(); <-done }()
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		code, body := d.owner.request(t, http.MethodGet, "/api/v1/repos/"+repo.ID+"/ci-pipelines", nil)
		var rows []cijob.PoolRun
		if code != 200 || json.Unmarshal(body, &rows) != nil {
			t.Fatalf("cannot read Runner pipeline status HTTP %d", code)
		}
		for _, row := range rows {
			if row.ID != runID {
				continue
			}
			if row.Revision != pin {
				t.Fatal("standalone runner changed pinned source")
			}
			switch row.State {
			case "success":
				return
			case "failure", "cancelled":
				t.Fatalf("standalone runner reported %s", row.State)
			}
		}
		time.Sleep(150 * time.Millisecond)
	}
	t.Fatal("standalone runner never completed pinned pipeline")
}
