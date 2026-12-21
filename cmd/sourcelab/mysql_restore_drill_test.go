//go:build linux

package main

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	appconfig "github.com/Open-VCS/SourceLab/config"
	"github.com/Open-VCS/SourceLab/internal/store"
	"github.com/pelletier/go-toml/v2"
)

// Only the local launcher knows the per-run credentials. Never take a general
// DSN, accept an existing schema, or let a target choose its own root paths.
func mysqlDrillURL(t *testing.T, engine, role string) string {
	t.Helper()
	nonce, secret := os.Getenv("SOURCELAB_DRILL_SQL_NONCE"), os.Getenv("SOURCELAB_DRILL_SQL_PASSWORD")
	if b, err := hex.DecodeString(nonce); err != nil || len(b) != 12 {
		t.Fatal("missing disposable SQL fixture identity")
	}
	if b, err := hex.DecodeString(secret); err != nil || len(b) != 24 {
		t.Fatal("missing disposable SQL fixture credential")
	}
	port, err := strconv.ParseUint(os.Getenv("SOURCELAB_DRILL_SQL_"+role+"_PORT"), 10, 16)
	if err != nil || port < 1024 {
		t.Fatal("expected an unprivileged loopback fixture port")
	}
	target := url.URL{Scheme: engine, User: url.UserPassword("drill_"+nonce[:12], secret),
		Host: fmt.Sprintf("127.0.0.1:%d", port), Path: "/drill_" + nonce, RawQuery: "timeout=5s"}
	return target.String()
}

func mysqlDrillSite(t *testing.T, tools restoreDrillLore, dsn string, web, lore, health int) restoreDrillSite {
	t.Helper()
	site := newRestoreDrillSiteWithLore(t, tools, web, lore, health)
	raw, err := os.ReadFile(site.config)
	if err != nil {
		t.Fatal(err)
	}
	var settings map[string]any
	if err := toml.Unmarshal(raw, &settings); err != nil {
		t.Fatal(err)
	}
	settings["database"] = map[string]any{"url": dsn}
	raw, err = toml.Marshal(settings)
	if err != nil {
		t.Fatal(err)
	}
	mirrorWrite(t, site.config, raw)
	return site
}

func mysqlDrillCheckDB(t *testing.T, dsn, engine, requiredGTID string, empty bool) {
	t.Helper()
	db, err := store.Open(t.Context(), dsn)
	if err != nil {
		t.Fatal(store.RedactDatabaseError(dsn, err))
	}
	defer db.Close()
	series := map[string]string{"mysql": "8.4", "mariadb": "11.8"}[engine]
	databaseMatrixAssertEngine(t, db, engine, store.DialectMySQL, series)
	if engine == "mysql" {
		var mode string
		if err := db.QueryRowContext(t.Context(), "SELECT @@GLOBAL.gtid_mode").Scan(&mode); err != nil || mode != requiredGTID {
			t.Fatalf("expected MySQL GTID %s; got %q: %v", requiredGTID, mode, err)
		}
	}
	if empty {
		var tables int
		if err := db.QueryRowContext(t.Context(), "SELECT COUNT(*) FROM information_schema.tables WHERE table_schema=DATABASE()").Scan(&tables); err != nil || tables != 0 {
			t.Fatalf("refusing nonempty SQL fixture: %d tables, error %v", tables, err)
		}
	}
}

// GTIDs describe a MySQL server's replication history, not SourceLab content.
func mysqlDrillGTIDs(t *testing.T, dsn string) (uuid, purged, executed string) {
	t.Helper()
	db, err := store.Open(t.Context(), dsn)
	if err != nil {
		t.Fatal(store.RedactDatabaseError(dsn, err))
	}
	defer db.Close()
	if err := db.QueryRowContext(t.Context(), "SELECT @@GLOBAL.server_uuid, @@GLOBAL.gtid_purged, @@GLOBAL.gtid_executed").Scan(&uuid, &purged, &executed); err != nil {
		t.Fatal(err)
	}
	return uuid, purged, executed
}

