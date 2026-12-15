package main

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/repoapi"
	"github.com/Open-VCS/sourcelab-runner/pipeline"
)

func TestOfficialLoreSharedPipelineCacheTransfer(t *testing.T) {
	lore, daemon := os.Getenv("SOURCELAB_TEST_LORE"), os.Getenv("SOURCELAB_TEST_LORESERVER")
	if lore == "" || daemon == "" {
		t.Skip("official Lore binaries required")
	}
	d := startMirrorInstanceWithAuth(t, lore, daemon, true)
	repo := d.create(t, "job-cache")
	pin := d.seed(t, repo, ".sourcelab-ci.yml", []byte("version: 3\nstages: [build]\njobs: [{ name: Build, stage: build, cache_key: build-v1, steps: [[echo, cached]] }]\n"))
	remote := d.loreURL + "/" + repo.Native
	roots, err := os.ReadFile(d.ca)
	if err != nil {
		t.Fatal(err)
	}
	auth, err := os.ReadFile(d.authCA)
	if err != nil {
		t.Fatal(err)
	}
	certs := filepath.Join(t.TempDir(), "certs.pem")
	mirrorWrite(t, certs, append(roots, auth...))
	owner := filepath.Join(t.TempDir(), "owner")
	mirrorLogin(t, lore, t.TempDir(), owner, certs, d.authURL, remote, d.owner.createManagedToken(t, "cache-owner"))
	branch := mirrorField(t, mirrorCLI(t, lore, t.TempDir(), owner, certs, "repository", "info", remote), "repositoryData", "defaultBranch")
	base := "/api/v1/repos/" + repo.ID
	var worker struct{ Token string }
	drillJSON(t, d.owner, http.MethodPost, base+"/ci-shared-runners", map[string]any{
		"name": "Cache runner", "expires_in_days": 1, "executor": "docker", "os": "linux", "arch": "amd64", "run_untagged": true,
	}, &worker, 201)
	httpClient := &http.Client{Timeout: 12 * time.Second}
	workerURL := d.webURL + repoapi.CIPoolWorkerPath
	request := func(method, path, lease string, payload []byte, cache, wantDigest bool, want int) ([]byte, string) {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), method, workerURL+path, bytes.NewReader(payload))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+worker.Token)
		req.Header.Set("Content-Type", "application/json")
		if cache {
			// A combined worker advertises both independent capabilities.
			req.Header.Set(pipeline.DAGApprovalHeader, pipeline.DAGApprovalHeaderValue)
			req.Header.Set(pipeline.CacheClaimHeader, "1")
			req.Header.Set(pipeline.CacheImageHeader, pipeline.CacheKeyDigest("test-image"))
		}
		if lease != "" {
			req.Header.Set("X-SourceLab-CI-Lease", lease)
			req.Header.Set("Content-Type", "application/octet-stream")
		}
		if wantDigest {
			sum := sha256.Sum256(payload)
			req.Header.Set("X-SourceLab-Cache-SHA256", hex.EncodeToString(sum[:]))
		}
		res, err := httpClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		body, err := io.ReadAll(io.LimitReader(res.Body, 65536))
		if err != nil || res.StatusCode != want {
			t.Fatalf("%s %s = %d wanted %d: %s (%v)", method, path, res.StatusCode, want, body, err)
		}
		return body, res.Header.Get("X-SourceLab-Cache-SHA256")
	}
	enqueue := func() {
		t.Helper()
		drillJSON(t, d.owner, http.MethodPost, base+"/ci-pipelines", map[string]any{
			"branch_id": branch, "revision": pin, "parallel": true, "cache": true,
		}, nil, 201)
	}
	claim := []byte(`{"action":"claim","executor":"docker","os":"linux","arch":"amd64","pipeline_protocol":"dag-v1"}`)
	assigned := func() (string, string) {
		t.Helper()
		request(http.MethodPost, "", "", claim, false, false, 204)
		bytes, _ := request(http.MethodPost, "", "", claim, true, false, 200)
		var job map[string]string
		if err := json.Unmarshal(bytes, &job); err != nil || job["pipeline_protocol"] != pipeline.CacheProtocol ||
			job["cache_key_digest"] != pipeline.CacheKeyDigest("build-v1") || job["revision"] != pin || job["pipeline_approval"] != "" {
			t.Fatalf("assignment did not bind the cache-enabled job: %v", err)
		}
		return job["id"], job["lease"]
	}
	finish := func(id, lease string) {
		t.Helper()
		body, _ := json.Marshal(map[string]string{"action": "finish", "id": id, "lease": lease, "result": "success"})
		request(http.MethodPost, "", "", body, false, false, 204)
	}
	// Asking for two incompatible modes must not silently select either.
	drillJSON(t, d.owner, http.MethodPost, base+"/ci-pipelines", map[string]any{
		"branch_id": branch, "revision": pin, "parallel": true, "cache": true, "approval_plan_sha256": pipeline.CacheKeyDigest("different-plan"),
	}, nil, 422)
	enqueue()
	id, lease := assigned()
	checkout, _ := json.Marshal(map[string]string{"action": "checkout", "id": id, "lease": lease})
	response, _ := request(http.MethodPost, "", "", checkout, false, false, 200)
	var grant map[string]string
	if err := json.Unmarshal(response, &grant); err != nil || grant["lore_token"] == "" {
		t.Fatal("active job has no stock Lore checkout credential")
	}
	request(http.MethodGet, "/"+id+"/cache", lease, nil, false, false, 204)
	var payload bytes.Buffer
	writer := tar.NewWriter(&payload)
	if err := writer.WriteHeader(&tar.Header{Name: "object-cache", Mode: 0o644, Size: 4, Typeflag: tar.TypeReg, Format: tar.FormatUSTAR}); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Write([]byte("cold")); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	request(http.MethodPut, "/"+id+"/cache", lease, payload.Bytes(), false, true, 204)
	finish(id, lease)
	request(http.MethodGet, "/"+id+"/cache", lease, nil, false, false, 403)
	enqueue()
	id, lease = assigned()
	got, sha := request(http.MethodGet, "/"+id+"/cache", lease, nil, false, false, 200)
	sum := sha256.Sum256(payload.Bytes())
	if !bytes.Equal(got, payload.Bytes()) || sha != hex.EncodeToString(sum[:]) {
		t.Fatal("new job did not receive the first cache entry intact")
	}
	finish(id, lease)
	drillJSON(t, d.owner, http.MethodPut, base+"/branches/"+branch+"/protection",
		map[string]any{"expected_protected": false, "protected": true, "revision": pin}, nil, 200)
	enqueue()
	id, lease = assigned()
	// Same repository, branch, image and requested key: a different
	// protection state must never inherit the old cache.
	request(http.MethodGet, "/"+id+"/cache", lease, nil, false, false, 204)
	drillJSON(t, d.owner, http.MethodPut, base+"/branches/"+branch+"/protection",
		map[string]any{"expected_protected": true, "protected": false, "confirm_unprotect": true, "revision": pin}, nil, 200)
	request(http.MethodPut, "/"+id+"/cache", lease, payload.Bytes(), false, true, 403)
	finish(id, lease)

}

