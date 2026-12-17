package main

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/internaltls"
)

// This optional gate requires real preloaded Docker and an operator-provided
// no-swap tmpfs. It uses fresh local SourceLab and official Lore instances,
// not an existing forge, daemon storage, repository or credential.
func TestOfficialSharedRunnerRealDocker(t *testing.T) {
	runnerBin := os.Getenv("SOURCELAB_TEST_SHARED_RUNNER")
	if runnerBin == "" {
		t.Skip("set SOURCELAB_TEST_SHARED_RUNNER to run the real Docker test")
	}
	image := os.Getenv("SOURCELAB_TEST_SHARED_DOCKER_IMAGE")
	docker, err := exec.LookPath("docker")
	if image == "" || err != nil {
		t.Fatal("the opted-in Docker test requires Docker and a pinned image")
	}
	config := fmt.Sprintf(`
docker_binary = %q
image = %q
cpus = 1
memory_mib = 512
work_mib = 128
timeout_seconds = 75
`, docker, image)
	t.Run("pinned checkout", func(t *testing.T) {
		runOfficialSharedExecutor(t, runnerBin, "docker", runtime.GOARCH, config, false)
	})
	t.Run("cancel running workload", func(t *testing.T) {
		runOfficialSharedExecutor(t, runnerBin, "docker", runtime.GOARCH, config, true)
	})
}

