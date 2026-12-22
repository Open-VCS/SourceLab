package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	appconfig "github.com/Open-VCS/SourceLab/config"
	"github.com/Open-VCS/SourceLab/internal/store"
	"github.com/Open-VCS/SourceLab/internal/testfixture/gitlfspeer"
	"github.com/Open-VCS/SourceLab/internal/websession"
)

type restoreDrillSite struct {
	root, db, workspaces, lore, key, config, webURL, loreURL string
	packageCA                                                string // only the disposable HTTPS object store, never an ambient trust setting
}

type restoreDrillLore struct {
	cli, server, version string
}

func (tools restoreDrillLore) verify(t *testing.T, role string) {
	t.Helper()
	home := t.TempDir()
	for _, bin := range []struct{ name, path string }{{"lore", tools.cli}, {"loreserver", tools.server}} {
		if !filepath.IsAbs(bin.path) || tools.version == "" {
			t.Fatalf("%s drill requires absolute CLI/server paths and an exact Lore release", role)
		}
		cmd := exec.CommandContext(t.Context(), bin.path, "--version")
		cmd.Dir, cmd.Env = home, restoreDrillEnv(home, home)
		raw, err := cmd.Output()
		fields := strings.Fields(string(raw))
		if err != nil || len(fields) != 2 || fields[0] != bin.name {
			t.Fatalf("%s drill requires the official %s %s executable: %v", role, bin.name, tools.version, err)
		}
		version, _, _ := strings.Cut(fields[1], "+")
		if version != tools.version {
			t.Fatalf("%s drill requires official %s %s, got %s", role, bin.name, tools.version, version)
		}
	}
}

// newRestoreDrillSite keeps the shared single-release fixture contract.
func newRestoreDrillSite(t *testing.T, cli, server string, web, lore, health int) restoreDrillSite {
	t.Helper()
	return newRestoreDrillSiteWithLore(t, restoreDrillLore{cli: cli, server: server, version: appconfig.LoreVersion()}, web, lore, health)
}

