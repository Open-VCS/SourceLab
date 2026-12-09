package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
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
	lore, daemon := os.Getenv("SOURCELAB_TEST_LORE"), os.Getenv("SOURCELAB_TEST_LORESERVER")
	root, image := os.Getenv("SOURCELAB_TEST_SHARED_CREDENTIAL_ROOT"), os.Getenv("SOURCELAB_TEST_SHARED_DOCKER_IMAGE")
	docker, dockerErr := exec.LookPath("docker")
	if lore == "" || daemon == "" || root == "" || image == "" || dockerErr != nil {
		t.Fatal("the opted-in test requires both official Lore binaries, real Docker, a pinned image and private no-swap tmpfs")
	}
	t.Setenv("NO_PROXY", "localhost,127.0.0.1,::1")
	t.Setenv("no_proxy", "localhost,127.0.0.1,::1")
	d := startMirrorInstanceWithAuth(t, lore, daemon, true)
	machineURL, proxyCA := sharedRunnerHTTPSFixture(t, d)
	repo := d.create(t, "shared-real-docker")
	pipeline := `version: 1
steps:
  - [/bin/sh, -ec, 'test -s .sourcelab-ci.yml; test ! -e .lore; printf "verified shared job\n"']
`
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
	mirrorLogin(t, lore, t.TempDir(), ownerHome, nativeCA, d.authURL, remote, d.owner.createManagedToken(t, "real-shared-docker"))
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
		"name": "disposable Linux Docker", "executor": "docker", "os": "linux", "arch": runtime.GOARCH,
		"tags": []string{"test-docker"}, "run_untagged": false, "expires_in_days": 1,
	}, "token")
	_ = post(path+"/ci-shared-runner-grants", map[string]any{"scope": "instance", "scope_id": ""}, "id")
	id := post(path+"/ci-pipelines", map[string]any{"branch_id": branch, "revision": pin, "tags": []string{"test-docker"}}, "id")

	dir := t.TempDir()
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
docker_binary = %q
ca_file = %q
runner_token_file = %q
image = %q
cpus = 1
memory_mib = 512
work_mib = 128
timeout_seconds = 60
`, filepath.Join(dir, "state"), root, machineURL, d.authURL, d.loreURL, lore, docker, ca, credentials, image)))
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
	defer func() {
		cancel()
		<-done
	}()
	report := func() string {
		log := output.String()
		files, _ := filepath.Glob(filepath.Join(dir, "state", "*.log"))
		for _, file := range files {
			if bytes, err := os.ReadFile(file); err == nil && len(bytes) < 16384 {
				log += "\n" + string(bytes)
			}
		}
		log = strings.ReplaceAll(log, token, "[redacted]")
		return regexp.MustCompile(`eyJ[A-Za-z0-9_-]+[.][A-Za-z0-9_-]+[.][A-Za-z0-9_-]+`).ReplaceAllString(log, "[redacted-jwt]")
	}
	deadline := time.Now().Add(90 * time.Second)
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

// This TLS proxy serves only the runner machine API. Stock Lore uses the
// endpoint advertised by the native fixture, with SourceLab's managed TLS.
func sharedRunnerHTTPSFixture(t *testing.T, d mirrorInstance) (string, []byte) {
	t.Helper()
	target, err := url.Parse(d.webURL)
	if err != nil {
		t.Fatal(err)
	}
	reverse := httputil.NewSingleHostReverseProxy(target)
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
