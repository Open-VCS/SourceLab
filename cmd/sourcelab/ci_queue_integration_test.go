package main

import (
	"bytes"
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
	"syscall"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/repoapi"
	"github.com/Open-VCS/SourceLab/internal/store"
)

func TestOfficialLoreForgeOwnedRunnerQueue(t *testing.T) {
	bin, daemon := os.Getenv("SOURCELAB_TEST_LORE"), os.Getenv("SOURCELAB_TEST_LORESERVER")
	if bin == "" || daemon == "" {
		t.Skip("stock Lore binaries not supplied")
	}
	t.Setenv("NO_PROXY", "localhost,127.0.0.1,::1")
	t.Setenv("no_proxy", "localhost,127.0.0.1,::1")
	d := startMirrorInstance(t, bin, daemon)
	repo := d.create(t, "ci-queue")
	first := d.seed(t, repo, "input.txt", []byte("first"))
	remote := d.loreURL + "/" + repo.Native
	home, dir := filepath.Join(t.TempDir(), "home"), filepath.Join(t.TempDir(), "native")
	mirrorLogin(t, bin, t.TempDir(), home, d.ca, d.webURL, remote, d.owner.createManagedToken(t, "queue-native-writer"))
	mirrorCLI(t, bin, t.TempDir(), home, d.ca, "clone", remote, dir)
	branch := mirrorField(t, mirrorCLI(t, bin, dir, home, d.ca, "repository", "info", remote), "repositoryData", "defaultBranch")
	path := "/api/v1/repos/" + repo.ID

	outsider := newSessionClient(t, d.webURL)
	outsider.register(t, "runneroutsider", "runneroutsider@example.test", "disposable-strong-password")
	if denied, _ := outsider.request(t, http.MethodPost, path+"/ci-runners", map[string]any{"context": "ci/other", "branch_id": branch, "expires_in_days": 30}); denied != 403 && denied != 404 {
		t.Fatalf("non-admin runner registration: %d", denied)
	}
	code, body := d.owner.request(t, http.MethodPost, path+"/ci-runners", map[string]any{"context": "ci/linux", "branch_id": branch, "expires_in_days": 30})
	var runner struct {
		ID, Token string
		Native    string `json:"native_repository_id"`
	}
	if code != 201 || json.Unmarshal(body, &runner) != nil || !strings.HasPrefix(runner.Token, "sl_runner_") {
		t.Fatalf("registration failed: status %d", code)
	}
	code, body = d.owner.request(t, http.MethodGet, path+"/ci-runners", nil)
	if code != 200 || strings.Contains(string(body), runner.Token) || !strings.Contains(string(body), runner.ID) {
		t.Fatalf("invalid runner list: status %d", code)
	}
	code, _ = d.owner.request(t, http.MethodPost, path+"/ci-runners", map[string]any{"context": "ci/linux", "branch_id": branch, "expires_in_days": 30})
	if code != 409 {
		t.Fatalf("duplicate registration: %d", code)
	}
	machine := func(secret string, fields map[string]string) (int, []byte) {
		t.Helper()
		raw, _ := json.Marshal(fields)
		req, err := http.NewRequest(http.MethodPost, d.webURL+repoapi.CIWorkerPath, bytes.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+secret)
		res, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, err := io.ReadAll(res.Body)
		if err != nil {
			t.Fatal(err)
		}
		return res.StatusCode, b
	}
	claim := map[string]string{"action": "claim"}
	status := map[string]any{"context": "ci/third-party", "expires_in_days": 30}
	statusCode, statusBody := d.owner.request(t, http.MethodPost, path+"/revision-status-credentials", status)
	var external struct{ Token string }
	if statusCode != 201 || json.Unmarshal(statusBody, &external) != nil || external.Token == "" {
		t.Fatalf("could not issue external status credential: %d", statusCode)
	}
	if code, _ = machine(external.Token, claim); code != 401 {
		t.Fatalf("external status credential can claim jobs: %d", code)
	}
	req, err := http.NewRequest(http.MethodPost, d.webURL+repoapi.RevisionStatusIngestPath, strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+runner.Token)
	result, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	result.Body.Close()
	if result.StatusCode != 401 {
		t.Fatalf("runner credential can enter arbitrary status API: %d", result.StatusCode)
	}

	if code, _ = machine("", claim); code != 401 {
		t.Fatalf("anonymous claim: %d", code)
	}
	var a map[string]string
	code, body = machine(runner.Token, claim)
	if code != 200 || json.Unmarshal(body, &a) != nil || a["revision"] != first || a["branch_id"] != branch || a["repository_id"] != repo.ID {
		t.Fatalf("wrong first job: %d %s", code, body)
	}
	if code, _ = machine(runner.Token, claim); code != 204 {
		t.Fatalf("duplicate active lease: %d", code)
	}
	const wrongLease = "da52af55-cca8-4a67-b890-a8a6b7ce1fe0"
	if code, _ = machine(runner.Token, map[string]string{"action": "finish", "id": a["id"], "lease": wrongLease, "result": "success"}); code != 409 {
		t.Fatalf("accepted wrong lease: %d", code)
	}
	db, err := store.Open(t.Context(), "sqlite:"+d.dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec("UPDATE ci_runner_jobs SET lease_until=1 WHERE id=?", a["id"]); err != nil {
		t.Fatal(err)
	}
	oldLease := a["lease"]
	code, body = machine(runner.Token, claim)
	if code != 200 || json.Unmarshal(body, &a) != nil || a["revision"] != first || a["lease"] == oldLease {
		t.Fatalf("expiry did not reassign same pin: %d %s", code, body)
	}
	if code, _ = machine(runner.Token, map[string]string{"action": "heartbeat", "id": a["id"], "lease": a["lease"]}); code != 204 {
		t.Fatalf("heartbeat rejected: %d", code)
	}
	finish := map[string]string{"action": "finish", "id": a["id"], "lease": a["lease"], "result": "success"}
	for range 2 {
		if code, _ = machine(runner.Token, finish); code != 204 {
			t.Fatalf("finish not idempotent: %d", code)
		}
	}
	code, body = d.owner.request(t, http.MethodGet, path+"/revision-statuses?revision="+first, nil)
	if code != 200 || !strings.Contains(string(body), `"state":"success"`) {
		t.Fatalf("first status: %d %s", code, body)
	}

	mirrorWrite(t, filepath.Join(dir, "input.txt"), []byte("second"))
	mirrorCLI(t, bin, dir, home, d.ca, "stage", "input.txt")
	mirrorCLI(t, bin, dir, home, d.ca, "commit", "Native push without webhook")
	mirrorCLI(t, bin, dir, home, d.ca, "push")
	second := mirrorField(t, mirrorCLI(t, bin, dir, home, d.ca, "--remote", "branch", "info", branch), "branchInfo", "latestRemote")
	if _, err = db.Exec("UPDATE ci_runners SET next_scan=0 WHERE id=?", runner.ID); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(15 * time.Second)
	for {
		var count int
		if err := db.QueryRow("SELECT COUNT(*) FROM ci_runner_jobs WHERE runner_id=? AND revision=? AND state='queued'", runner.ID, second).Scan(&count); err == nil && count == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("forge did not enqueue new native pin without webhook")
		}
		time.Sleep(100 * time.Millisecond)
	}
	if worker := os.Getenv("SOURCELAB_TEST_QUEUE_RUNNER"); worker != "" {
		runCIQueueBinary(t, d, repo, bin, worker, runner.Token, runner.Native, second)
	} else {
		code, body = machine(runner.Token, claim)
		if code != 200 || json.Unmarshal(body, &a) != nil || a["revision"] != second {
			t.Fatalf("wrong second job: %d %s", code, body)
		}
	}
	code, _ = d.owner.request(t, http.MethodDelete, path+"/ci-runners/"+runner.ID, nil)
	if code != 204 {
		t.Fatalf("revoke: %d", code)
	}
	if code, _ = machine(runner.Token, claim); code != 401 {
		t.Fatalf("revoked runner can still claim: %d", code)
	}
}