// Test public operator entry points on independent SQL and Lore storage. The
// launcher chooses the same-version or historical source; the target always
// runs the current application and the matching official CLI/server.
func TestOfflineMySQLFamilyNativeRestore(t *testing.T) {
	engine := os.Getenv("SOURCELAB_DRILL_SQL_ENGINE")
	if engine == "" {
		t.Skip("run scripts/test-source-mysql-recovery.sh mysql or mariadb")
	}
	if engine != "mysql" && engine != "mariadb" {
		t.Fatal("invalid external SQL recovery engine")
	}
	binary := os.Getenv("SOURCELAB_DRILL_NEW")
	if !filepath.IsAbs(binary) {
		t.Fatal("supply the freshly built SourceLab executable")
	}
	cli := os.Getenv("SOURCELAB_TEST_LORE")
	stock := restoreDrillLore{cli, os.Getenv("SOURCELAB_TEST_LORESERVER"), appconfig.LoreVersion()}
	stock.verify(t, "SQL recovery")
	sourceBinary, sourceLore, sourceGTID, teamAPI := binary, stock, "ON", "/api/v1/teams"
	if os.Getenv("SOURCELAB_DRILL_SQL_UPGRADE") == "1" {
		sourceBinary = os.Getenv("SOURCELAB_DRILL_OLD")
		sourceLore = restoreDrillLore{os.Getenv("SOURCELAB_DRILL_BASELINE_LORE"), os.Getenv("SOURCELAB_DRILL_BASELINE_LORESERVER"), os.Getenv("SOURCELAB_DRILL_BASELINE_LORE_VERSION")}
		if !filepath.IsAbs(sourceBinary) || sourceBinary == binary || sourceLore.version == stock.version || sourceLore.cli == stock.cli || sourceLore.server == stock.server {
			t.Fatal("historical drill requires distinct, pinned application and native binaries")
		}
		sourceLore.verify(t, "historical SQL source")
		// The old operator did not suppress server-wide GTIDs. Use the
		// historical CI topology, not extra global rights for the fixture.
		sourceGTID, teamAPI = "OFF", "/api/v1/organisations"
	}
	from, to := mysqlDrillURL(t, engine, "FROM"), mysqlDrillURL(t, engine, "TO")
	if from == to {
		t.Fatal("source and destination are not separate SQL servers")
	}
	mysqlDrillCheckDB(t, from, engine, sourceGTID, true)
	mysqlDrillCheckDB(t, to, engine, "ON", true)
	var sourceUUID, originalPurged string
	if engine == "mysql" {
		sourceUUID, _, _ = mysqlDrillGTIDs(t, from)
		var targetUUID string
		targetUUID, originalPurged, _ = mysqlDrillGTIDs(t, to)
		if sourceUUID == "" || sourceUUID == targetUUID {
			t.Fatal("expected distinct MySQL server UUIDs")
		}
	}
	web, lore, health := freePort(t), freePort(t), freePort(t)
	src, dst := mysqlDrillSite(t, sourceLore, from, web, lore, health), mysqlDrillSite(t, stock, to, web, lore, health)
	stop := src.start(t, sourceBinary)
	owner, outsider := newSessionClient(t, src.webURL), newSessionClient(t, src.webURL)
	owner.http.Timeout, outsider.http.Timeout = 30*time.Second, 30*time.Second
	ownerID := owner.register(t, "drillowner", "drillowner@example.test", "disposable-strong-password")
	outsiderID := outsider.register(t, "drillguest", "drillguest@example.test", "disposable-second-password")
	var team, project struct{ ID string }
	drillJSON(t, owner, http.MethodPost, teamAPI, map[string]string{"name": "SQL drill", "slug": "sql-drill"}, &team, http.StatusCreated)
	type member struct {
		ID     string `json:"id"`
		UserID string `json:"user_id"`
		Role   string `json:"role"`
	}
	var originalMembers []member
	drillJSON(t, owner, http.MethodGet, teamAPI+"/"+team.ID+"/members", nil, &originalMembers, http.StatusOK)
	if len(originalMembers) != 1 || originalMembers[0].ID == "" || originalMembers[0].UserID != ownerID || originalMembers[0].Role != "owner" {
		t.Fatal("missing original owner membership")
	}
	drillJSON(t, owner, http.MethodPost, teamAPI+"/"+team.ID+"/projects", map[string]string{"name": "SQL restore", "slug": "sql-restore"}, &project, http.StatusCreated)
	var repo mirrorRepo
	drillJSON(t, owner, http.MethodPost, "/api/v1/projects/"+project.ID+"/repos", map[string]string{"slug": "proof", "visibility": "private"}, &repo, http.StatusCreated)
	if repo.ID == "" || repo.Native == "" {
		t.Fatal("missing native repository identity")
	}
	path, remote := "/api/v1/repos/"+repo.ID, src.loreURL+"/"+repo.Native
	token := owner.createManagedToken(t, "disposable SQL restore token")
	native := func(site restoreDrillSite, dir, home, token string, args ...string) string {
		t.Helper()
		nativeCLI := stock.cli
		if site.root == src.root {
			nativeCLI = sourceLore.cli
		}
		out, err := site.native(t, nativeCLI, dir, home, token, args...)
		if err != nil {
			t.Fatalf("%s: %v\n%s", args[0], err, out)
		}
		return out
	}
	root, home := t.TempDir(), t.TempDir()
	login := func(site restoreDrillSite, home string) {
		t.Helper()
		native(site, root, home, token, "auth", "login", remote, "--token-type", "lore", "--auth-url", site.webURL, "--no-browser")
	}
	login(src, home)
	wc := filepath.Join(root, "source")
	native(src, root, home, "", "clone", remote, wc)
	commit := func(site restoreDrillSite, wc, home string, data []byte) string {
		t.Helper()
		mirrorWrite(t, filepath.Join(wc, "payload.bin"), data)
		native(site, wc, home, "", "stage", "payload.bin")
		native(site, wc, home, "", "commit", "SQL recovery canary")
		native(site, wc, home, "", "push")
		rev := mirrorField(t, native(site, wc, home, "", "--offline", "history", "--oneline", "1"), "revisionHistoryEntry", "revision")
		if b, err := hex.DecodeString(rev); err != nil || len(b) != 32 {
			t.Fatal("missing native revision ID")
		}
		return rev
	}
	oldBytes, headBytes := []byte("old\x00\xff"), []byte("head\x00\xfe")
	old, head := commit(src, wc, home, oldBytes), commit(src, wc, home, headBytes)
	if old == head {
		t.Fatal("canary revisions are identical")
	}
	drillJSON(t, outsider, http.MethodGet, path, nil, nil, http.StatusNotFound)
	outage := time.Now()
	stop()
	if t.Failed() {
		t.Fatal("source did not quiesce")
	}
	archive := filepath.Join(t.TempDir(), "source.tar.gz")
	src.run(t, sourceBinary, "backup", archive, "--compression-level", "fast")
	original := drillArchiveDigest(t, archive)
	dst.run(t, binary, "verify", archive)
	dst.run(t, binary, "restore", archive, "--dry-run")
	mysqlDrillCheckDB(t, to, engine, "ON", true)
	for _, path := range []string{dst.workspaces, dst.lore, dst.key} {
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Fatal("dry run populated the new destination")
		}
	}
	dst.run(t, binary, "restore", archive, "--confirm")
	if engine == "mysql" {
		_, purged, executed := mysqlDrillGTIDs(t, to)
		if purged != originalPurged || strings.Contains(strings.ToLower(executed), strings.ToLower(sourceUUID)+":") {
			t.Fatal("restoring one schema altered the target server's replication history")
		}
	}
	if _, err := os.Lstat(dst.key); !os.IsNotExist(err) {
		t.Fatal("separately held key unexpectedly installed")
	}
	key, err := os.ReadFile(src.key)
	if err != nil {
		t.Fatal(err)
	}
	mirrorWrite(t, dst.key, key)
	dst.run(t, binary, "migrate")
	stopRestored := dst.start(t, binary)
	fresh := newSessionClient(t, dst.webURL)
	fresh.http.Timeout = 30 * time.Second
	var me struct{ User struct{ ID string } }
	drillJSON(t, fresh, http.MethodPost, "/api/v1/auth/login", map[string]string{"email": "drillowner", "password": "disposable-strong-password"}, &me, http.StatusOK)
	if me.User.ID != ownerID {
		t.Fatal("restored user identity changed")
	}
	var meta struct{ ID, Visibility string }
	drillJSON(t, fresh, http.MethodGet, path, nil, &meta, http.StatusOK)
	if meta.ID != repo.ID || meta.Visibility != "private" {
		t.Fatal("lost private repository metadata")
	}
	var recoveredProject struct{ ID, Name string }
	drillJSON(t, fresh, http.MethodGet, "/api/v1/teams/"+team.ID+"/projects/"+project.ID, nil, &recoveredProject, http.StatusOK)
	if recoveredProject.ID != project.ID || recoveredProject.Name != "SQL restore" {
		t.Fatal("lost original team membership or project during recovery")
	}
	var restoredMembers []member
	drillJSON(t, fresh, http.MethodGet, "/api/v1/teams/"+team.ID+"/members", nil, &restoredMembers, http.StatusOK)
	if len(restoredMembers) != 1 || restoredMembers[0] != originalMembers[0] {
		t.Fatal("owner membership ID, role or identity changed")
	}
	// A guest can also get a 404. Prove this is the *signed-in* original
	// nonmember before counting the denial as a restored ACL assertion.
	outsider = newSessionClient(t, dst.webURL)
	outsider.http.Timeout = 30 * time.Second
	drillJSON(t, outsider, http.MethodPost, "/api/v1/auth/login", map[string]string{"email": "drillguest", "password": "disposable-second-password"}, nil, http.StatusOK)
	// Same cookie-to-header flow as the web client; keep server-side CSRF
	// protection enabled when this fresh session later creates its Lore token.
	outsider.csrf = outsider.cookie("sourcelab_csrf")
	if outsider.csrf == "" {
		t.Fatal("freshly signed-in outsider did not receive a CSRF cookie")
	}
	drillJSON(t, outsider, http.MethodGet, "/api/v1/auth/me", nil, &me, http.StatusOK)
	if me.User.ID != outsiderID {
		t.Fatal("restored nonmember is not signed in as the original user")
	}
	drillJSON(t, outsider, http.MethodGet, path, nil, nil, http.StatusNotFound)
	viewerHome := t.TempDir()
	login(dst, viewerHome) // pre-backup token in a brand-new credential home
	check := func(rev, dest string, expected []byte) {
		t.Helper()
		native(dst, root, viewerHome, "", "clone", remote, dest, "--revision", rev)
		if got := mirrorField(t, native(dst, dest, viewerHome, "", "--offline", "history", "--oneline", "1"), "revisionHistoryEntry", "revision"); got != rev {
			t.Fatal("wrong native revision")
		}
		if got, err := os.ReadFile(filepath.Join(dest, "payload.bin")); err != nil || !bytes.Equal(got, expected) {
			t.Fatal("wrong native bytes")
		}
	}
	check(old, filepath.Join(root, "restored-old"), oldBytes)
	live := filepath.Join(root, "restored-head")
	native(dst, root, viewerHome, "", "clone", remote, live)
	if got := mirrorField(t, native(dst, live, viewerHome, "", "--offline", "history", "--oneline", "1"), "revisionHistoryEntry", "revision"); got != head {
		t.Fatal("default clone did not recover latest acknowledged revision")
	}
	if b, e := os.ReadFile(filepath.Join(live, "payload.bin")); e != nil || !bytes.Equal(b, headBytes) {
		t.Fatal("default clone did not recover latest bytes")
	}
	after := []byte("after\x00\xfd")
	newHead := commit(dst, live, viewerHome, after)
	if newHead == old || newHead == head {
		t.Fatal("post-restore write did not advance branch")
	}
	check(newHead, filepath.Join(root, "restored-new"), after)
	otherHome := t.TempDir()
	_, otherToken := outsider.createManagedTokenWithScopes(t, "disposable denied token", "lore:read")
	output, err := dst.native(t, cli, root, otherHome, otherToken, "auth", "login", remote, "--token-type", "lore", "--auth-url", dst.webURL, "--no-browser")
	if err == nil {
		output, err = dst.native(t, cli, root, otherHome, "", "clone", remote, filepath.Join(root, "denied"), "--revision", head)
	}
	if err == nil || !drillNativeDenied(output) {
		t.Fatalf("expected explicit native private-repo denial: %v, %s", err, strings.TrimSpace(output))
	}
	stopRestored()
	if t.Failed() || drillArchiveDigest(t, archive) != original {
		t.Fatal("failed shutdown or original archive changed")
	}
	t.Logf("%s Lore %s → %s: restored private web and native ACL, acknowledged pin %s and head %s; post-restore revision %s, unchanged archive %x; outage through verification %s (fixture only)", engine, sourceLore.version, stock.version, old, head, newHead, original, time.Since(outage))
}
