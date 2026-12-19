package main

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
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
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/internaltls"
	"github.com/Open-VCS/SourceLab/internal/repoapi"
	"github.com/Open-VCS/SourceLab/internal/repositoryhook"
	"github.com/Open-VCS/SourceLab/internal/store"
)

func TestOfficialLoreObservedTipCanDriveExactCIStatus(t *testing.T) {
	bin, daemon := os.Getenv("SOURCELAB_TEST_LORE"), os.Getenv("SOURCELAB_TEST_LORESERVER")
	if bin == "" || daemon == "" {
		t.Skip("official stock Lore binaries not supplied")
	}
	t.Setenv("NO_PROXY", "localhost,127.0.0.1,::1")
	t.Setenv("no_proxy", "localhost,127.0.0.1,::1")
	d := startMirrorInstance(t, bin, daemon)
	repo := d.create(t, "observed-ci")
	old := d.seed(t, repo, "initial.txt", []byte("initial"))
	path := "/api/v1/repos/" + repo.ID
	code, body := d.owner.request(t, http.MethodPost, path+"/webhooks", map[string]any{
		"url": "https://receiver.example.test/ci", "secret": strings.Repeat("fixture", 8), "events": []string{repositoryhook.BranchTipChanged},
	})
	var endpoint repositoryhook.Endpoint
	if code != 201 || json.Unmarshal(body, &endpoint) != nil || endpoint.ID == "" {
		t.Fatalf("enable observer: %d %s", code, body)
	}
	db, err := store.Open(t.Context(), "sqlite:"+d.dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	wait := func(fn func() bool) {
		t.Helper()
		deadline := time.Now().Add(35 * time.Second)
		for time.Now().Before(deadline) {
			if fn() {
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
		t.Fatal("observer did not verify and persist expected native branch state")
	}
	var baseline string
	wait(func() bool {
		err := db.QueryRow("SELECT baseline FROM repository_webhook_branch_subscriptions WHERE endpoint_id=?", endpoint.ID).Scan(&baseline)
		return err == nil && strings.Contains(baseline, old)
	})
	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM repository_webhook_deliveries WHERE endpoint_id=?", endpoint.ID).Scan(&count); err != nil || count != 0 {
		t.Fatalf("first observation sent history: %d %v", count, err)
	}
	native := d.loreURL + "/" + repo.Native
	home := filepath.Join(t.TempDir(), "lore")
	mirrorLogin(t, bin, t.TempDir(), home, d.ca, d.webURL, native, d.owner.createManagedToken(t, "native-observer-writer"))
	dir := filepath.Join(t.TempDir(), "native")
	mirrorCLI(t, bin, t.TempDir(), home, d.ca, "clone", native, dir)
	if err := os.WriteFile(filepath.Join(dir, "new.txt"), []byte("changed natively"), 0600); err != nil {
		t.Fatal(err)
	}
	mirrorCLI(t, bin, dir, home, d.ca, "stage", "new.txt")
	mirrorCLI(t, bin, dir, home, d.ca, "commit", "Advance the stock native branch")
	mirrorCLI(t, bin, dir, home, d.ca, "push")
	branch := mirrorField(t, mirrorCLI(t, bin, dir, home, d.ca, "repository", "info", native), "repositoryData", "defaultBranch")
	next := mirrorField(t, mirrorCLI(t, bin, dir, home, d.ca, "--remote", "branch", "info", branch), "branchInfo", "latestRemote")
	if next == old {
		t.Fatal("native push did not advance branch")
	}
	if runtime.GOOS != "linux" {
		// No native hook IPC on this platform: keep the original scheduled
		// poll test without a minute's wait.
		if _, err := db.Exec("UPDATE repository_webhook_branch_subscriptions SET next_scan=0 WHERE endpoint_id=?", endpoint.ID); err != nil {
			t.Fatal(err)
		}
	}
	// On managed Linux the preceding scan already established its minute
	// lease/cooldown. No override: the native push itself must wake it.
	var raw string
	wait(func() bool {
		return db.QueryRow("SELECT payload FROM repository_webhook_deliveries WHERE endpoint_id=? AND event=?", endpoint.ID, repositoryhook.BranchTipChanged).Scan(&raw) == nil
	})
	var event repositoryhook.Payload
	if json.Unmarshal([]byte(raw), &event) != nil || event.RepositoryID != repo.ID || event.Branch == nil || *event.Branch != (repositoryhook.BranchTip{ID: branch, Revision: next, PreviousRevision: old}) {
		t.Fatalf("unexpected event: %s", raw)
	}
	code, body = d.owner.request(t, http.MethodPost, path+"/revision-status-credentials", map[string]any{"context": "ci/observed", "expires_in_days": 30})
	var credential struct{ Token string }
	if code != 201 || json.Unmarshal(body, &credential) != nil || credential.Token == "" {
		t.Fatalf("create scoped CI credential: %d", code)
	}
	input, _ := json.Marshal(map[string]string{"branch_id": event.Branch.ID, "revision": event.Branch.Revision, "state": "success"})
	req, err := http.NewRequest(http.MethodPost, d.webURL+repoapi.RevisionStatusIngestPath, bytes.NewReader(input))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+credential.Token)
	req.Header.Set("Content-Type", "application/json")
	res, err := (&http.Client{Timeout: 8 * time.Second}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, res.Body)
	res.Body.Close()
	if res.StatusCode != 204 {
		t.Fatalf("verified native observed status was refused: %d", res.StatusCode)
	}
	code, body = d.owner.request(t, http.MethodGet, path+"/revision-statuses?revision="+next, nil)
	if code != 200 || !strings.Contains(string(body), "ci/observed") {
		t.Fatalf("observed status missing %d %s", code, body)
	}
	code, body = d.owner.request(t, http.MethodGet, path+"/revision-statuses?revision="+old, nil)
	if code != 200 || strings.Contains(string(body), "ci/observed") {
		t.Fatalf("observed status leaked onto previous pin %d %s", code, body)
	}
	t.Run("runner", func(t *testing.T) {
		if os.Getenv("SOURCELAB_TEST_RUNNER_BINARY") == "" {
			t.Skip("standalone SourceLab Runner binary not supplied")
		}
		// Assert the retained event is older than the current native branch
		// tip. A checkout that silently follows @LATEST will fail the build.
		mirrorWrite(t, filepath.Join(dir, "new.txt"), []byte("newer branch content"))
		mirrorCLI(t, bin, dir, home, d.ca, "stage", "new.txt")
		mirrorCLI(t, bin, dir, home, d.ca, "commit", "Advance beyond the observed build pin")
		mirrorCLI(t, bin, dir, home, d.ca, "push")
		latest := mirrorField(t, mirrorCLI(t, bin, dir, home, d.ca, "--remote", "branch", "info", branch), "branchInfo", "latestRemote")
		if latest == next {
			t.Fatal("expected a different native tip before running")
		}
		runObservedLoreBuild(t, d, repo, event, raw, path, bin, latest, func() string {
			mirrorWrite(t, filepath.Join(dir, "new.txt"), []byte("changed natively"))
			mirrorWrite(t, filepath.Join(dir, "poll-only.txt"), []byte("a distinct revision observed without a listener"))
			mirrorCLI(t, bin, dir, home, d.ca, "stage", "new.txt")
			mirrorCLI(t, bin, dir, home, d.ca, "stage", "poll-only.txt")
			mirrorCLI(t, bin, dir, home, d.ca, "commit", "Advance the branch while the observer is stopped")
			mirrorCLI(t, bin, dir, home, d.ca, "push")
			return mirrorField(t, mirrorCLI(t, bin, dir, home, d.ca, "--remote", "branch", "info", branch), "branchInfo", "latestRemote")
		})
	})
}

func runObservedLoreBuild(t *testing.T, d mirrorInstance, repo mirrorRepo, event repositoryhook.Payload, body, repoPath, bin, latest string, advance func() string) {
	t.Helper()
	dir := t.TempDir()
	upstream, err := url.Parse(d.webURL)
	if err != nil {
		t.Fatal(err)
	}
	reverse := httputil.NewSingleHostReverseProxy(upstream)
	protocols := new(http.Protocols)
	protocols.SetUnencryptedHTTP2(true)
	reverse.Transport = &http.Transport{Protocols: protocols}
	proxy := httptest.NewUnstartedServer(reverse)
	proxy.EnableHTTP2 = true
	proxyCertDir := filepath.Join(dir, "proxy-certs")
	tlsConfig, proxyCA, err := internaltls.Prepare(proxyCertDir, []string{"localhost", "127.0.0.1"})
	if err != nil {
		t.Fatal(err)
	}
	cert, err := tls.LoadX509KeyPair(filepath.Join(proxyCertDir, "server.crt"), filepath.Join(proxyCertDir, "server.key"))
	if err != nil {
		t.Fatal(err)
	}
	tlsConfig.Certificates = []tls.Certificate{cert}
	proxy.TLS = tlsConfig
	proxy.StartTLS()
	proxyOrigin := strings.Replace(proxy.URL, "127.0.0.1", "localhost", 1)
	t.Cleanup(proxy.Close)
	ca, err := os.ReadFile(d.ca)
	if err != nil {
		t.Fatal(err)
	}
	ca = append(ca, proxyCA...)
	bundle := filepath.Join(dir, "ca.pem")
	mirrorWrite(t, bundle, ca)
	statusCode, credentialBody := d.owner.request(t, http.MethodPost, repoPath+"/revision-status-credentials",
		map[string]any{"context": "ci/runner-fixture", "expires_in_days": 1})
	var credential struct{ ID, Token string }
	if statusCode != 201 || json.Unmarshal(credentialBody, &credential) != nil || credential.Token == "" || credential.ID == "" {
		t.Fatalf("create runner status credential: HTTP %d", statusCode)
	}
	read := d.scoped(t, repo, "")
	hookSecret, loreToken, statusToken := filepath.Join(dir, "hook"), filepath.Join(dir, "native"), filepath.Join(dir, "status")
	secret := strings.Repeat("fixture", 8)
	mirrorWrite(t, hookSecret, []byte(secret))
	mirrorWrite(t, loreToken, []byte(read))
	mirrorWrite(t, statusToken, []byte(credential.Token))
	docker := os.Getenv("SOURCELAB_TEST_RUNNER_DOCKER")
	image := os.Getenv("SOURCELAB_TEST_RUNNER_IMAGE")
	// Locally, a fixture executable checks argv and performs only the
	// trusted test command. Hosted CI supplies real Docker plus a fixture
	// image so the same test exercises the actual isolation boundary.
	if docker == "" && image == "" {
		t.Log("Docker unavailable: verifying with a trusted argv-checking local fixture")
		docker, image = filepath.Join(dir, "fixture-docker"), "sha256:"+strings.Repeat("1", 64)
		fixture := `#!/bin/sh
set -eu
shift 4
case "$1" in
  info) echo "linux 2 true true true true"; exit;;
  image) echo "$5"; exit;;
  rm) exit 0;;
  run) shift;;
  *) exit 30;;
esac
while [ "$#" -gt 0 ]; do
  case "$1" in
    --network=none) network=yes;;
    --tmpfs=/artifacts:rw,noexec,nosuid,nodev,size=4m,nr_inodes=2049,mode=1777) artifacts=yes;;
    --mount=type=bind,src=*,dst=/source,readonly,bind-recursive=disabled)
      src=${1#--mount=type=bind,src=}
      src=${src%,dst=/source,readonly,bind-recursive=disabled};;
    sourcelab-build) shift; break;;
  esac
  shift
done
test "$network" = yes
test "$artifacts" = yes
cd "$src"
artifactdir="$(mktemp -d)"
trap 'rm -rf "$artifactdir"' EXIT
export SOURCELAB_ARTIFACT_DIR="$artifactdir"
result=0
"$@" >&2 || result=1
tar -C "$artifactdir" -cf - . || exit 125
exit "$result"
`
		if err := os.WriteFile(docker, []byte(fixture), 0o700); err != nil {
			t.Fatal(err)
		}
	} else if docker == "" || image == "" {
		t.Fatal("set both real Docker fixture variables")
	}
	status := "127.0.0.1:" + strconv.Itoa(freePort(t))
	stateDir := filepath.Join(dir, "state")
	config := filepath.Join(dir, "runner.toml")
	command := `set -eu; test ! -e .lore; test -z "${LORE_TOKEN:-}${LORE_ACCESS_TOKEN:-}${SOURCELAB_STATUS_TOKEN:-}"; cp new.txt "$SOURCELAB_ARTIFACT_DIR/pin.txt"; test "$(cat new.txt)" = "changed natively"; printf '%s
' pinned-lore-content-built`
	if os.Getenv("SOURCELAB_TEST_RUNNER_DOCKER") != "" {
		command = `test "$(id -u)" -eq 65532 && test ! -w /source && test -w /work && test -w /artifacts && test ! -e /var/run/docker.sock; ` + command
	}
	mirrorWrite(t, config, []byte(fmt.Sprintf(`
listen = %q
state_directory = %q
sourcelab_url = %q
lore_url = %q
lore_auth_url = %q
lore_binary = %q
docker_binary = %q
ca_file = %q
repository_id = %q
lore_repository_id = %q
branches = [%q]
webhook_secret_file = %q
lore_token_file = %q
status_token_file = %q
image = %q
command = ["/bin/sh", "-c", %q]
timeout_seconds = 50
memory_mib = 256
work_mib = 128
artifact_mib = 4
artifact_retained_mib = 16
cpus = 1
`, status, stateDir, proxyOrigin, d.loreURL+"/"+repo.Native, d.webURL, runnerLoreFixture(t, bin), docker, bundle, repo.ID,
		event.NativeRepositoryID, event.Branch.ID, hookSecret, loreToken, statusToken, image, command)))
	cancel, stopped := startStandaloneRunner(t, config)
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-stopped:
			if err != nil {
				t.Errorf("runner shutdown: %v", err)
			}
		case <-time.After(20 * time.Second):
			t.Error("runner did not shut down")
		}
	})
	client := &http.Client{Timeout: time.Second, Transport: &http.Transport{}}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		r, err := client.Get("http://" + status + "/webhook")
		if err == nil {
			_ = r.Body.Close()
			break
		}
		time.Sleep(40 * time.Millisecond)
	}
	deliver := func(body string, e repositoryhook.Payload, authenticated bool, want int) {
		t.Helper()
		req, err := http.NewRequest(http.MethodPost, "http://"+status+"/webhook", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		stamp := strconv.FormatInt(time.Now().Unix(), 10)
		m := hmac.New(sha256.New, []byte(secret))
		fmt.Fprint(m, stamp+"."+e.DeliveryID+"."+body)
		req.Header.Set("X-SourceLab-Event", e.Event)
		req.Header.Set("X-SourceLab-Delivery", e.DeliveryID)
		req.Header.Set("X-SourceLab-Timestamp", stamp)
		hash := hex.EncodeToString(m.Sum(nil))
		if !authenticated {
			hash = strings.Repeat("0", 64)
		}
		req.Header.Set("X-SourceLab-Signature", "sha256="+hash)
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		if res.StatusCode != want {
			t.Fatalf("runner webhook status %d, want %d", res.StatusCode, want)
		}
	}
	deliver(body, event, false, http.StatusUnauthorized)
	deliver(body, event, true, http.StatusAccepted)
	deliver(body, event, true, http.StatusAccepted)
	waitRecord := func(pin, want string) {
		t.Helper()
		var got []byte
		deadline := time.Now().Add(55 * time.Second)
		for time.Now().Before(deadline) {
			got, _ = os.ReadFile(filepath.Join(stateDir, event.Branch.ID+"-"+pin+".json"))
			if strings.Contains(string(got), `"state": "`+want+`"`) {
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
		t.Fatalf("runner state never reached %q: %s", want, got)
	}
	checkArtifact := func(stateDir, pin, result, payload string) {
		t.Helper()
		key := filepath.Join(stateDir, event.Branch.ID+"-"+pin)
		archive, err := os.ReadFile(key + ".artifacts.tar")
		if err != nil {
			t.Fatal(err)
		}
		info, err := os.Stat(key + ".artifacts.tar")
		if err != nil || info.Mode().Perm() != 0o600 {
			t.Fatalf("artifact not private: %v %v", info, err)
		}
		tr := tar.NewReader(bytes.NewReader(archive))
		h, err := tr.Next()
		if err != nil || h.Name != "pin.txt" || h.Typeflag != tar.TypeReg {
			t.Fatalf("unexpected read-only artifact member: %+v %v", h, err)
		}
		actual, err := io.ReadAll(tr)
		if string(actual) != payload || err != nil {
			t.Fatalf("artifact did not match the pinned build input: %q %v", actual, err)
		}
		if _, err := tr.Next(); err != io.EOF {
			t.Fatalf("unexpected extra output in artifact: %v", err)
		}
		var receipt struct {
			Result string `json:"result"`
			Size   int    `json:"artifact_bytes"`
			Hash   string `json:"artifact_sha256"`
		}
		record, err := os.ReadFile(key + ".json")
		sum := sha256.Sum256(archive)
		if err != nil || json.Unmarshal(record, &receipt) != nil || receipt.Result != result || receipt.Size != len(archive) || receipt.Hash != hex.EncodeToString(sum[:]) {
			t.Fatalf("artifact ownership receipt wrong: %s, %v", record, err)
		}
		resp, err := client.Get("http://" + status + "/" + filepath.Base(key) + ".artifacts.tar")
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("artifact unexpectedly served by webhook listener: %d", resp.StatusCode)
		}
	}

	waitRecord(event.Branch.Revision, "reported")
	checkArtifact(stateDir, event.Branch.Revision, "success", "changed natively")
	buildLog, err := os.ReadFile(filepath.Join(stateDir, event.Branch.ID+"-"+event.Branch.Revision+".log"))
	if err != nil || !strings.Contains(string(buildLog), "pinned-lore-content-built") || strings.Contains(string(buildLog), credential.Token) {
		t.Fatalf("expected real build output for the immutable pin: %q, %v", buildLog, err)
	}
	statusCode, view := d.owner.request(t, http.MethodGet, repoPath+"/revision-statuses?revision="+event.Branch.Revision, nil)
	if statusCode != 200 || !strings.Contains(string(view), `"context":"ci/runner-fixture"`) || !strings.Contains(string(view), `"state":"success"`) {
		t.Fatalf("runner did not report a successful exact pin: %d %s", statusCode, view)
	}
	statusCode, view = d.owner.request(t, http.MethodGet, repoPath+"/revision-statuses?revision="+latest, nil)
	if statusCode != 200 || strings.Contains(string(view), "ci/runner-fixture") {
		t.Fatalf("runner report leaked onto moved tip: %d %s", statusCode, view)
	}
	statusCode, _ = d.owner.request(t, http.MethodDelete, repoPath+"/revision-status-credentials/"+credential.ID, nil)
	if statusCode != http.StatusNoContent {
		t.Fatalf("revoke runner status credential: %d", statusCode)
	}
	revoked := event
	revoked.DeliveryID = "6d6f3919-9a8e-4122-a6c7-02c585207945"
	revoked.Branch = &repositoryhook.BranchTip{ID: event.Branch.ID, Revision: latest, PreviousRevision: event.Branch.Revision}
	revokedBody, _ := json.Marshal(revoked)
	deliver(string(revokedBody), revoked, true, http.StatusAccepted)
	waitRecord(latest, "report_failed")
	checkArtifact(stateDir, latest, "failure", "newer branch content")
	statusCode, view = d.owner.request(t, http.MethodGet, repoPath+"/revision-statuses?revision="+latest, nil)
	if statusCode != 200 || strings.Contains(string(view), "ci/runner-fixture") {
		t.Fatalf("revoked runner wrote a status: %d %s", statusCode, view)
	}

	// Keep the webhook listener running while the polling worker starts.
	pollState := filepath.Join(dir, "poll-state")
	pollToken := filepath.Join(dir, "poll-status")
	pollConfig := filepath.Join(dir, "poll.toml")
	template, err := os.ReadFile(config)
	if err != nil {
		t.Fatal(err)
	}
	var pollTOML []string
	for line := range strings.SplitSeq(string(template), "\n") {
		switch {
		case strings.HasPrefix(line, "state_directory ="):
			line = fmt.Sprintf("state_directory = %q", pollState)
		case strings.HasPrefix(line, "status_token_file ="):
			line = fmt.Sprintf("status_token_file = %q", pollToken)
		case strings.HasPrefix(line, "webhook_secret_file ="):
			continue
		}
		pollTOML = append(pollTOML, line)
	}
	pollTOML = append(pollTOML, `trigger = "lore_poll"`, "poll_interval_seconds = 15")
	mirrorWrite(t, pollConfig, []byte(strings.Join(pollTOML, "\n")))
	statusCode, credentialBody = d.owner.request(t, http.MethodPost, repoPath+"/revision-status-credentials",
		map[string]any{"context": "ci/runner-poll", "expires_in_days": 1})
	if statusCode != 201 || json.Unmarshal(credentialBody, &credential) != nil || credential.Token == "" {
		t.Fatalf("create local polling status credential: HTTP %d", statusCode)
	}
	mirrorWrite(t, pollToken, []byte(credential.Token))

	startPoll := func() (func(), <-chan error) {
		stop, result := startStandaloneRunner(t, pollConfig)
		t.Cleanup(stop)
		return stop, result
	}
	waitPoll := func(result <-chan error, test func() bool) {
		t.Helper()
		deadline := time.Now().Add(45 * time.Second)
		for time.Now().Before(deadline) {
			if test() {
				return
			}
			select {
			case err := <-result:
				t.Fatalf("local polling stopped unexpectedly: %v", err)
			case <-time.After(100 * time.Millisecond):
			}
		}
		t.Fatal("local polling did not reach the expected persisted result")
	}
	baselinePath := filepath.Join(pollState, "lore-poll-baseline")
	stopPoll, polled := startPoll()
	waitPoll(polled, func() bool {
		raw, _ := os.ReadFile(baselinePath)
		var got map[string]string
		return json.Unmarshal(raw, &got) == nil && got[event.Branch.ID] == latest
	})
	entries, err := os.ReadDir(filepath.Join(pollState, "lore-poll-private", "metadata"))
	if err != nil || len(entries) != 1 || entries[0].Name() != ".lore" {
		t.Fatalf("local observation materialized files: %v %v", entries, err)
	}
	queued, err := filepath.Glob(filepath.Join(pollState, "*.json"))
	if err != nil || len(queued) != 0 {
		t.Fatalf("quiet observation queued history: %v %v", queued, err)
	}
	stopPoll()
	if err := <-polled; err != nil {
		t.Fatal(err)
	}
	pin := advance()
	if pin == latest {
		t.Fatal("expected an exact new native pin while the local observer was stopped")
	}
	stopPoll, polled = startPoll()
	receiptPath := filepath.Join(pollState, event.Branch.ID+"-"+pin+".json")
	waitPoll(polled, func() bool {
		data, _ := os.ReadFile(receiptPath)
		return strings.Contains(string(data), `"state": "reported"`)
	})
	checkArtifact(pollState, pin, "success", "changed natively")
	statusCode, view = d.owner.request(t, http.MethodGet, repoPath+"/revision-statuses?revision="+pin, nil)
	if statusCode != 200 || !strings.Contains(string(view), `"context":"ci/runner-poll"`) || !strings.Contains(string(view), `"state":"success"`) {
		t.Fatalf("local observer did not report the correct exact pin: %d %s", statusCode, view)
	}
	stopPoll()
	if err := <-polled; err != nil {
		t.Fatal(err)
	}
	original, err := os.ReadFile(receiptPath)
	if err != nil {
		t.Fatal(err)
	}
	stopPoll, polled = startPoll()
	waitPoll(polled, func() bool {
		_, err := os.Stat(filepath.Join(pollState, "lore-poll-private", "metadata", ".lore", "id"))
		return err == nil
	})
	stopPoll()
	if err := <-polled; err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(receiptPath)
	if err != nil || !bytes.Equal(after, original) {
		t.Fatalf("restarting local observation altered a completed receipt: %v", err)
	}

}

// Test the runner through its published CLI, not by importing its implementation.
func startStandaloneRunner(t *testing.T, config string) (func(), <-chan error) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	cmd := exec.CommandContext(ctx, os.Getenv("SOURCELAB_TEST_RUNNER_BINARY"), "-config", config)
	cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = 15 * time.Second
	if err := cmd.Start(); err != nil {
		cancel()
		t.Fatal(err)
	}
	stopped := make(chan error, 1)
	go func() {
		err := cmd.Wait()
		if cmd.ProcessState.Success() && ctx.Err() != nil {
			err = nil
		}
		stopped <- err
	}()
	return cancel, stopped
}
