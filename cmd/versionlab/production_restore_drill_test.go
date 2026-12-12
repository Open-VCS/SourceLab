package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	appconfig "github.com/Open-VCS/VersionLab/config"
	"github.com/Open-VCS/VersionLab/internal/store"
	"github.com/Open-VCS/VersionLab/internal/websession"
)

type restoreDrillSite struct {
	root, db, workspaces, lore, key, config, webURL, loreURL string
}

func newRestoreDrillSite(t *testing.T, cli, server string, web, lore, health int) restoreDrillSite {
	t.Helper()
	root := t.TempDir()
	site := restoreDrillSite{
		root: root, db: filepath.Join(root, "versionlab.db"), workspaces: filepath.Join(root, "workspaces"),
		lore: filepath.Join(root, "lore"), key: filepath.Join(root, "signing-key.pem"), config: filepath.Join(root, "versionlab.toml"),
		webURL: fmt.Sprintf("http://localhost:%d", web), loreURL: fmt.Sprintf("lores://localhost:%d", lore),
	}
	config := fmt.Sprintf(`[server]
bind_address = "127.0.0.1:%d"
public_url = %q
[database]
url = %q
[repositories]
root = %q
[lore]
bind_host = "127.0.0.1"
cli_binary = %q
server_binary = %q
data_root = %q
expected_version = %q
public_url = %q
port = %d
health_port = %d
[security]
signing_key_directory = %q
signing_key_file = %q
[database_backups]
enabled = false
`, web, site.webURL, "sqlite://"+site.db, site.workspaces, cli, server, site.lore,
		appconfig.LoreVersion(), site.loreURL, lore, health, root, site.key)
	mirrorWrite(t, site.config, []byte(config))
	return site
}

func restoreDrillEnv(root, home string) []string {
	return []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + home,
		"XDG_CONFIG_HOME=" + filepath.Join(home, "config"),
		"XDG_DATA_HOME=" + filepath.Join(home, "data"),
		"XDG_CACHE_HOME=" + filepath.Join(home, "cache"),
		"TMPDIR=" + root,
		"NO_PROXY=localhost,127.0.0.1,::1",
	}
}

func (site restoreDrillSite) env() []string {
	return append(restoreDrillEnv(site.root, filepath.Join(site.root, "home")), "VERSIONLAB_CONFIG_FILE="+site.config, "SOURCELAB_CONFIG_FILE="+site.config)
}

func (site restoreDrillSite) start(t *testing.T, binary string) func() {
	t.Helper()
	child := exec.Command(binary, "serve")
	child.Dir, child.Env = site.root, site.env()
	logs := &lockedBuffer{}
	child.Stdout, child.Stderr = logs, logs
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	var stopped error
	done := make(chan struct{})
	go func() {
		stopped = child.Wait()
		close(done)
	}()
	stop := sync.OnceFunc(func() {
		_ = child.Process.Signal(os.Interrupt)
		select {
		case <-done:
			if stopped != nil {
				t.Errorf("disposable VersionLab shutdown was not clean: %v", stopped)
			}
		case <-time.After(60 * time.Second):
			_ = child.Process.Kill()
			<-done
			t.Error("disposable VersionLab did not finish graceful shutdown")
		}
	})
	t.Cleanup(stop)
	e2eWaitReady(t, site.webURL+"/ready", done, &stopped, logs)
	return stop
}

func (site restoreDrillSite) run(t *testing.T, binary string, args ...string) string {
	t.Helper()
	child := exec.CommandContext(t.Context(), binary, args...)
	child.Dir, child.Env = site.root, site.env()
	out, err := child.CombinedOutput()
	if err != nil {
		t.Fatalf("disposable VersionLab %s failed: %v\n%s", args[0], err, out)
	}
	return string(out)
}

