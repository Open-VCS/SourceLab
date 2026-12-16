package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/internaltls"
	"github.com/Open-VCS/SourceLab/internal/loreserver"
	"github.com/Open-VCS/SourceLab/internal/store"
	"github.com/pelletier/go-toml/v2"
)

const (
	mirrorTeamNamespaceID = "11111111-1111-4111-8111-111111111111"
	mirrorProjectID       = "22222222-2222-4222-8222-222222222222"
)

type mirrorInstance struct {
	authURL, authCA                               string
	root, webURL, loreURL, ca, dbPath, workspaces string
	owner                                         *sessionClient
	stop                                          func()
}

type mirrorRepo struct {
	ID     string `json:"id"`
	Native string `json:"lore_remote_name"`
}

func startMirrorInstance(t *testing.T, binary, server string) mirrorInstance {
	t.Helper()
	return startMirrorInstanceWithAuth(t, binary, server, false)
}

func startMirrorInstanceWithAuth(t *testing.T, binary, server string, httpsAuth bool) mirrorInstance {
	t.Helper()
	return startMirrorInstanceWithAuthAndWeb(t, binary, server, httpsAuth, "")
}

type mirrorFixtureConfiguration func(root, localURL string) (publicURL, extraTOML string, transport http.RoundTripper)

func startMirrorInstanceWithAuthAndWeb(t *testing.T, binary, server string, httpsAuth bool, web string, extra ...mirrorFixtureConfiguration) mirrorInstance {
	t.Helper()
	root := t.TempDir()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	port, health := freePort(t), freePort(t)
	for health == port {
		health = freePort(t)
	}

	d := mirrorInstance{root: root, webURL: fmt.Sprintf("http://localhost:%d", listener.Addr().(*net.TCPAddr).Port),
		loreURL: fmt.Sprintf("lores://localhost:%d", port), dbPath: filepath.Join(root, "database.db"),
		workspaces: filepath.Join(root, "workspaces"), ca: filepath.Join(root, "lore", "tls", "ca.crt")}
	localURL := d.webURL
	var extraTOML string
	var transport http.RoundTripper
	if len(extra) > 0 {
		d.webURL, extraTOML, transport = extra[0](root, localURL)
	}
	var systemCASetting string
	if runtime.GOOS == "windows" && httpsAuth {
		// The Docker system bundle path is unavailable on Windows. Supply a
		// disposable trust anchor; SourceLab still appends its own auth CA.
		_, caPEM, err := internaltls.Prepare(filepath.Join(root, "system-ca-fixture"), nil)
		if err != nil {
			t.Fatal(err)
		}
		caPath := filepath.Join(root, "system-ca.pem")
		mirrorWrite(t, caPath, caPEM)
		systemCASetting = fmt.Sprintf("system_ca_file = %q\n", caPath)
	}
	seedOrgProject(t, d.dbPath, mirrorTeamNamespaceID, mirrorProjectID)
	configPath := filepath.Join(root, "sourcelab.toml")
	// Pin the file, not only the directory: TestMain supplies a per-process
	// SOURCELAB_DATA_DIR unless it is set, which overrides the directory.
	fixture := fmt.Sprintf(`[server]
bind_address = %q
public_url = %q
web_directory = %q
[database]
url = %q
[repositories]
root = %q
[lore]
cli_binary = %q
server_binary = %q
data_root = %q
expected_version = "0.15.0"
public_url = %q
port = %d
health_port = %d
[security]
signing_key_directory = %q
signing_key_file = %q
%s[database_backups]
enabled = false
`, listener.Addr().String(), d.webURL, web, "sqlite://"+d.dbPath, d.workspaces,
		binary, server, filepath.Join(root, "lore"), d.loreURL, port, health, root, filepath.Join(root, "lore-signing-key.pem"), systemCASetting)
	d.authURL = d.webURL
	if httpsAuth {
		authPort := freePort(t)
		for authPort == port || authPort == health || authPort == listener.Addr().(*net.TCPAddr).Port {
			authPort = freePort(t)
		}
		d.authURL = fmt.Sprintf("https://localhost:%d", authPort)
		d.authCA = filepath.Join(root, "lore", "internal-tls", "ca.crt")
		fixture += fmt.Sprintf("\n[authentication]\nlore_auth_url = %q\n", d.authURL)
	}
	configBytes := []byte(fixture + extraTOML)
	if runtime.GOOS == "windows" {
		configBytes = provisionedMirrorTOML(t, configBytes)
	}
	mirrorWrite(t, configPath, configBytes)
	d.stop = startMirrorProcess(t, root, localURL, configPath, listener.(*net.TCPListener))
	d.owner = newSessionClient(t, d.webURL)
	if transport != nil {
		d.owner.http.Transport = transport
	}
	id := d.owner.register(t, "mirrorowner", "mirrorowner@example.test", "disposable-strong-password")
	insertMembership(t, d.dbPath, mirrorTeamNamespaceID, id, "owner")
	return d
}

