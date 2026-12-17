package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/repoapi"
	"github.com/Open-VCS/sourcelab-runner/pipeline"
)

// Invoked from the real approval admission test in the hosted Docker job.
func runApprovedDockerWorkload(t *testing.T, d mirrorInstance, reviewer *sessionClient, repo mirrorRepo, workerToken, runner, cli, trust string, queue map[string]any, approve map[string]string) {
	t.Helper()
	docker, err := exec.LookPath("docker")
	image, root := os.Getenv("SOURCELAB_TEST_SHARED_DOCKER_IMAGE"), os.Getenv("SOURCELAB_TEST_SHARED_CREDENTIAL_ROOT")
	if err != nil || image == "" || root == "" {
		t.Fatal("Docker approval proof needs Docker, the pinned image and private no-swap tmpfs")
	}
	idle := make(chan struct{}, 1)
	machine, ca := sharedRunnerHTTPSFixture(t, d, func(res *http.Response) error {
		if res.StatusCode == 204 && res.Request.URL.Path == repoapi.CIPoolWorkerPath && res.Request.Header.Get(pipeline.DAGApprovalHeader) == pipeline.DAGApprovalHeaderValue {
			select {
			case idle <- struct{}{}:
			default:
			}
		}
		return nil
	})
	dir := t.TempDir()
	key, roots, conf, state := filepath.Join(dir, "worker"), filepath.Join(dir, "roots.pem"), filepath.Join(dir, "runner.toml"), filepath.Join(dir, "state")
	current, err := os.ReadFile(trust)
	if err != nil {
		t.Fatal(err)
	}
	mirrorWrite(t, key, []byte(workerToken))
	mirrorWrite(t, roots, append(current, ca...))
	mirrorWrite(t, conf, []byte(fmt.Sprintf(`
trigger = "server_shared_jobs"
repository_pipeline = true
state_directory = %q
checkout_credential_directory = %q
sourcelab_url = %q
lore_auth_url = %q
lore_url = %q
lore_binary = %q
ca_file = %q
runner_token_file = %q
docker_binary = %q
image = %q
poll_interval_seconds = 2
cpus = 1
memory_mib = 512
work_mib = 128
timeout_seconds = 45
`, state, root, machine, d.authURL, d.loreURL, runnerLoreFixture(t, cli), roots, key, docker, image)))
	base := "/api/v1/repos/" + repo.ID + "/ci-pipelines"
	var run struct{ ID string }
	drillJSON(t, d.owner, http.MethodPost, base, queue, &run, 201)
	jobsURL := base + "/" + run.ID + "/jobs"
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	cmd := exec.CommandContext(ctx, runner, "-config", conf)
	output := &lockedBuffer{}
	cmd.Stdout, cmd.Stderr = output, output
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = 15 * time.Second
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	defer func() { cancel(); <-done }()
	t.Cleanup(func() {
		if t.Failed() {
			jwt := regexp.MustCompile(`eyJ[A-Za-z0-9_-]+[.][A-Za-z0-9_-]+[.][A-Za-z0-9_-]+`)
			t.Log(jwt.ReplaceAllString(strings.ReplaceAll(output.String(), workerToken, "[redacted]"), "[redacted-jwt]"))
		}
	})
	select {
	case <-idle:
	case <-time.After(45 * time.Second):
		t.Fatal("approval-aware worker never negotiated a poll")
	}
	assertState := func(want string) bool {
		t.Helper()
		var view struct {
			Jobs []struct {
				State    string
				Attempts int
			}
		}
		drillJSON(t, d.owner, http.MethodGet, jobsURL, nil, &view, 200)
		if len(view.Jobs) != 1 {
			t.Fatal("not a single pinned deployment job")
		}
		if want == "awaiting_approval" && view.Jobs[0].Attempts != 0 {
			t.Fatal("unapproved plan acquired a lease")
		}
		return view.Jobs[0].State == want
	}
	if !assertState("awaiting_approval") {
		t.Fatal("unapproved workload started")
	}
	drillJSON(t, reviewer, http.MethodPut, jobsURL+"/Deploy/approval", approve, nil, 201)
	deadline := time.Now().Add(60 * time.Second)
	for !assertState("passed") {
		if time.Now().After(deadline) {
			t.Fatal("approved real Docker job never passed")
		}
		time.Sleep(200 * time.Millisecond)
	}
	files, err := filepath.Glob(filepath.Join(state, "*.log"))
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err == nil && strings.Contains(string(raw), "verified-approved-docker-job") {
			return
		}
	}
	t.Fatal("runner reported pass without the observed isolated Docker workload marker")
}