func (site restoreDrillSite) native(t *testing.T, cli, dir, home, token string, args ...string) (string, error) {
	t.Helper()
	child := exec.CommandContext(t.Context(), cli, append([]string{"--json", "--non-interactive"}, args...)...)
	child.Dir = dir
	child.Env = append(restoreDrillEnv(site.root, home), "SSL_CERT_FILE="+filepath.Join(site.lore, "tls", "ca.crt"))
	if token != "" {
		child.Env = append(child.Env, "LORE_TOKEN="+token)
	}
	out, err := child.CombinedOutput()
	result := string(out)
	if token != "" {
		result = strings.ReplaceAll(result, token, "[redacted]")
	}
	return result, err
}

func drillJSON(t *testing.T, client *sessionClient, method, path string, input, output any, want int) {
	t.Helper()
	status, body := client.request(t, method, path, input)
	if status != want || output != nil && json.Unmarshal(body, output) != nil {
		t.Fatalf("disposable %s %s returned %d (wanted %d), or invalid JSON", method, path, status, want)
	}
}

func drillSessionStored(t *testing.T, path, owner, session, csrf string) {
	t.Helper()
	db, err := store.Open(t.Context(), "sqlite://"+path+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var matched int
	if err := db.QueryRowContext(t.Context(), "SELECT COUNT(*) FROM sessions WHERE user_id=? AND session_token=? AND csrf_token=?", owner, session, csrf).Scan(&matched); err != nil || matched != 1 {
		t.Fatalf("expected one session row with the correct storage representation, count=%d err=%v", matched, err)
	}
}

func drillNativeDenied(output string) bool {
	if loreAuthorizationDenied(output) {
		return true
	}
	// Stock Lore hides an unrelated private repository behind Not found.
	// Use the completed native command status, not a log substring.
	for _, line := range strings.Split(output, "\n") {
		var terminal struct {
			Tag  string `json:"tagName"`
			Data struct {
				Status int
				Error  struct{ Message string }
			}
		}
		if json.Unmarshal([]byte(line), &terminal) == nil && terminal.Tag == "complete" &&
			terminal.Data.Status != 0 && terminal.Data.Error.Message == "Not found" {
			return true
		}
	}
	return false
}

func TestOfflineVersionLabUpgradeRestoreDrill(t *testing.T) {
	old, updated := os.Getenv("VERSIONLAB_DRILL_OLD"), os.Getenv("VERSIONLAB_DRILL_NEW")
	if old == "" && updated == "" {
		t.Skip("run scripts/test-source-restore-drill.sh to supply real old and new VersionLab binaries")
	}
	cli, loreServer := os.Getenv("VERSIONLAB_TEST_LORE"), os.Getenv("VERSIONLAB_TEST_LORESERVER")
	for _, executable := range []string{old, updated, cli, loreServer} {
		if !filepath.IsAbs(executable) {
			t.Fatal("drill expects absolute paths to both VersionLab binaries and the stock Lore tools")
		}
	}
	if old == updated {
		t.Fatal("drill requires distinct baseline and updated binaries")
	}
	for _, binary := range []string{cli, loreServer} {
		raw, err := exec.CommandContext(t.Context(), binary, "--version").CombinedOutput()
		if err != nil || !strings.Contains(string(raw), " "+appconfig.LoreVersion()) {
			t.Fatal("drill needs the official Lore release pinned in config/lore.version")
		}
	}
	web, lore, health := freePort(t), freePort(t), freePort(t)
	for lore == web {
		lore = freePort(t)
	}
	for health == web || health == lore {
		health = freePort(t)
	}
	source := newRestoreDrillSite(t, cli, loreServer, web, lore, health)
	recovered := newRestoreDrillSite(t, cli, loreServer, web, lore, health)
	stopSource := source.start(t, old)
	owner := newSessionClient(t, source.webURL)
	owner.http.Timeout = 30 * time.Second
	ownerID := owner.register(t, "drillowner", "drillowner@example.test", "disposable-strong-password")
	outsider := newSessionClient(t, source.webURL)
	outsider.http.Timeout = 30 * time.Second
	outsider.register(t, "drilloutsider", "drilloutsider@example.test", "disposable-different-password")
	var team, project struct{ ID string }
	const currentTeamAPI = "/api/v1/teams"
	baselineTeamAPI := currentTeamAPI
	teamInput := map[string]string{"name": "Recovery drill", "slug": "recovery-drill"}
	status, data := owner.request(t, http.MethodPost, baselineTeamAPI, teamInput)
	if status == http.StatusMethodNotAllowed {
		// The default historical build predates the public Teams rename.
		// Use its API only to seed the baseline; verify the restored data
		// through the current API below.
		baselineTeamAPI = "/api/v1/organisations"
		status, data = owner.request(t, http.MethodPost, baselineTeamAPI, teamInput)
	}
	if status != http.StatusCreated || json.Unmarshal(data, &team) != nil || team.ID == "" {
		t.Fatalf("disposable POST %s returned %d or invalid team JSON", baselineTeamAPI, status)
	}
	drillJSON(t, owner, http.MethodPost, baselineTeamAPI+"/"+team.ID+"/projects", map[string]string{"name": "Saved project", "slug": "saved-project"}, &project, http.StatusCreated)
	var repo mirrorRepo
	drillJSON(t, owner, http.MethodPost, "/api/v1/projects/"+project.ID+"/repos", map[string]string{"slug": "saved-repository", "visibility": "private"}, &repo, http.StatusCreated)
	repoPath := "/api/v1/repos/" + repo.ID
	pinPayload := []byte("archived Lore fixture\x00\xff at historical pin")
	headPayload := []byte("newer Lore content must not substitute for the archive pin")
	seed := func(payload []byte) string {
		t.Helper()
		workspace := workspaceFor(t, source.db, source.workspaces, repo.ID)
		mirrorWrite(t, filepath.Join(workspace, "payload.dat"), payload)
		var response struct{ Revision string }
		drillJSON(t, owner, http.MethodPost, repoPath+"/commit", map[string]any{"message": "Recovery drill fixture", "files": []string{"payload.dat"}}, &response, http.StatusOK)
		if len(response.Revision) != 64 {
			t.Fatal("source did not publish an exact Lore revision")
		}
		return response.Revision
	}
	pin, head := seed(pinPayload), seed(headPayload)
	if pin == head {
		t.Fatal("historical revision is not different from current head")
	}
	token := owner.createManagedToken(t, "disposable pre-upgrade Lore reader")
	session, csrf := owner.cookie("versionlab_session"), owner.cookie("versionlab_csrf")
	if session == "" {
		session, csrf = owner.cookie("sourcelab_session"), owner.cookie("sourcelab_csrf")
	}
	status, _ = outsider.request(t, http.MethodGet, repoPath, nil)
	if status != http.StatusNotFound {
		t.Fatalf("baseline private repository is visible to nonmember, status=%d", status)
	}
	stopSource() // archive both Lore stores only after supervised native shutdown
	if t.Failed() {
		t.Fatal("will not archive an unquiesced instance")
	}
	drillSessionStored(t, source.db, ownerID, session, csrf)
	archive := filepath.Join(t.TempDir(), "source-backup.tar.gz")
	source.run(t, old, "backup", archive, "--compression-level", "fast")
	recovered.run(t, updated, "verify", archive)
	recovered.run(t, updated, "restore", archive, "--dry-run")
	for _, path := range []string{recovered.db, recovered.workspaces, recovered.lore, recovered.key} {
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Fatalf("dry run populated a new restore destination %q: %v", filepath.Base(path), err)
		}
	}
	recovered.run(t, updated, "restore", archive, "--confirm")
	if _, err := os.Lstat(recovered.key); !os.IsNotExist(err) {
		t.Fatal("full data archive unexpectedly restored a separately held signing key")
	}
	key, err := os.ReadFile(source.key)
	if err != nil {
		t.Fatal("disposable original signing key must be preserved separately")
	}
	mirrorWrite(t, recovered.key, key)
	recovered.run(t, updated, "migrate")
	drillSessionStored(t, recovered.db, ownerID, websession.IDDigest(session), websession.CSRFDigest(csrf))
	stopRecovered := recovered.start(t, updated)
	var me struct{ User struct{ ID string } }
	drillJSON(t, owner, http.MethodGet, "/api/v1/auth/me", nil, &me, http.StatusOK)
	if me.User.ID != ownerID {
		t.Fatal("original browser cookie did not identify the original account")
	}
	fresh := newSessionClient(t, recovered.webURL)
	fresh.http.Timeout = 30 * time.Second
	drillJSON(t, fresh, http.MethodPost, "/api/v1/auth/login",
		map[string]string{"email": "drillowner", "password": "disposable-strong-password"}, &me, http.StatusOK)
	if me.User.ID != ownerID {
		t.Fatal("password login did not identify the restored user")
	}
	var restored struct{ ID, Slug, Visibility string }
	drillJSON(t, fresh, http.MethodGet, repoPath, nil, &restored, http.StatusOK)
	if restored.ID != repo.ID || restored.Slug != "saved-repository" || restored.Visibility != "private" {
		t.Fatal("restored private repository metadata changed")
	}
	var restoredProject struct{ ID, Name string }
	drillJSON(t, owner, http.MethodGet, currentTeamAPI+"/"+team.ID+"/projects/"+project.ID, nil, &restoredProject, http.StatusOK)
	if restoredProject.ID != project.ID || restoredProject.Name != "Saved project" {
		t.Fatal("restored project metadata or membership changed")
	}
	drillJSON(t, outsider, http.MethodGet, repoPath, nil, nil, http.StatusNotFound)

	local, home := t.TempDir(), t.TempDir()
	remote := recovered.loreURL + "/" + repo.Native
	if out, err := recovered.native(t, cli, local, home, token, "auth", "login", remote, "--token-type", "lore", "--auth-url", recovered.webURL, "--no-browser"); err != nil {
		t.Fatalf("existing native credential no longer works: %v\n%s", err, out)
	}
	clone := filepath.Join(local, "historical")
	native := func(dir string, args ...string) string {
		t.Helper()
		out, err := recovered.native(t, cli, dir, home, "", args...)
		if err != nil {
			t.Fatalf("disposable native %s failed: %v\n%s", args[0], err, out)
		}
		return out
	}
	native(local, "clone", remote, clone, "--revision", pin)
	if got := mirrorField(t, native(clone, "--offline", "history", "--oneline", "1"), "revisionHistoryEntry", "revision"); got != pin {
		t.Fatalf("restored Lore clone returned %s instead of the requested %s", got, pin)
	}
	if got := mirrorField(t, native(clone, "--remote", "branch", "info", "main"), "branchInfo", "latestRemote"); got != head {
		t.Fatalf("restored Lore head %s != original %s", got, head)
	}
	materialized, err := os.ReadFile(filepath.Join(clone, "payload.dat"))
	if err != nil || !bytes.Equal(materialized, pinPayload) {
		t.Fatal("historical Lore bytes were not recovered from the restored store")
	}
	otherHome := t.TempDir()
	_, otherToken := outsider.createManagedTokenWithScopes(t, "disposable nonmember reader", "lore:read")
	if out, err := recovered.native(t, cli, local, otherHome, otherToken, "auth", "login", remote, "--token-type", "lore", "--auth-url", recovered.webURL, "--no-browser"); err != nil {
		if !drillNativeDenied(out) {
			t.Fatalf("nonmember failed to authenticate for an unexpected reason: %v\n%s", err, out)
		}
	} else if out, err := recovered.native(t, cli, local, otherHome, "", "clone", remote, filepath.Join(local, "denied"), "--revision", pin); err == nil ||
		!drillNativeDenied(out) {
		t.Fatalf("restored native private access was not denied: %v\n%s", err, out)
	}
	stopRecovered()
	if t.Failed() {
		t.Fatal("recovered service did not shut down cleanly")
	}
	drillSessionStored(t, source.db, ownerID, session, csrf)
	t.Logf("verified account, project, private web and native authorization, pre-upgrade cookies and native credential; historical pin %s and separately preserved head %s; recovered SHA-256 %x", pin, head, sha256.Sum256(materialized))
}