// Provision the real schema before Windows Runner acceptance. SourceLab's
// normal config validation remains on; first boot and Windows config writes
// (including directory synchronization) are outside the Runner proof.
func provisionedMirrorTOML(t *testing.T, overlay []byte) []byte {
	t.Helper()
	example, err := instanceconfig.ExampleWithOptions(instanceconfig.Options{})
	if err != nil {
		t.Fatal(err)
	}
	var settings, overrides map[string]any
	if err := toml.Unmarshal(example, &settings); err != nil {
		t.Fatal(err)
	}
	if err := toml.Unmarshal(overlay, &overrides); err != nil {
		t.Fatal(err)
	}
	var merge func(map[string]any, map[string]any)
	merge = func(dst, src map[string]any) {
		for key, value := range src {
			from, fromTable := value.(map[string]any)
			into, intoTable := dst[key].(map[string]any)
			if fromTable && intoTable {
				merge(into, from)
			} else {
				dst[key] = value
			}
		}
	}
	merge(settings, overrides)
	provisioned, err := toml.Marshal(settings)
	if err != nil {
		t.Fatal(err)
	}
	return provisioned
}

func startMirrorProcess(t *testing.T, root, webURL, configPath string, listeners ...*net.TCPListener) func() {
	t.Helper()
	output := &lockedBuffer{}
	child := exec.Command(os.Args[0], "-test.run=^TestAuthenticatedMirrorServerHelper$")
	child.Dir = root
	child.Env = []string{
		"PATH=" + os.Getenv("PATH"), "HOME=" + filepath.Join(root, "home"),
		"XDG_CONFIG_HOME=" + filepath.Join(root, "home", "config"), "XDG_DATA_HOME=" + filepath.Join(root, "home", "data"),
		"SOURCELAB_CONFIG_FILE=" + configPath, "SOURCELAB_TEST_MIRROR_CHILD=1",
		"NO_PROXY=localhost,127.0.0.1,::1", "no_proxy=localhost,127.0.0.1,::1",
	}
	// Explicitly trust the private certificate bundle of a disposable TLS S3
	// fixture, without forwarding unrelated host credentials to the test child.
	if ca := os.Getenv("SOURCELAB_TEST_S3_CA_BUNDLE"); ca != "" {
		child.Env = append(child.Env, "SSL_CERT_FILE="+ca)
	}
	// Pass the bound web listener into the Unix test child. Releasing a
	// discovered port and binding it again allowed a second fixture to take it
	// while this process was starting. Windows does not support ExtraFiles.
	var inherited *os.File
	if len(listeners) > 0 && listeners[0] != nil {
		if runtime.GOOS == "windows" {
			_ = listeners[0].Close()
		} else {
			var err error
			inherited, err = listeners[0].File()
			if err != nil {
				t.Fatal(err)
			}
			defer inherited.Close()
			child.ExtraFiles = []*os.File{inherited}
			child.Env = append(child.Env, "SOURCELAB_TEST_MIRROR_LISTENER=1")
		}
	}
	// Windows subprocesses cannot receive os.Interrupt. Closing a private
	// stdin pipe cancels the server context so it stops its stock Lore child.
	var shutdown io.WriteCloser
	if runtime.GOOS == "windows" {
		var err error
		shutdown, err = child.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		home := filepath.Join(root, "home")
		child.Env = append(child.Env, "USERPROFILE="+home, "APPDATA="+filepath.Join(home, "appdata"),
			"LOCALAPPDATA="+filepath.Join(home, "localappdata"), "TEMP="+root, "TMP="+root,
			"LORE_GLOBAL_PATH="+filepath.Join(home, "lore-global"), "LORE_AUTH_PATH="+filepath.Join(home, "lore-auth"),
			"LORE_AUTH_STORE=fallback")
	}
	child.Stdout, child.Stderr = output, output
	if err := child.Start(); err != nil {
		if shutdown != nil {
			_ = shutdown.Close()
		}
		t.Fatal(err)
	}
	if inherited != nil {
		_ = inherited.Close()
		_ = listeners[0].Close()
	}
	var stopped error
	done := make(chan struct{})
	go func() { stopped = child.Wait(); close(done) }()
	var stopOnce sync.Once
	stop := func() {
		stopOnce.Do(func() {
			if shutdown != nil {
				_ = shutdown.Close()
			} else {
				_ = child.Process.Signal(os.Interrupt)
			}
			select {
			case <-done:
				if stopped != nil {
					t.Errorf("disposable SourceLab shutdown: %v", stopped)
				}
			case <-time.After(60 * time.Second):
				_ = child.Process.Kill()
				<-done
				t.Error("disposable SourceLab did not stop")
			}
		})
	}
	t.Cleanup(stop)
	e2eWaitReady(t, webURL+"/ready", done, &stopped, output)
	return stop
}