// newRestoreDrillSiteWithLore also supports constructing the historical side
// of the restore drill with its own earlier pinned CLI and server.
func newRestoreDrillSiteWithLore(t *testing.T, tools restoreDrillLore, web, lore, health int) restoreDrillSite {
	t.Helper()
	root := t.TempDir()
	site := restoreDrillSite{
		root: root, db: filepath.Join(root, "sourcelab.db"), workspaces: filepath.Join(root, "workspaces"),
		lore: filepath.Join(root, "lore"), key: filepath.Join(root, "signing-key.pem"), config: filepath.Join(root, "sourcelab.toml"),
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
`, web, site.webURL, "sqlite://"+site.db, site.workspaces, tools.cli, tools.server, site.lore,
		tools.version, site.loreURL, lore, health, root, site.key)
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
		"AWS_EC2_METADATA_DISABLED=true",
	}
}

func (site restoreDrillSite) env() []string {
	env := append(restoreDrillEnv(site.root, filepath.Join(site.root, "home")), "SOURCELAB_CONFIG_FILE="+site.config)
	if site.packageCA != "" {
		env = append(env, "SSL_CERT_FILE="+site.packageCA)
	}
	return env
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
				t.Errorf("disposable SourceLab shutdown was not clean: %v", stopped)
			}
		case <-time.After(60 * time.Second):
			_ = child.Process.Kill()
			<-done
			t.Error("disposable SourceLab did not finish graceful shutdown")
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
		t.Fatalf("disposable SourceLab %s failed: %v\n%s", args[0], err, out)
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

func TestOfflineSourceLabUpgradeRestoreDrill(t *testing.T) {
	old, updated := os.Getenv("SOURCELAB_DRILL_OLD"), os.Getenv("SOURCELAB_DRILL_NEW")
	if old == "" && updated == "" {
		t.Skip("run scripts/test-source-restore-drill.sh to supply real old and new SourceLab binaries")
	}
	for _, executable := range []string{old, updated} {
		if !filepath.IsAbs(executable) {
			t.Fatal("drill expects absolute paths to both SourceLab binaries")
		}
	}
	if old == updated {
		t.Fatal("drill requires distinct baseline and updated binaries")
	}
	currentLore := restoreDrillLore{os.Getenv("SOURCELAB_TEST_LORE"), os.Getenv("SOURCELAB_TEST_LORESERVER"), appconfig.LoreVersion()}
	baselineLore := restoreDrillLore{os.Getenv("SOURCELAB_DRILL_BASELINE_LORE"), os.Getenv("SOURCELAB_DRILL_BASELINE_LORESERVER"), os.Getenv("SOURCELAB_DRILL_BASELINE_LORE_VERSION")}
	if baselineLore.version == "" {
		baselineLore.version = currentLore.version
	}
	if baselineLore.version == currentLore.version && baselineLore.cli == "" && baselineLore.server == "" {
		baselineLore = currentLore
	}
	baselineLore.verify(t, "baseline")
	currentLore.verify(t, "current")
	web, lore, health := freePort(t), freePort(t), freePort(t)
	for lore == web {
		lore = freePort(t)
	}
	for health == web || health == lore {
		health = freePort(t)
	}
	source := newRestoreDrillSiteWithLore(t, baselineLore, web, lore, health)
	recovered := newRestoreDrillSiteWithLore(t, currentLore, web, lore, health)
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
	pin := seed(pinPayload)
	sourceBranch, targetBranch := drillReviewBranches(t, owner, repoPath, pin)
	head := seed(headPayload)
	if pin == head {
		t.Fatal("historical revision is not different from current head")
	}
	token := owner.createManagedToken(t, "disposable pre-upgrade Lore reader")
	session, csrf := owner.cookie("sourcelab_session"), owner.cookie("sourcelab_csrf")
	status, _ = outsider.request(t, http.MethodGet, repoPath, nil)
	if status != http.StatusNotFound {
		t.Fatalf("baseline private repository is visible to nonmember, status=%d", status)
	}
	canaries := seedRecoveryCanaries(t, owner, repo, sourceBranch, targetBranch, pin, head)
	lastAck := time.Now() // final acknowledged fixture write is the immutable package
	canaries.verify(t, owner, outsider, repo, ownerID)
	outage := time.Now()
	stopSource() // archive both Lore stores only after supervised native shutdown
	if t.Failed() {
		t.Fatal("will not archive an unquiesced instance")
	}
	drillSessionStored(t, source.db, ownerID, session, csrf)
	archive := filepath.Join(t.TempDir(), "source-backup.tar.gz")
	source.run(t, old, "backup", archive, "--compression-level", "fast")
	rollbackDigest := drillArchiveDigest(t, archive)
	// Never load a peer from an external manifest or a previous backup. This
	// peer, its CA and its secret are generated here for this test only.
	peer := gitlfspeer.Start(t)
	configureSQLiteDrillPeer(t, recovered, repo.ID, peer)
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
	fresh.csrf = fresh.cookie("sourcelab_csrf")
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

	canaries.verify(t, fresh, outsider, repo, ownerID)

	local, home := t.TempDir(), t.TempDir()
	remote := recovered.loreURL + "/" + repo.Native
	if out, err := recovered.native(t, currentLore.cli, local, home, token, "auth", "login", remote, "--token-type", "lore", "--auth-url", recovered.webURL, "--no-browser"); err != nil {
		t.Fatalf("existing native credential no longer works: %v\n%s", err, out)
	}
	clone := filepath.Join(local, "historical")
	native := func(dir string, args ...string) string {
		t.Helper()
		out, err := recovered.native(t, currentLore.cli, dir, home, "", args...)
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
	if out, err := recovered.native(t, currentLore.cli, local, otherHome, otherToken, "auth", "login", remote, "--token-type", "lore", "--auth-url", recovered.webURL, "--no-browser"); err != nil {
		if !drillNativeDenied(out) {
			t.Fatalf("nonmember failed to authenticate for an unexpected reason: %v\n%s", err, out)
		}
	} else if out, err := recovered.native(t, currentLore.cli, local, otherHome, "", "clone", remote, filepath.Join(local, "denied"), "--revision", pin); err == nil ||
		!drillNativeDenied(out) {
		t.Fatalf("restored native private access was not denied: %v\n%s", err, out)
	}
	// The current official CLI must be able to append to the restored Lore
	// store using the pre-upgrade write token, not merely read cached data.
	live := filepath.Join(local, "upgraded-writer")
	native(local, "clone", remote, live)
	if got := mirrorField(t, native(live, "--offline", "history", "--oneline", "1"), "revisionHistoryEntry", "revision"); got != head {
		t.Fatalf("default clone began at %s, not the preserved head %s", got, head)
	}
	if content, err := os.ReadFile(filepath.Join(live, "payload.dat")); err != nil || !bytes.Equal(content, headPayload) {
		t.Fatal("the latest pre-upgrade Lore content was not recovered")
	}
	nextPayload := []byte("appended after the Lore upgrade\x00\xfe")
	mirrorWrite(t, filepath.Join(live, "payload.dat"), nextPayload)
	mirrorWrite(t, filepath.Join(live, ".sourcelab-ci.yml"), []byte("version: 2\nstages: [build]\njobs:\n  - {name: Build, stage: build, steps: [[echo, verified-pinned-build]]}\n"))
	mirrorWrite(t, filepath.Join(live, ".gitattributes"), []byte("payload.dat filter=lfs diff=lfs merge=lfs -text\n"))
	native(live, "stage", "payload.dat", ".sourcelab-ci.yml", ".gitattributes")
	native(live, "commit", "Write after upgrading official Lore")
	native(live, "push")
	next := mirrorField(t, native(live, "--offline", "history", "--oneline", "1"), "revisionHistoryEntry", "revision")
	if len(next) != 64 || next == head || next == pin {
		t.Fatalf("upgraded Lore did not create a distinct revision: %s", next)
	}
	readBack := func(revision, checkout string, expected []byte) {
		t.Helper()
		destination := filepath.Join(local, checkout)
		native(local, "clone", remote, destination, "--revision", revision)
		got := mirrorField(t, native(destination, "--offline", "history", "--oneline", "1"), "revisionHistoryEntry", "revision")
		if data, err := os.ReadFile(filepath.Join(destination, "payload.dat")); got != revision || err != nil || !bytes.Equal(data, expected) {
			t.Fatalf("restored server did not retain exact revision and bytes for %s after its first write", revision)
		}
	}
	readBack(next, "checked-new-revision", nextPayload)
	readBack(head, "checked-old-head", headPayload)
	readBack(pin, "checked-old-pin", pinPayload)
	t.Logf("SQLite restore canaries: issue, PR, issue comment and package recovered; package SHA-256 %x; 4/4 acknowledged application records recovered; last fixture acknowledgement to quiesce %s; shutdown to verified read/write reopening %s", sha256.Sum256(canaries.payload), outage.Sub(lastAck), time.Since(outage))
	// The original application predates hosted CI. Create a real attachment
	// in the upgraded release, and prove it with a second, current-format
	// offline backup restored into a *third* installation.
	const artifact = "restored pipeline attachment\x00\xff"
	artifactPath, job := drillArtifactPublish(t, fresh, repoPath, sourceBranch, drillArtifactRegister(t, fresh, repoPath, "disposable artifact publisher"), artifact, next)
	checkArtifact := func() {
		t.Helper()
		status, body := fresh.request(t, http.MethodGet, artifactPath, nil)
		if status != http.StatusOK || string(body) != artifact {
			t.Fatalf("restored job %s returned HTTP %d or different artifact bytes", job, status)
		}
		drillJSON(t, newSessionClient(t, recovered.webURL), http.MethodGet, artifactPath, nil, nil, http.StatusUnauthorized)
	}
	checkArtifact()
	mirrorPath := repoPath + "/mirrors"
	var mapping struct{ ID string }
	mirrorStatus, createData := fresh.request(t, http.MethodPost, mirrorPath, map[string]any{"peer_ref": "restore-peer", "local_branch": sourceBranch, "direction": "push", "interval_minutes": 60, "enabled": true})
	if mirrorStatus != http.StatusCreated || json.Unmarshal(createData, &mapping) != nil {
		t.Fatalf("configure disposable mirror: HTTP %d %s", mirrorStatus, createData)
	}
	if mapping.ID == "" {
		t.Fatal("no mirror mapping ID")
	}
	verifySQLiteMirror(t, fresh, mirrorPath, mapping.ID, peer, nextPayload)
	stopRecovered()
	if t.Failed() {
		t.Fatal("recovered service did not shut down cleanly")
	}
	currentArchive := filepath.Join(t.TempDir(), "current-backup.tar.gz")
	recovered.run(t, updated, "backup", currentArchive, "--compression-level", "fast")
	currentDigest := drillArchiveDigest(t, currentArchive)
	third := newRestoreDrillSiteWithLore(t, currentLore, web, lore, health)
	configureSQLiteDrillPeer(t, third, repo.ID, peer)
	third.run(t, updated, "verify", currentArchive)
	third.run(t, updated, "restore", currentArchive, "--confirm")
	mirrorWrite(t, third.key, key)
	third.run(t, updated, "migrate")
	stopThird := third.start(t, updated)
	checkArtifact()
	canaries.verify(t, fresh, outsider, repo, ownerID)
	// An already-populated Git peer is not enough evidence. The restored
	// mapping must send a never-before-seen object, using fresh scratch.
	mirrored := []byte("new LFS object from the restored mapping\x00\xfe")
	mirrorWrite(t, filepath.Join(live, "payload.dat"), mirrored)
	native(live, "stage", "payload.dat")
	native(live, "commit", "Exercise the restored Git/LFS mapping")
	native(live, "push")
	drillJSON(t, fresh, http.MethodPost, mirrorPath+"/"+mapping.ID+"/run", nil, nil, http.StatusAccepted)
	verifySQLiteMirror(t, fresh, mirrorPath, mapping.ID, peer, mirrored)
	t.Logf("SQLite restored Git mirror: original mapping published a new Git LFS object, verified pointer and exact bytes SHA-256 %x", sha256.Sum256(mirrored))
	stopThird()
	if drillArchiveDigest(t, currentArchive) != currentDigest {
		t.Fatal("second recovery changed its source archive")
	}
	t.Logf("SQLite current-format recovery: verified private pinned CI artifact SHA-256 %x; unchanged archive SHA-256 %x", sha256.Sum256([]byte(artifact)), currentDigest)
	// Roll back by restoring the untouched old archive, not by running
	// an old executable across a migrated database or native data store.
	rollback := newRestoreDrillSiteWithLore(t, baselineLore, web, lore, health)
	rollback.run(t, old, "verify", archive)
	rollback.run(t, old, "restore", archive, "--confirm")
	mirrorWrite(t, rollback.key, key)
	stopRollback := rollback.start(t, old)
	canaries.verify(t, owner, outsider, repo, ownerID)
	rollbackHome := t.TempDir()
	if out, err := rollback.native(t, baselineLore.cli, local, rollbackHome, token, "auth", "login", remote, "--token-type", "lore", "--auth-url", rollback.webURL, "--no-browser"); err != nil {
		t.Fatalf("rollback native login: %v: %s", err, out)
	}
	rollbackClone := filepath.Join(local, "rollback-head")
	if out, err := rollback.native(t, baselineLore.cli, local, rollbackHome, "", "clone", remote, rollbackClone); err != nil {
		t.Fatalf("rollback native clone: %v: %s", err, out)
	}
	history, err := rollback.native(t, baselineLore.cli, rollbackClone, rollbackHome, "", "--offline", "history", "--oneline", "1")
	if err != nil || mirrorField(t, history, "revisionHistoryEntry", "revision") != head {
		t.Fatal("rollback clone did not return the pre-upgrade head")
	}
	if got, err := os.ReadFile(filepath.Join(rollbackClone, "payload.dat")); err != nil || !bytes.Equal(got, headPayload) {
		t.Fatal("rollback clone did not return the original bytes")
	}
	stopRollback()
	drillSessionStored(t, rollback.db, ownerID, session, csrf)
	t.Log("verified clean rollback using the historical binary, original archive, original issue/review/package and native head")
	drillSessionStored(t, source.db, ownerID, session, csrf)
	if drillArchiveDigest(t, archive) != rollbackDigest {
		t.Fatal("recovery changed the original offline archive needed for rollback")
	}
	t.Logf("verified account, project, private web and native authorization, pre-upgrade cookies and native credential; historical pin %s and separately preserved head %s; recovered SHA-256 %x; upgraded revision %s; unchanged rollback archive SHA-256 %x", pin, head, sha256.Sum256(materialized), next, rollbackDigest)
}

func drillArchiveDigest(t *testing.T, path string) [sha256.Size]byte {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		t.Fatal(err)
	}
	var sum [sha256.Size]byte
	copy(sum[:], h.Sum(nil))
	return sum
}