func runCIQueueBinary(t *testing.T, d mirrorInstance, repo mirrorRepo, lore, binary, token, native, revision string) {
	t.Helper()
	reverseURL, err := url.Parse(d.webURL)
	if err != nil {
		t.Fatal(err)
	}
	proxy := httptest.NewTLSServer(httputil.NewSingleHostReverseProxy(reverseURL))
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
	// The stock checkout and HTTP lease exchange are real. For hosts
	// without Docker, stand in only for the local Docker executable.
	image := "sha256:" + strings.Repeat("a", 64)
	sh := `#!/bin/sh
shift 4
case "$1" in
  info) echo "linux 2 true true true true" ;;
  image) echo 'sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa' ;;
  run) for a do case "$a" in --mount=type=bind,src=*,dst=/source,*) p=${a#--mount=type=bind,src=}; p=${p%%,dst=/source,*}; test "$(cat "$p/input.txt")" = second || exit 1 ;; esac; done; echo 'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa' ;;
  rm) ;;
  *) exit 1 ;;
esac
`
	if err := os.WriteFile(docker, []byte(sh), 0700); err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(dir, "worker.toml")
	mirrorWrite(t, cfg, []byte(fmt.Sprintf(`
trigger = "server_jobs"
state_directory = %q
sourcelab_url = %q
lore_url = %q
lore_auth_url = %q
lore_binary = %q
docker_binary = %q
ca_file = %q
repository_id = %q
lore_repository_id = %q
runner_token_file = %q
lore_token_file = %q
image = %q
command = ["true"]
`, filepath.Join(dir, "jobs"), proxy.URL, d.loreURL+"/"+repo.Native, d.webURL, lore, docker, ca, repo.ID, native, runnerSecret, loreSecret, image)))
	ctx, cancel := context.WithCancel(t.Context())
	cmd := exec.CommandContext(ctx, binary, "-config", cfg)
	cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = 15 * time.Second
	if err := cmd.Start(); err != nil {
		cancel()
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	defer func() { cancel(); <-done }()
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		code, body := d.owner.request(t, http.MethodGet, "/api/v1/repos/"+repo.ID+"/revision-statuses?revision="+revision, nil)
		if code == 200 && strings.Contains(string(body), `"state":"success"`) {
			return
		}
		if strings.Contains(string(body), `"state":"failure"`) {
			t.Fatalf("standalone worker reported a failure: %s", body)
		}
		time.Sleep(150 * time.Millisecond)
	}
	t.Fatal("standalone worker never claimed and reported the exact native revision")
}