func TestAuthenticatedMirrorServerHelper(t *testing.T) {
	if os.Getenv("SOURCELAB_TEST_MIRROR_CHILD") != "1" {
		t.Skip("disposable subprocess entry")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if runtime.GOOS == "windows" {
		go func() {
			_, _ = io.Copy(io.Discard, os.Stdin)
			stop()
		}()
	}
	if os.Getenv("SOURCELAB_TEST_MIRROR_LISTENER") == "1" {
		file := os.NewFile(3, "mirror-test-web-listener")
		listener, err := net.FileListener(file)
		_ = file.Close()
		if err != nil {
			t.Fatal(err)
		}
		defer listener.Close()
		cfg, err := loadPersistentConfig()
		if err != nil {
			t.Fatal(err)
		}
		if err := serve(ctx, cfg, serveOptions{stdout: io.Discard, stderr: os.Stderr, listener: listener}); err != nil {
			t.Fatal(err)
		}
		return
	}
	if runtime.GOOS == "windows" {
		cfg, err := loadPersistentConfig()
		if err != nil {
			t.Fatal(err)
		}
		err = serve(ctx, cfg, serveOptions{stdout: io.Discard, stderr: os.Stderr})
		if err != nil {
			// The disposable Windows proof does not ship or assert a
			// native Windows SourceLab server. Go cannot send os.Interrupt
			// there; the supervisor kills and waits for stock Lore after
			// its drain deadline. Accept only the sole expected timeout
			// after a test-requested stop, with the listener demonstrably
			// released. Unrelated errors and failures to reap still fail.
			if errs, ok := err.(interface{ Unwrap() []error }); ok && len(errs.Unwrap()) == 1 {
				err = errs.Unwrap()[0]
			}
			port, ok := cfg.configuration.Value("lore.health_port").(int64)
			if ctx.Err() == nil || (err != loreserver.ErrShutdownTimeout && err != context.DeadlineExceeded) || !ok || port < 1 {
				t.Fatal(err)
			}
			l, bindErr := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
			if bindErr != nil {
				t.Fatalf("stock Windows Lore fixture did not release its health listener: %v", bindErr)
			}
			_ = l.Close()
			t.Log("stock Lore fixture exited through the bounded Windows teardown")
		}
		return
	}
	if err := run(ctx, []string{"serve"}, io.Discard, os.Stderr); err != nil {
		t.Fatal(err)
	}
}

func mirrorLogin(t *testing.T, binary, dir, home, ca, auth, remote, token string) {
	t.Helper()
	cmd := e2eLoreCommand(binary, dir, home, ca, "auth", "login", remote, "--token-type", "lore", "--auth-url", auth, "--no-browser", "--non-interactive")
	cmd.Env = append(cmd.Env, "LORE_TOKEN="+token)
	if raw, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("disposable native login failed: %v (%s)", err, strings.ReplaceAll(string(raw), token, "[redacted]"))
	}
}