func runOfficialSharedExecutor(t *testing.T, runnerBin, executor, arch, executorConfig string, cancelRunning bool) {
	t.Helper()
	lore, daemon := os.Getenv("SOURCELAB_TEST_LORE"), os.Getenv("SOURCELAB_TEST_LORESERVER")
	root := os.Getenv("SOURCELAB_TEST_SHARED_CREDENTIAL_ROOT")
	if lore == "" || daemon == "" || root == "" {
		t.Fatal("the opted-in test requires both official Lore binaries and a private no-swap tmpfs")
	}
	t.Setenv("NO_PROXY", "localhost,127.0.0.1,::1")
	t.Setenv("no_proxy", "localhost,127.0.0.1,::1")
	d := startMirrorInstanceWithAuth(t, lore, daemon, true)
	repo := d.create(t, "shared-real-"+executor)
	d.seed(t, repo, "proof-input.txt", []byte("pinned tracked bytes\n"))
	pipeline := `version: 1
steps:
  - [/bin/sh, -ec, 'test "$(cat proof-input.txt)" = "pinned tracked bytes"; test -s .sourcelab-ci.yml; test ! -e .lore; test ! -e /var/run/secrets/kubernetes.io/serviceaccount/token; test -z "${LORE_TOKEN:-}"; printf "verified shared job\n"']
`
	if cancelRunning {
		pipeline = strings.Replace(pipeline, `printf "verified shared job\n"`,
			`printf "cancellation smoke running\n"; sleep 60; printf "cancellation smoke finished\n"`, 1)
	}
	pin := d.seed(t, repo, ".sourcelab-ci.yml", []byte(pipeline))
	remote := d.loreURL + "/" + repo.Native
	nativeRoots, err := os.ReadFile(d.ca)
	if err != nil {
		t.Fatal(err)
	}
	authRoot, err := os.ReadFile(d.authCA)
	if err != nil {
		t.Fatal(err)
	}
	nativeRoots = append(nativeRoots, authRoot...)
	nativeCA := filepath.Join(t.TempDir(), "native-ca.pem")
	mirrorWrite(t, nativeCA, nativeRoots)
	ownerHome := filepath.Join(t.TempDir(), "native-owner")
	mirrorLogin(t, lore, t.TempDir(), ownerHome, nativeCA, d.authURL, remote, d.owner.createManagedToken(t, "real-shared-"+executor))
	branch := mirrorField(t, mirrorCLI(t, lore, t.TempDir(), ownerHome, nativeCA, "repository", "info", remote), "repositoryData", "defaultBranch")

	path := "/api/v1/repos/" + repo.ID
	post := func(endpoint string, input map[string]any, key string) string {
		t.Helper()
		status, body := d.owner.request(t, http.MethodPost, endpoint, input)
		var values map[string]json.RawMessage
		var value string
		if status != http.StatusCreated || json.Unmarshal(body, &values) != nil || json.Unmarshal(values[key], &value) != nil || value == "" {
			t.Fatalf("create %s failed (HTTP %d)", endpoint, status)
		}
		return value
	}
	token := post("/api/v1/admin/ci-shared-runners", map[string]any{
		"name": "disposable Linux " + executor, "executor": executor, "os": "linux", "arch": arch,
		"tags": []string{"test-" + executor}, "run_untagged": false, "expires_in_days": 1,
	}, "token")
	_ = post(path+"/ci-shared-runner-grants", map[string]any{"scope": "instance", "scope_id": ""}, "id")
	id := post(path+"/ci-pipelines", map[string]any{"branch_id": branch, "revision": pin, "tags": []string{"test-" + executor}, "executor": executor}, "id")
	if tip := d.seed(t, repo, "proof-input.txt", []byte("newer tracked bytes\n")); tip == pin {
		t.Fatal("fixture did not advance the native branch")
	}

	state, output := startSharedExecutorProofWorker(t, d, runnerBin, lore, root, token, nativeRoots, executorConfig)
	report := func() string {
		log := output.String()
		files, _ := filepath.Glob(filepath.Join(state, "*.log"))
		for _, file := range files {
			if bytes, err := os.ReadFile(file); err == nil && len(bytes) < 16384 {
				log += "\n" + string(bytes)
			}
		}
		log = strings.ReplaceAll(log, token, "[redacted]")
		return regexp.MustCompile(`eyJ[A-Za-z0-9_-]+[.][A-Za-z0-9_-]+[.][A-Za-z0-9_-]+`).ReplaceAllString(log, "[redacted-jwt]")
	}
	if cancelRunning {
		deadline := time.Now().Add(35 * time.Second)
		for !strings.Contains(report(), "cancellation smoke running") {
			if time.Now().After(deadline) {
				t.Fatalf("workload did not start: %s", report())
			}
			time.Sleep(100 * time.Millisecond)
		}
		endpoint := path + "/ci-pipelines/" + id + "/cancel"
		status, body := d.owner.request(t, http.MethodPost, endpoint, nil)
		var result struct{ ID, State string }
		if status != http.StatusOK || json.Unmarshal(body, &result) != nil || result.ID != id || result.State != "cancelled" {
			t.Fatalf("cancel endpoint did not close the running pipeline (HTTP %d)", status)
		}
		// Runner writes a finished receipt after cancelling execution and
		// cleaning up the container. The expired lease rejects the report.
		deadline = time.Now().Add(40 * time.Second)
		for time.Now().Before(deadline) {
			files, _ := filepath.Glob(filepath.Join(state, "*.json"))
			for _, file := range files {
				var receipt struct {
					ID            string `json:"delivery_id"`
					Result, State string
				}
				raw, err := os.ReadFile(file)
				if err == nil && json.Unmarshal(raw, &receipt) == nil && receipt.ID == id &&
					receipt.Result == "cancelled" && receipt.State == "report_failed" {
					if strings.Contains(report(), "cancellation smoke finished") {
						t.Fatal("runner allowed the cancelled workload to finish")
					}
					return
				}
			}
			time.Sleep(200 * time.Millisecond)
		}
		t.Fatalf("worker did not stop the running container after lease revocation: %s", report())
	}
	deadline := time.Now().Add(150 * time.Second)
	for time.Now().Before(deadline) {
		status, body := d.owner.request(t, http.MethodGet, path+"/ci-pipelines", nil)
		var runs []struct{ ID, State, Revision string }
		if status == http.StatusOK && json.Unmarshal(body, &runs) == nil {
			for _, run := range runs {
				if run.ID != id {
					continue
				}
				switch run.State {
				case "success":
					if run.Revision != pin {
						t.Fatal("reported completion against wrong Lore pin")
					}
					if !strings.Contains(report(), "verified shared job") {
						t.Fatal("runner reported success without the actual workload marker")
					}
					return
				case "failure", "cancelled":
					t.Fatalf("real shared runner %s: %s", run.State, report())
				}
			}
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Fatalf("real shared runner never finished: %s", report())
}

// startSharedExecutorProofWorker runs the actual pinned Runner worker against
// the disposable SourceLab and stock Lore fixtures, with no credential on
// the command line and the normal isolated checkout lifecycle.
func startSharedExecutorProofWorker(t *testing.T, d mirrorInstance, runnerBin, lore, root, token string, nativeRoots []byte, executorConfig string) (string, *lockedBuffer) {
	t.Helper()
	machineURL, proxyCA := sharedRunnerHTTPSFixture(t, d)
	dir := t.TempDir()
	state := filepath.Join(dir, "state")
	ca, credentials, cfg := filepath.Join(dir, "ca.pem"), filepath.Join(dir, "runner-token"), filepath.Join(dir, "runner.toml")
	mirrorWrite(t, ca, append(nativeRoots, proxyCA...))
	mirrorWrite(t, credentials, []byte(token))
	mirrorWrite(t, cfg, []byte(fmt.Sprintf(`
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
%s
`, state, root, machineURL, d.authURL, d.loreURL, runnerLoreFixture(t, lore), ca, credentials, executorConfig)))
	ctx, cancel := context.WithCancel(t.Context())
	cmd := exec.CommandContext(ctx, runnerBin, "-config", cfg)
	output := &lockedBuffer{}
	cmd.Stdout, cmd.Stderr = output, output
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = 15 * time.Second
	if err := cmd.Start(); err != nil {
		cancel()
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	t.Cleanup(func() {
		cancel()
		<-done
	})
	return state, output
}

// This TLS proxy serves only the runner machine API. Stock Lore uses the
// endpoint advertised by the native fixture, with SourceLab's managed TLS.
func sharedRunnerHTTPSFixture(t *testing.T, d mirrorInstance, observe ...func(*http.Response) error) (string, []byte) {
	t.Helper()
	target, err := url.Parse(d.webURL)
	if err != nil {
		t.Fatal(err)
	}
	reverse := httputil.NewSingleHostReverseProxy(target)
	if len(observe) > 0 {
		reverse.ModifyResponse = observe[0]
	}
	proxy := httptest.NewUnstartedServer(reverse)
	proxy.EnableHTTP2 = true
	certDir := t.TempDir()
	tlsConfig, proxyCA, err := internaltls.Prepare(certDir, []string{"127.0.0.1", "localhost"})
	if err != nil {
		t.Fatal(err)
	}
	cert, err := tls.LoadX509KeyPair(filepath.Join(certDir, "server.crt"), filepath.Join(certDir, "server.key"))
	if err != nil {
		t.Fatal(err)
	}
	tlsConfig.Certificates = []tls.Certificate{cert}
	proxy.TLS = tlsConfig
	proxy.StartTLS()
	t.Cleanup(proxy.Close)
	return proxy.URL, proxyCA
}

// The opt-in graph is exercised through two separate Runner registrations,
// genuine Docker jobs, and official Lore. Merely reporting two running
// leases cannot satisfy this test: both container markers must overlap.
func TestOfficialSharedRunnerRealDockerParallelPipeline(t *testing.T) {
	runner := os.Getenv("SOURCELAB_TEST_SHARED_RUNNER")
	if runner == "" {
		t.Skip("set SOURCELAB_TEST_SHARED_RUNNER to run the real Docker test")
	}
	for _, mode := range []string{"complete", "cancel"} {
		t.Run(mode, func(t *testing.T) { runRealDockerParallelPipeline(t, runner, mode == "cancel", false) })
	}
}

func TestOfficialSharedRunnerRealDockerParallelOutputs(t *testing.T) {
	runner := os.Getenv("SOURCELAB_TEST_SHARED_RUNNER")
	if runner == "" {
		t.Skip("set SOURCELAB_TEST_SHARED_RUNNER to run the real Docker test")
	}
	for _, mode := range []string{"complete", "cancel"} {
		t.Run(mode, func(t *testing.T) { runRealDockerParallelPipeline(t, runner, mode == "cancel", true) })
	}
}

func runRealDockerParallelPipeline(t *testing.T, runner string, cancelRunning, publishOutputs bool) {
	t.Helper()
	publishLive := publishOutputs && os.Getenv("SOURCELAB_TEST_SHARED_LIVE_LOGS") == "1"
	image, root := os.Getenv("SOURCELAB_TEST_SHARED_DOCKER_IMAGE"), os.Getenv("SOURCELAB_TEST_SHARED_CREDENTIAL_ROOT")
	lore, daemon := os.Getenv("SOURCELAB_TEST_LORE"), os.Getenv("SOURCELAB_TEST_LORESERVER")
	docker, err := exec.LookPath("docker")
	if err != nil || image == "" || root == "" || lore == "" || daemon == "" {
		t.Fatal("parallel Docker proof requires Docker, official Lore, image and no-swap credential root")
	}
	t.Setenv("NO_PROXY", "localhost,127.0.0.1,::1")
	t.Setenv("no_proxy", "localhost,127.0.0.1,::1")
	d := startMirrorInstanceWithAuth(t, lore, daemon, true)
	machineURL, proxyCA := sharedRunnerHTTPSFixture(t, d)
	repo := d.create(t, "parallel-docker")
	d.seed(t, repo, "proof-input.txt", []byte("old tracked content\n"))
	pin := d.seed(t, repo, ".sourcelab-ci.yml", []byte(`version: 2
stages: [build, verify]
jobs:
  - name: Left
    stage: build
    steps: [[/bin/sh, -ec, 'test "$(cat proof-input.txt)" = "old tracked content"; test ! -e Right-private; test ! -e .lore; test -z "${LORE_TOKEN:-}"; touch Left-private; if test -n "${SOURCELAB_ARTIFACT_DIR:-}"; then cp proof-input.txt "$SOURCELAB_ARTIFACT_DIR/result.txt"; fi; printf "dag-left-start\n"; sleep 40; test ! -e Right-private; printf "dag-left-finish\n"']]
  - name: Right
    stage: build
    steps: [[/bin/sh, -ec, 'test "$(cat proof-input.txt)" = "old tracked content"; test ! -e Left-private; test ! -e .lore; test -z "${LORE_TOKEN:-}"; touch Right-private; printf "dag-right-start\n"; sleep 40; test ! -e Left-private; printf "dag-right-finish\n"']]
  - name: Verify
    stage: verify
    needs: [Left, Right]
    steps: [[/bin/sh, -ec, 'test ! -e Left-private; test ! -e Right-private; printf "dag-verify-finish\n"']]
`))
	nativeRoots, err := os.ReadFile(d.ca)
	if err != nil {
		t.Fatal(err)
	}
	authRoot, err := os.ReadFile(d.authCA)
	if err != nil {
		t.Fatal(err)
	}
	nativeRoots = append(nativeRoots, authRoot...)
	dir := t.TempDir()
	ca := filepath.Join(dir, "ca.pem")
	mirrorWrite(t, ca, append(nativeRoots, proxyCA...))
	remote := d.loreURL + "/" + repo.Native
	owner := filepath.Join(dir, "native-owner")
	mirrorLogin(t, lore, dir, owner, ca, d.authURL, remote, d.owner.createManagedToken(t, "parallel-docker-owner"))
	branch := mirrorField(t, mirrorCLI(t, lore, dir, owner, ca, "repository", "info", remote), "repositoryData", "defaultBranch")
	if d.seed(t, repo, "proof-input.txt", []byte("new branch tip\n")) == pin {
		t.Fatal("native branch did not advance")
	}
	base := "/api/v1/repos/" + repo.ID
	code, body := d.owner.request(t, http.MethodPost, base+"/ci-pipelines", map[string]any{"branch_id": branch, "revision": pin, "parallel": true})
	var queued struct {
		ID       string
		Parallel bool
	}
	if code != 201 || json.Unmarshal(body, &queued) != nil || queued.ID == "" || !queued.Parallel {
		t.Fatalf("queue exact parallel pin: HTTP %d", code)
	}

	ctx, cancel := context.WithCancel(t.Context())
	var done []chan error
	defer func() {
		cancel()
		for _, ch := range done {
			<-ch
		}
	}()
	var states []string
	var outputs []*lockedBuffer
	var secrets []string
	t.Cleanup(func() {
		if !t.Failed() {
			return
		}
		jwt := regexp.MustCompile(`eyJ[A-Za-z0-9_-]+[.][A-Za-z0-9_-]+[.][A-Za-z0-9_-]+`)
		for _, output := range outputs {
			log := output.String()
			for _, token := range secrets {
				log = strings.ReplaceAll(log, token, "[redacted]")
			}
			t.Log(jwt.ReplaceAllString(log, "[redacted-jwt]"))
		}
	})
	for _, name := range []string{"Left runner", "Right runner"} {
		code, body := d.owner.request(t, http.MethodPost, base+"/ci-shared-runners", map[string]any{
			"name": name, "executor": "docker", "os": "linux", "arch": runtime.GOARCH, "run_untagged": true, "expires_in_days": 1,
		})
		var reg struct{ Token string }
		if code != 201 || json.Unmarshal(body, &reg) != nil || !strings.HasPrefix(reg.Token, "sl_shared_runner_") {
			t.Fatalf("register repository worker: HTTP %d", code)
		}
		dir := t.TempDir()
		state, token, config := filepath.Join(dir, "state"), filepath.Join(dir, "runner-token"), filepath.Join(dir, "runner.toml")
		states = append(states, state)
		mirrorWrite(t, token, []byte(reg.Token))
		cfg := fmt.Sprintf(`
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
cpus = 1
memory_mib = 512
work_mib = 128
timeout_seconds = 75
`, state, root, machineURL, d.authURL, d.loreURL, runnerLoreFixture(t, lore), ca, token, docker, image)
		if publishOutputs {
			cfg += "\npublish_logs = true\npublish_artifacts = true\nartifact_mib = 2\nartifact_retained_mib = 8\n"
		}
		if publishLive {
			cfg += "\npublish_live_logs = true\n"
		}
		mirrorWrite(t, config, []byte(cfg))
		cmd := exec.CommandContext(ctx, runner, "-config", config)
		output := &lockedBuffer{}
		outputs = append(outputs, output)
		secrets = append(secrets, reg.Token)
		cmd.Stdout, cmd.Stderr = output, output
		cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
		cmd.WaitDelay = 15 * time.Second
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		ch := make(chan error, 1)
		done = append(done, ch)
		go func() { ch <- cmd.Wait() }()
	}
	logs := func() map[string]string {
		out := map[string]string{}
		for _, dir := range states {
			files, _ := filepath.Glob(filepath.Join(dir, "*.log"))
			for _, file := range files {
				raw, err := os.ReadFile(file)
				if err == nil && len(raw) < 16384 {
					out[file] = string(raw)
				}
			}
		}
		return out
	}
	readOverlap := func() bool {
		left, right := "", ""
		for file, log := range logs() {
			if strings.Contains(log, "dag-left-start") {
				left = file
			}
			if strings.Contains(log, "dag-right-start") {
				right = file
			}
			if strings.Contains(log, "dag-left-finish") || strings.Contains(log, "dag-right-finish") || strings.Contains(log, "dag-verify-finish") {
				t.Fatal("a Docker job finished before observing two independent active jobs")
			}
		}
		if left != "" && right != "" {
			if filepath.Dir(left) == filepath.Dir(right) {
				t.Fatal("both jobs were executed by the same worker")
			}
			return true
		}
		return false
	}
	deadline := time.Now().Add(50 * time.Second)
	for !readOverlap() {
		if time.Now().After(deadline) {
			t.Fatal("two genuine Docker job start markers did not overlap")
		}
		time.Sleep(100 * time.Millisecond)
	}
	outputPath := base + "/ci-pipelines/" + queued.ID + "/jobs/"
	checkUnavailable := func() {
		t.Helper()
		for _, job := range []string{"Left", "Right", "Verify"} {
			for _, kind := range []string{"log", "artifact"} {
				code, _ := d.owner.request(t, http.MethodGet, outputPath+job+"/output/"+kind, nil)
				if code != http.StatusNotFound {
					t.Fatalf("unfinished or cancelled output %s/%s: HTTP %d", job, kind, code)
				}
			}
		}
	}
	if publishOutputs {
		checkUnavailable()
	}
	if publishLive {
		deadline = time.Now().Add(15 * time.Second)
		for {
			ok := true
			for job, marker := range map[string]string{"Left": "dag-left-start", "Right": "dag-right-start"} {
				code, body := d.owner.request(t, http.MethodGet, outputPath+job+"/output/live-log", nil)
				if code == http.StatusNotFound {
					ok = false
					continue
				}
				if code != http.StatusOK || strings.Contains(string(body), "-finish") {
					t.Fatalf("live output was not delivered during execution for %s: HTTP %d", job, code)
				}
				if !strings.Contains(string(body), marker) {
					ok = false
				}
			}
			if ok {
				checkUnavailable()
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("both active isolated Docker jobs did not expose live snapshots")
			}
			time.Sleep(150 * time.Millisecond)
		}
	}
	checkNoLive := func() {
		t.Helper()
		if publishLive {
			for _, job := range []string{"Left", "Right", "Verify"} {
				code, _ := d.owner.request(t, http.MethodGet, outputPath+job+"/output/live-log", nil)
				if code != http.StatusNotFound {
					t.Fatalf("stopped job exposed a live log: %s, HTTP %d", job, code)
				}
			}
		}
	}
	if cancelRunning {
		code, body := d.owner.request(t, http.MethodPost, base+"/ci-pipelines/"+queued.ID+"/cancel", nil)
		var r struct{ State string }
		if code != 200 || json.Unmarshal(body, &r) != nil || r.State != "cancelled" {
			t.Fatalf("cancel active parallel workers: HTTP %d", code)
		}
		checkNoLive()
		deadline = time.Now().Add(60 * time.Second)
		for time.Now().Before(deadline) {
			cancelled := 0
			for _, dir := range states {
				files, _ := filepath.Glob(filepath.Join(dir, "*.json"))
				for _, file := range files {
					var receipt struct{ Result, State string }
					raw, err := os.ReadFile(file)
					if err == nil && json.Unmarshal(raw, &receipt) == nil && receipt.Result == "cancelled" && receipt.State == "report_failed" {
						cancelled++
					}
				}
			}
			if cancelled == 2 {
				for _, log := range logs() {
					if strings.Contains(log, "dag-left-finish") || strings.Contains(log, "dag-right-finish") || strings.Contains(log, "dag-verify-finish") {
						t.Fatal("a cancelled workload or its dependent stage ran to completion")
					}
				}
				if publishOutputs {
					checkUnavailable()
				}
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
		t.Fatal("both Docker workers did not confirm cancellation on revoked leases")
	}
	deadline = time.Now().Add(120 * time.Second)
	for time.Now().Before(deadline) {
		code, body := d.owner.request(t, http.MethodGet, base+"/ci-pipelines", nil)
		var rows []struct{ ID, State, Revision string }
		if code != 200 || json.Unmarshal(body, &rows) != nil || len(rows) != 1 || rows[0].ID != queued.ID || rows[0].Revision != pin {
			t.Fatalf("invalid parallel run history: HTTP %d", code)
		}
		if rows[0].State == "failure" || rows[0].State == "cancelled" {
			t.Fatalf("parallel pipeline did not pass: %s", rows[0].State)
		}
		if rows[0].State == "success" {
			checkNoLive()
			markers := make(map[string]string)
			for file, log := range logs() {
				for _, marker := range []string{"dag-left-finish", "dag-right-finish", "dag-verify-finish"} {
					if strings.Contains(log, marker) {
						if markers[marker] != "" {
							t.Fatalf("named job executed more than once: %s", marker)
						}
						markers[marker] = file
					}
				}
			}
			if len(markers) != 3 || markers["dag-left-finish"] == markers["dag-right-finish"] || markers["dag-verify-finish"] == markers["dag-right-finish"] || markers["dag-verify-finish"] == markers["dag-left-finish"] {
				t.Fatal("three separate Docker job executions were not observed")
			}
			if publishOutputs {
				for job, expected := range map[string]string{"Left": "dag-left-finish", "Right": "dag-right-finish", "Verify": "dag-verify-finish"} {
					code, log := d.owner.request(t, http.MethodGet, outputPath+job+"/output/log", nil)
					if code != http.StatusOK || !strings.Contains(string(log), expected) {
						t.Fatalf("completed log for %s missing marker: HTTP %d", job, code)
					}
					for _, secret := range secrets {
						if bytes.Contains(log, []byte(secret)) {
							t.Fatal("downloaded job log contained a runner credential")
						}
					}
				}
				code, raw := d.owner.request(t, http.MethodGet, outputPath+"Left/output/artifact", nil)
				tarReader := tar.NewReader(bytes.NewReader(raw))
				entry, err := tarReader.Next()
				if code != http.StatusOK || err != nil || entry.Name != "result.txt" {
					t.Fatalf("completed log artifact missing expected file: HTTP %d (%v)", code, err)
				}
				result, err := io.ReadAll(io.LimitReader(tarReader, 1024))
				if err != nil || string(result) != "old tracked content\n" {
					t.Fatal("downloaded archive did not contain the exact pinned input")
				}
				code, _ = d.owner.request(t, http.MethodGet, outputPath+"Right/output/artifact", nil)
				if code != http.StatusNotFound {
					t.Fatalf("sibling artifact did not remain absent: HTTP %d", code)
				}
			}
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Fatal("parallel pipeline did not complete")
}