// Success requires two independent real Docker workloads. The second runner
// starts with fresh local state and its pinned command cannot seed the cache.
func TestOfficialLoreSharedPipelineCacheDocker(t *testing.T) {
	runner := os.Getenv("SOURCELAB_TEST_CACHE_DOCKER_RUNNER")
	if runner == "" {
		t.Skip("set SOURCELAB_TEST_CACHE_DOCKER_RUNNER for the hosted real Docker proof")
	}
	docker, err := exec.LookPath("docker")
	image := os.Getenv("SOURCELAB_TEST_SHARED_DOCKER_IMAGE")
	root := os.Getenv("SOURCELAB_TEST_SHARED_CREDENTIAL_ROOT")
	lore, daemon := os.Getenv("SOURCELAB_TEST_LORE"), os.Getenv("SOURCELAB_TEST_LORESERVER")
	if err != nil || image == "" || root == "" || lore == "" || daemon == "" {
		t.Fatal("cache proof requires actual Docker, a pinned image, official Lore and a no-swap credential mount")
	}
	d := startMirrorInstanceWithAuth(t, lore, daemon, true)
	machineURL, proxyCA := sharedRunnerHTTPSFixture(t, d)
	dir := t.TempDir()
	ca := filepath.Join(dir, "ca.pem")
	nativeRoot, err := os.ReadFile(d.ca)
	if err != nil {
		t.Fatal(err)
	}
	authRoot, err := os.ReadFile(d.authCA)
	if err != nil {
		t.Fatal(err)
	}
	mirrorWrite(t, ca, append(append(nativeRoot, authRoot...), proxyCA...))
	repo := d.create(t, "docker-cache")
	base := "/api/v1/repos/" + repo.ID
	d.seed(t, repo, ".sourcelab-ci.yml", []byte(`version: 3
stages: [build]
jobs:
  - name: Build
    stage: build
    cache_key: bound-test-v1
    steps: [[/bin/sh, -ec, 'test ! -e .lore; test -z "${LORE_TOKEN:-}"; file="$SOURCELAB_CACHE_DIR/result"; case "$(cat phase.txt)" in cold) test ! -e "$file"; printf cache-fixture > "$file"; echo real-cache-seeded;; warm) test "$(cat "$file")" = cache-fixture; echo real-cache-restored;; *) exit 2;; esac']]
`))
	remote := d.loreURL + "/" + repo.Native
	owner := filepath.Join(dir, "native-owner")
	mirrorLogin(t, lore, dir, owner, ca, d.authURL, remote, d.owner.createManagedToken(t, "docker-cache-owner"))
	branch := mirrorField(t, mirrorCLI(t, lore, dir, owner, ca, "repository", "info", remote), "repositoryData", "defaultBranch")
	var registration struct{ Token string }
	drillJSON(t, d.owner, http.MethodPost, base+"/ci-shared-runners", map[string]any{
		"name": "Docker cache fixture", "executor": "docker", "os": "linux", "arch": runtime.GOARCH, "run_untagged": true, "expires_in_days": 1,
	}, &registration, 201)
	secret := filepath.Join(dir, "worker-token")
	mirrorWrite(t, secret, []byte(registration.Token))

	for _, stage := range []struct{ phase, message string }{{"cold", "real-cache-seeded"}, {"warm", "real-cache-restored"}} {
		t.Run(stage.phase, func(t *testing.T) {
			pin := d.seed(t, repo, "phase.txt", []byte(stage.phase))
			state := filepath.Join(t.TempDir(), "state")
			conf := filepath.Join(t.TempDir(), "runner.toml")
			mirrorWrite(t, conf, []byte(fmt.Sprintf(`
trigger = "server_shared_jobs"
repository_pipeline = true
pipeline_cache = true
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
cpus = 1
memory_mib = 512
work_mib = 128
timeout_seconds = 75
`, state, root, machineURL, d.authURL, d.loreURL, lore, ca, secret, docker, image)))
			var queued struct {
				ID    string
				Cache bool
			}
			drillJSON(t, d.owner, http.MethodPost, base+"/ci-pipelines", map[string]any{
				"branch_id": branch, "revision": pin, "parallel": true, "cache": true,
			}, &queued, 201)
			if queued.ID == "" || !queued.Cache {
				t.Fatal("expected independently queued cached pipeline")
			}
			ctx, cancel := context.WithTimeout(t.Context(), 100*time.Second)
			cmd := exec.CommandContext(ctx, runner, "-config", conf)
			cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
			cmd.WaitDelay = 10 * time.Second
			output := &lockedBuffer{}
			cmd.Stdout, cmd.Stderr = output, output
			if err := cmd.Start(); err != nil {
				cancel()
				t.Fatal(err)
			}
			done := make(chan struct{})
			go func() { _ = cmd.Wait(); close(done) }()
			t.Cleanup(func() { cancel(); <-done })
			for ctx.Err() == nil {
				var latest []struct{ ID, Revision, State string }
				drillJSON(t, d.owner, http.MethodGet, base+"/ci-pipelines", nil, &latest, 200)
				for _, run := range latest {
					if run.ID != queued.ID {
						continue
					}
					if run.Revision != pin {
						t.Fatal("real Docker executed against the wrong revision")
					}
					if run.State == "failure" || run.State == "cancelled" {
						t.Fatalf("Docker cache workload %s: %s", run.State, strings.ReplaceAll(output.String(), registration.Token, "[redacted]"))
					}
					if run.State == "success" {
						files, _ := filepath.Glob(filepath.Join(state, "*.log"))
						for _, file := range files {
							log, err := os.ReadFile(file)
							if err == nil && bytes.Contains(log, []byte(stage.message)) {
								t.Log(stage.message)
								return
							}
						}
						t.Fatal("success did not record the actual isolated workload marker")
					}
				}
				select {
				case <-done:
					t.Fatalf("cache worker exited: %s", strings.ReplaceAll(output.String(), registration.Token, "[redacted]"))
				case <-time.After(200 * time.Millisecond):
				}
			}
			t.Fatal("timed out waiting for isolated cache workload")
		})
	}
}