func mirrorWrite(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func (d mirrorInstance) create(t *testing.T, slug string) mirrorRepo {
	t.Helper()
	code, body := d.owner.request(t, http.MethodPost, "/api/v1/projects/"+mirrorProjectID+"/repos", map[string]string{"slug": slug, "visibility": "private"})
	var repo mirrorRepo
	if code != http.StatusCreated || json.Unmarshal(body, &repo) != nil || repo.ID == "" || repo.Native == "" {
		t.Fatalf("create disposable repository %s: HTTP %d (%s)", slug, code, body)
	}
	return repo
}

func (d mirrorInstance) seed(t *testing.T, repo mirrorRepo, filename string, data []byte) string {
	t.Helper()
	work := workspaceFor(t, d.dbPath, d.workspaces, repo.ID)
	mirrorWrite(t, filepath.Join(work, filename), data)
	code, body := d.owner.request(t, http.MethodPost, "/api/v1/repos/"+repo.ID+"/commit", map[string]any{"message": "Seed mirror fixture", "files": []string{filename}})
	var result struct{ Revision string }
	if code != http.StatusOK || json.Unmarshal(body, &result) != nil || len(result.Revision) != 64 {
		t.Fatalf("seed fixture: HTTP %d (%s)", code, body)
	}
	return result.Revision
}

func (d mirrorInstance) scoped(t *testing.T, repo mirrorRepo, requestedScope string) string {
	t.Helper()
	body := map[string]any{"name": "disposable-mirror", "expires_in_days": 1}
	if requestedScope != "" {
		body["scopes"] = requestedScope
	}
	code, raw := d.owner.request(t, http.MethodPost, "/api/v1/repos/"+repo.ID+"/access-tokens", body)
	if requestedScope != "" && (code == http.StatusBadRequest || code == http.StatusUnprocessableEntity) {
		return ""
	}
	var result struct{ Token string }
	if code != http.StatusCreated || json.Unmarshal(raw, &result) != nil || result.Token == "" {
		t.Fatalf("cannot issue disposable token: HTTP %d (redacted)", code)
	}
	return result.Token
}

func mirrorCLI(t *testing.T, binary, dir, home, ca string, args ...string) string {
	t.Helper()
	cmd := e2eLoreCommand(binary, dir, home, ca, append([]string{"--json", "--non-interactive"}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("native %s failed: %v\n%s", args[0], err, out)
	}
	return string(out)
}

func mirrorField(t *testing.T, out, tag, field string) string {
	t.Helper()
	for _, line := range strings.Split(out, "\n") {
		var row struct {
			Tag  string `json:"tagName"`
			Data map[string]json.RawMessage
		}
		var value string
		if json.Unmarshal([]byte(line), &row) == nil && row.Tag == tag && json.Unmarshal(row.Data[field], &value) == nil && value != "" {
			return value
		}
	}
	t.Fatalf("native output did not contain %s/%s", tag, field)
	return ""
}

func TestAuthenticatedLoreSnapshotMirrorBoundary(t *testing.T) {
	binary, server := os.Getenv("SOURCELAB_TEST_LORE"), os.Getenv("SOURCELAB_TEST_LORESERVER")
	if binary == "" || server == "" {
		if os.Getenv("SOURCELAB_TEST_MIRROR_OUTAGE") == "1" {
			t.Fatal("the opted-in mirror outage drill requires both stock Lore tools")
		}
		t.Skip("official stock 0.15.0 binaries not supplied")
	}
	for _, bin := range []string{binary, server} {
		out, err := exec.Command(bin, "--version").CombinedOutput()
		if err != nil || !strings.Contains(string(out), "0.15.0") {
			t.Fatal("test requires official 0.15.0 binaries")
		}
	}
	for _, variable := range []string{"LORE_TOKEN", "LORE_ACCESS_TOKEN", "LORE_IDENTITY_TOKEN", "LORE_TLS_INSECURE", "LORE_INSECURE", "SOURCELAB_LORE_TLS_INSECURE"} {
		t.Setenv(variable, "")
	}
	t.Setenv("NO_PROXY", "localhost,127.0.0.1,::1")
	t.Setenv("no_proxy", "localhost,127.0.0.1,::1")
	src, dst := startMirrorInstance(t, binary, server), startMirrorInstance(t, binary, server)
	from, to, other := src.create(t, "mirror-source"), dst.create(t, "mirror-target"), dst.create(t, "other-private")
	seedData := []byte("native\x00binary snapshot\xff")
	pin := src.seed(t, from, "payload.dat", seedData)
	expected := dst.seed(t, to, "baseline.txt", []byte("target baseline"))
	dst.seed(t, other, "private.txt", []byte("must not cross repo"))
	fromURL, toURL, otherURL := src.loreURL+"/"+from.Native, dst.loreURL+"/"+to.Native, dst.loreURL+"/"+other.Native
	local := t.TempDir()
	readHome, targetReadHome, writerHome, ownerHome := filepath.Join(local, "reader"), filepath.Join(local, "target-reader"), filepath.Join(local, "target-writer"), filepath.Join(local, "other-writer")
	mirrorLogin(t, binary, local, readHome, src.ca, src.webURL, fromURL, src.scoped(t, from, ""))
	pinned := filepath.Join(local, "pinned")
	mirrorCLI(t, binary, local, readHome, src.ca, "clone", fromURL, pinned, "--revision", pin)
	if actual := mirrorField(t, mirrorCLI(t, binary, pinned, readHome, src.ca, "--offline", "history", "--oneline", "1"), "revisionHistoryEntry", "revision"); actual != pin {
		t.Fatal("source authenticated clone did not pin exact revision")
	}
	data, err := os.ReadFile(filepath.Join(pinned, "payload.dat"))
	if err != nil || !bytes.Equal(data, seedData) {
		t.Fatal("wrong source bytes")
	}

	readToken := dst.scoped(t, to, "lore:read lore:write")
	if readToken == "" {
		readToken = dst.scoped(t, to, "")
	}
	mirrorLogin(t, binary, local, targetReadHome, dst.ca, dst.webURL, toURL, readToken)
	readClone := filepath.Join(local, "target-reader-clone")
	mirrorCLI(t, binary, local, targetReadHome, dst.ca, "clone", toURL, readClone)
	mirrorWrite(t, filepath.Join(readClone, "payload.dat"), data)
	mirrorCLI(t, binary, readClone, targetReadHome, dst.ca, "stage", "payload.dat")
	mirrorCLI(t, binary, readClone, targetReadHome, dst.ca, "commit", "Scoped token must not publish")
	if out, err := e2eLoreRunErr(binary, readClone, targetReadHome, dst.ca, "push"); err == nil || !loreAuthorizationDenied(out) {
		t.Fatalf("expected authorization denial from destination repository token, got: %v\n%s", err, out)
	}
	t.Log("confirmed stock repository token reads but cannot write, even when write scope was supplied at creation")

	code, raw := dst.owner.request(t, http.MethodPost, "/api/v1/repos/"+to.ID+"/access-tokens",
		map[string]any{"name": "scoped write fixture", "expires_in_days": 1, "mode": "mirror_write"})
	var writer struct{ ID, Token, Mode string }
	if code != http.StatusCreated || json.Unmarshal(raw, &writer) != nil || writer.Token == "" || writer.Mode != "mirror_write" {
		t.Fatalf("issue explicit mirror write token: HTTP %d (redacted)", code)
	}
	mirrorLogin(t, binary, local, writerHome, dst.ca, dst.webURL, toURL, writer.Token)
	if out, err := e2eLoreRunErr(binary, local, writerHome, dst.ca, "clone", otherURL, filepath.Join(local, "outside-scope")); err == nil || (!loreAuthorizationDenied(out) && !strings.Contains(out, "[Error] Not found")) {
		t.Fatalf("scoped writer unexpectedly acquired an unrelated repo grant: %v\n%s", err, out)
	}
	target := filepath.Join(local, "target")
	mirrorCLI(t, binary, local, writerHome, dst.ca, "clone", toURL, target)
	head := func(dir, home string) string {
		return mirrorField(t, mirrorCLI(t, binary, dir, home, dst.ca, "--remote", "branch", "info", "main"), "branchInfo", "latestRemote")
	}
	if old := head(target, writerHome); old != expected {
		t.Fatal("destination precondition changed before first import")
	}
	mirrorWrite(t, filepath.Join(target, "payload.dat"), data)
	mirrorCLI(t, binary, target, writerHome, dst.ca, "stage", "payload.dat")
	mirrorCLI(t, binary, target, writerHome, dst.ca, "commit", "Snapshot of "+pin)
	mirrorCLI(t, binary, target, writerHome, dst.ca, "push")
	imported := head(target, writerHome)
	if imported == expected || imported == pin {
		t.Fatal("destination did not commit an independent import")
	}
	check := filepath.Join(local, "recheck")
	mirrorCLI(t, binary, local, writerHome, dst.ca, "clone", toURL, check)
	if got, err := os.ReadFile(filepath.Join(check, "payload.dat")); err != nil || !bytes.Equal(got, seedData) {
		t.Fatal("authenticated import bytes differed")
	}

	mirrorLogin(t, binary, local, ownerHome, dst.ca, dst.webURL, toURL, dst.owner.createManagedToken(t, "independent-writer"))
	competing := filepath.Join(local, "competing")
	mirrorCLI(t, binary, local, ownerHome, dst.ca, "clone", toURL, competing)
	mirrorWrite(t, filepath.Join(target, "stale.dat"), []byte("stale"))
	mirrorCLI(t, binary, target, writerHome, dst.ca, "stage", "stale.dat")
	mirrorCLI(t, binary, target, writerHome, dst.ca, "commit", "Stale mirror attempt")
	mirrorWrite(t, filepath.Join(competing, "external.dat"), []byte("external writer wins"))
	mirrorCLI(t, binary, competing, ownerHome, dst.ca, "stage", "external.dat")
	mirrorCLI(t, binary, competing, ownerHome, dst.ca, "commit", "Concurrent independent edit")
	mirrorCLI(t, binary, competing, ownerHome, dst.ca, "push")
	moved := head(competing, ownerHome)
	if moved == imported || head(target, writerHome) != moved {
		t.Fatal("stock remote expected-head check did not reveal divergence")
	}
	if out, err := e2eLoreRunErr(binary, target, writerHome, dst.ca, "push"); err == nil {
		t.Fatalf("stale unforced push accepted:\n%s", out)
	}
	if head(competing, ownerHome) != moved {
		t.Fatal("stale push changed independent target")
	}
	final := filepath.Join(local, "final")
	mirrorCLI(t, binary, local, ownerHome, dst.ca, "clone", toURL, final)
	if got, err := os.ReadFile(filepath.Join(final, "external.dat")); err != nil || string(got) != "external writer wins" {
		t.Fatal("independent write was lost")
	}
	if _, err := os.Lstat(filepath.Join(final, "stale.dat")); !os.IsNotExist(err) {
		t.Fatal("stale candidate leaked to destination")
	}
	// The token is owned by the instance owner, but must never inherit the
	// owner's ability to push to protected branches.
	branch := mirrorField(t, mirrorCLI(t, binary, competing, ownerHome, dst.ca, "--remote", "branch", "info", "main"), "branchInfo", "id")
	mirrorCLI(t, binary, competing, ownerHome, dst.ca, "--remote", "branch", "protect", branch)
	fenced := filepath.Join(local, "protected-writer")
	mirrorCLI(t, binary, local, writerHome, dst.ca, "clone", toURL, fenced)
	mirrorWrite(t, filepath.Join(fenced, "denied.txt"), []byte("cannot bypass protection"))
	mirrorCLI(t, binary, fenced, writerHome, dst.ca, "stage", "denied.txt")
	mirrorCLI(t, binary, fenced, writerHome, dst.ca, "commit", "Protected push must be denied")
	if _, err := e2eLoreRunErr(binary, fenced, writerHome, dst.ca, "push"); err == nil || head(competing, ownerHome) != moved {
		t.Fatal("scoped write credential bypassed Lore branch protection")
	}
	code, _ = dst.owner.request(t, http.MethodDelete, "/api/v1/repos/"+to.ID+"/access-tokens/"+writer.ID, nil)
	if code != http.StatusNoContent {
		t.Fatalf("revoke mirror token: HTTP %d", code)
	}
	if _, err := e2eLoreRunErr(binary, local, writerHome, dst.ca, "clone", toURL, filepath.Join(local, "revoked")); err == nil {
		t.Fatal("revoked mirror token retained access")
	}
	// Restore the fixture policy for the next scoped credential. Existing
	// user-visible token tests above still exercise a real protected branch.
	mirrorCLI(t, binary, competing, ownerHome, dst.ca, "--remote", "branch", "unprotect", branch)
	runLiveLoreMirror(t, binary, src, dst, from, to, fromURL, toURL, readHome, local, branch, ownerHome)

	t.Log("confirmed separate TLS endpoints, repo-scoped write, protection, revocation and stale-tip rejection")
}

func runLiveLoreMirror(t *testing.T, binary string, src, dst mirrorInstance, from, to mirrorRepo, fromURL, toURL, readHome, home, targetBranch, dstOwnerHome string) {
	t.Helper()
	const authPath = "/access-tokens"
	code, raw := dst.owner.request(t, http.MethodPost, "/api/v1/repos/"+to.ID+authPath, map[string]any{
		"name": "scheduled writer", "expires_in_days": 1, "mode": "mirror_write",
	})
	var auth struct{ Token string }
	if code != http.StatusCreated || json.Unmarshal(raw, &auth) != nil || auth.Token == "" {
		t.Fatalf("create job credential: HTTP %d (redacted)", code)
	}
	db, err := store.Open(t.Context(), "sqlite://"+dst.dbPath)
	if err != nil {
		t.Fatal(err)
	}
	var native string
	if err := db.QueryRow("SELECT lore_repository_id FROM repositories WHERE id=?", to.ID).Scan(&native); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	localReader := filepath.Join(home, "scheduled-source-branch")
	mirrorCLI(t, binary, home, readHome, src.ca, "clone", fromURL, localReader)
	localBranch := mirrorField(t, mirrorCLI(t, binary, localReader, readHome, src.ca, "--remote", "branch", "info", "main"), "branchInfo", "id")
	scratch := filepath.Join(src.root, "mirror-scratch")
	if err := os.Mkdir(scratch, 0700); err != nil {
		t.Fatal(err)
	}
	secret := filepath.Join(src.root, "mounted-remote-token")
	mirrorWrite(t, secret, []byte(auth.Token))
	manifestPath := filepath.Join(src.root, "approved-peers.toml")
	mirrorWrite(t, manifestPath, []byte(fmt.Sprintf(`workspace_root = %q
[[peers]]
id = "fixture-target"
label = "Disposable Lore destination"
kind = "lore"
repository_id = %q
url = %q
allowed_origin = %q
branch = %q
native_id = %q
secret_file = %q
ca_file = %q
`, scratch, from.ID, dst.loreURL, dst.loreURL, targetBranch, native, secret, dst.ca)))
	// Keep both independent repository stores and use a real config edit
	// and restart, exactly like an operator enabling the service.
	src.stop()
	path := filepath.Join(src.root, "sourcelab.toml")
	conf, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	old := []byte("peer_manifest = \"\"")
	if !bytes.Contains(conf, old) {
		old = []byte("peer_manifest = ''")
	}
	if !bytes.Contains(conf, old) {
		t.Fatal("mirror manifest setting was not generated at startup")
	}
	conf = bytes.Replace(conf, old, fmt.Appendf(nil, "peer_manifest = %q", manifestPath), 1)
	mirrorWrite(t, path, conf)
	_ = startMirrorProcess(t, src.root, src.webURL, path)
	mirrorsPath := "/api/v1/repos/" + from.ID + "/mirrors"
	code, raw = src.owner.request(t, http.MethodPost, mirrorsPath, map[string]any{
		"local_branch": localBranch, "peer_ref": "fixture-target", "direction": "push", "interval_minutes": 60, "enabled": true, "overwrite": false,
	})
	var job struct{ ID string }
	if code != http.StatusCreated || json.Unmarshal(raw, &job) != nil || job.ID == "" {
		t.Fatalf("configure live mirror: HTTP %d (%s)", code, raw)
	}
	type status struct {
		ID, Status string
		ReviewID   string `json:"review_id"`
		Running    bool
		LastRun    int64 `json:"last_run"`
		NextDue    int64 `json:"next_due"`
	}
	wait := func(want string, after int64) status {
		t.Helper()
		until := time.Now().Add(25 * time.Second)
		var last status
		for time.Now().Before(until) {
			code, raw := src.owner.request(t, http.MethodGet, mirrorsPath, nil)
			var list struct{ Mirrors []status }
			if code != http.StatusOK || json.Unmarshal(raw, &list) != nil || len(list.Mirrors) != 1 {
				t.Fatalf("read live mirror: %d %s", code, raw)
			}
			last = list.Mirrors[0]
			if !last.Running && last.LastRun >= after && last.LastRun > 0 && last.NextDue > time.Now().Unix() && last.Status == want {
				return last
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatalf("live mirror never reached %s (last %+v)", want, last)
		return status{}
	}
	mirrorPath := mirrorsPath + "/" + job.ID
	previous := wait("destination_changed", 0) // divergence, default denies overwrite
	patch := func(data map[string]any) {
		t.Helper()
		if code, raw := src.owner.request(t, http.MethodPatch, mirrorPath, data); code != http.StatusOK {
			t.Fatalf("edit live mirror: %d %s", code, raw)
		}
	}
	patch(map[string]any{"overwrite": true})
	previous = wait("synced", previous.LastRun)
	t.Log("live scoped Lore push verified by worker")
	targetCheckout := filepath.Join(home, "verified-live-destination")
	mirrorCLI(t, binary, home, dstOwnerHome, dst.ca, "clone", toURL, targetCheckout)
	if actual, err := os.ReadFile(filepath.Join(targetCheckout, "payload.dat")); err != nil || !bytes.Equal(actual, []byte("native\x00binary snapshot\xff")) {
		t.Fatal("live Lore push did not preserve pinned bytes")
	}
	mirrorWrite(t, filepath.Join(targetCheckout, "reverse.txt"), []byte("reverse direction"))
	mirrorCLI(t, binary, targetCheckout, dstOwnerHome, dst.ca, "stage", "reverse.txt")
	mirrorCLI(t, binary, targetCheckout, dstOwnerHome, dst.ca, "commit", "Independent destination edit")
	mirrorCLI(t, binary, targetCheckout, dstOwnerHome, dst.ca, "push")
	patch(map[string]any{"overwrite": false, "direction": "two_way"})
	_ = wait("synced", previous.LastRun)
	t.Log("live scoped Lore pull verified by worker")
	pulled := filepath.Join(home, "verified-live-source")
	freshReader := filepath.Join(home, "verified-post-restart-reader")
	mirrorLogin(t, binary, home, freshReader, src.ca, src.webURL, fromURL, src.scoped(t, from, ""))
	mirrorCLI(t, binary, home, freshReader, src.ca, "clone", fromURL, pulled)
	if actual, err := os.ReadFile(filepath.Join(pulled, "reverse.txt")); err != nil || string(actual) != "reverse direction" {
		t.Fatal("live Lore sync did not apply destination changes back to SourceLab")
	}
	t.Log("confirmed running SourceLab worker, no-default-overwrite, and authenticated two-way Lore transfer")
	if os.Getenv("SOURCELAB_TEST_MIRROR_OUTAGE") == "1" {
		runLiveLoreMirrorOutage(t, binary, src, dst, fromURL, toURL, mirrorsPath, job.ID, home, dstOwnerHome, targetCheckout)
	}
}
