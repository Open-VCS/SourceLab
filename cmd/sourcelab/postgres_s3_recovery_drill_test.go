//go:build linux

package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	appconfig "github.com/Open-VCS/SourceLab/config"
	"github.com/Open-VCS/SourceLab/internal/packageblob"
	"github.com/Open-VCS/SourceLab/internal/store"
	"github.com/Open-VCS/SourceLab/internal/testfixture"
)

func configureForgeDrill(t *testing.T, site restoreDrillSite, dsn, bucket, ca string) (restoreDrillSite, *packageblob.S3Store) {
	t.Helper()
	site.packageCA = ca
	cfg := testfixture.S3(t, bucket)
	remote, err := packageblob.NewS3(cfg)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(site.config)
	if err != nil {
		t.Fatal(err)
	}
	initial := fmt.Sprintf("url = %q", "sqlite://"+site.db)
	if strings.Count(string(raw), initial) != 1 {
		t.Fatal("could not locate disposable database configuration")
	}
	config := strings.Replace(string(raw), initial, fmt.Sprintf("url = %q", dsn), 1)
	access, secret := filepath.Join(site.root, "package-access-key"), filepath.Join(site.root, "package-secret-key")
	mirrorWrite(t, access, []byte(cfg.AccessKey))
	mirrorWrite(t, secret, []byte(cfg.SecretKey))
	config += fmt.Sprintf(`[packages]
storage_root = %q
s3_bucket = %q
s3_prefix = %q
s3_region = %q
s3_endpoint = %q
s3_path_style = true
s3_access_key_file = %q
s3_secret_key_file = %q
`, filepath.Join(site.root, "packages"), cfg.Bucket, cfg.Prefix, cfg.Region, cfg.Endpoint, access, secret)
	mirrorWrite(t, site.config, []byte(config))
	return site, remote
}

type forgeDrillPackage struct {
	ID, SHA256  string
	DownloadURL string `json:"download_url"`
}

func uploadForgeDrillPackage(t *testing.T, c *sessionClient, repo string, payload []byte) forgeDrillPackage {
	t.Helper()
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	for name, v := range map[string]string{"name": "recovery", "version": "1.0.0"} {
		if err := w.WriteField(name, v); err != nil {
			t.Fatal(err)
		}
	}
	f, err := w.CreateFormFile("file", "fixture.bin")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.Write(payload); err != nil {
		t.Fatal(err)
	}
	if err = w.Close(); err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequestWithContext(t.Context(), "POST", c.base+repo+"/packages", &body)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", w.FormDataContentType())
	req.Header.Set("Origin", c.base)
	req.Header.Set("X-CSRF-Token", c.csrf)
	resp, err := c.http.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var pkg forgeDrillPackage
	if resp.StatusCode != 201 || json.NewDecoder(resp.Body).Decode(&pkg) != nil || pkg.ID == "" || pkg.DownloadURL != repo+"/package-download?id="+pkg.ID || pkg.SHA256 != fmt.Sprintf("%x", sha256.Sum256(payload)) {
		t.Fatalf("failed to upload/hash a private package: HTTP %d", resp.StatusCode)
	}
	return pkg
}

func TestPostgresS3LocalLoreRecovery(t *testing.T) {
	a, b := os.Getenv("SOURCELAB_TEST_PG_FORGE_SOURCE"), os.Getenv("SOURCELAB_TEST_PG_FORGE_RESTORED")
	if a == "" && b == "" {
		t.Skip("run scripts/test-source-s3-recovery.sh --with-lore for the isolated fixture")
	}
	// Never allow a deployment DSN, a libpq service/host override, or AWS fallback.
	for _, v := range os.Environ() {
		if strings.HasPrefix(v, "PG") {
			t.Fatal("remove inherited PG environment variables before the isolated drill")
		}
	}
	au, aok := testfixture.PostgresFixtureURL(a)
	bu, bok := testfixture.PostgresFixtureURL(b)
	if !aok || !bok || au.Host != bu.Host || au.Path != "/sourcelab_fixture_forge_source" || bu.Path != "/sourcelab_fixture_forge_restored" {
		t.Fatal("expected two designated disposable local PostgreSQL databases")
	}
	binary, ca := os.Getenv("SOURCELAB_TEST_PG_FORGE_BINARY"), os.Getenv("SOURCELAB_TEST_PG_FORGE_CA")
	if !filepath.IsAbs(binary) || !filepath.IsAbs(ca) || os.Getenv("SOURCELAB_TEST_S3_ENDPOINT") == "" {
		t.Fatal("missing isolated forge binary/CA or loopback S3 endpoint")
	}
	tools := restoreDrillLore{os.Getenv("SOURCELAB_TEST_LORE"), os.Getenv("SOURCELAB_TEST_LORESERVER"), appconfig.LoreVersion()}
	tools.verify(t, "PostgreSQL/S3 drill")
	web, lore, health := freePort(t), freePort(t), freePort(t)
	source, srcObjects := configureForgeDrill(t, newRestoreDrillSiteWithLore(t, tools, web, lore, health), a, "sourcelab-primary", ca)
	target, dstObjects := configureForgeDrill(t, newRestoreDrillSiteWithLore(t, tools, web, lore, health), b, "sourcelab-destination", ca)
	testfixture.RequireEmptyPostgres(t, a)
	testfixture.RequireEmptyPostgres(t, b)
	stop := source.start(t, binary)
	owner := newSessionClient(t, source.webURL)
	owner.http.Timeout = 30 * time.Second
	const pass = "disposable-drill-password"
	ownerID := owner.register(t, "pgdrill", "pgdrill@example.test", pass)
	var team, project struct{ ID string }
	var repo mirrorRepo
	drillJSON(t, owner, "POST", "/api/v1/teams", map[string]string{"name": "Postgres drill", "slug": "postgres-drill"}, &team, 201)
	drillJSON(t, owner, "POST", "/api/v1/teams/"+team.ID+"/projects", map[string]string{"name": "Private project", "slug": "private-project"}, &project, 201)
	drillJSON(t, owner, "POST", "/api/v1/projects/"+project.ID+"/repos", map[string]string{"slug": "recovered-repo", "visibility": "private"}, &repo, 201)
	repoPath := "/api/v1/repos/" + repo.ID
	repoBytes := []byte("acknowledged native bytes\x00\xff")
	db, err := store.Open(t.Context(), a)
	if err != nil {
		t.Fatal("cannot open disposable source")
	}
	var storageID string
	err = db.QueryRowContext(t.Context(), "SELECT storage_id FROM repositories WHERE id=?", repo.ID).Scan(&storageID)
	db.Close()
	if err != nil || storageID == "" || filepath.Base(storageID) != storageID {
		t.Fatal("no managed checkout for the disposable private repository")
	}
	seed := func(data []byte) string {
		t.Helper()
		mirrorWrite(t, filepath.Join(source.workspaces, storageID, "payload.dat"), data)
		var r struct{ Revision string }
		drillJSON(t, owner, "POST", repoPath+"/commit", map[string]any{"message": "Recovery canary", "files": []string{"payload.dat"}}, &r, 200)
		if len(r.Revision) != 64 {
			t.Fatal("no exact Lore revision")
		}
		return r.Revision
	}
	headBytes := []byte("acknowledged head after historical canary")
	pin, head := seed(repoBytes), seed(headBytes)
	if pin == head {
		t.Fatal("identical pin/head")
	}
	token := owner.createManagedToken(t, "pre-backup recovery credential")
	payload := []byte("private package\x00\xferecovery")
	pkg := uploadForgeDrillPackage(t, owner, repoPath, payload)
	checkObject := func(remote *packageblob.S3Store) error {
		return remote.CheckObject(t.Context(), pkg.ID, int64(len(payload)), pkg.SHA256)
	}
	if err := checkObject(srcObjects); err != nil {
		t.Fatalf("source object not verified: %v", err)
	}
	stop()
	if t.Failed() {
		t.Fatal("source did not shut down cleanly; refusing backup")
	}
	archive := filepath.Join(t.TempDir(), "recover.tar.gz")
	started := time.Now()
	source.run(t, binary, "backup", archive, "--compression-level", "fast")
	digest := drillArchiveDigest(t, archive)
	target.run(t, binary, "verify", archive)
	target.run(t, binary, "restore", archive, "--dry-run")
	testfixture.RequireEmptyPostgres(t, b)
	if err := checkObject(dstObjects); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected empty target object prefix after dry run: %v", err)
	}
	for _, path := range []string{target.lore, target.workspaces, target.key} {
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Fatal("dry run populated the target")
		}
	}
	target.run(t, binary, "restore", archive, "--confirm")
	if _, err := os.Lstat(target.key); !os.IsNotExist(err) {
		t.Fatal("restore supplied the separately held signing key")
	}
	key, err := os.ReadFile(source.key)
	if err != nil {
		t.Fatal(err)
	}
	mirrorWrite(t, target.key, key)
	target.run(t, binary, "migrate")
	stopTarget := target.start(t, binary)
	fresh := newSessionClient(t, target.webURL)
	var me struct{ User struct{ ID string } }
	drillJSON(t, fresh, "POST", "/api/v1/auth/login", map[string]string{"email": "pgdrill", "password": pass}, &me, 200)
	if me.User.ID != ownerID {
		t.Fatal("fresh login did not find the original owner")
	}
	var got struct{ ID, Visibility string }
	drillJSON(t, fresh, "GET", repoPath, nil, &got, 200)
	if got.ID != repo.ID || got.Visibility != "private" {
		t.Fatal("restored repository identity/visibility changed")
	}
	guest := newSessionClient(t, target.webURL)
	drillJSON(t, guest, "GET", repoPath, nil, nil, 404)
	drillJSON(t, guest, "GET", pkg.DownloadURL, nil, nil, 404)
	status, data := fresh.request(t, "GET", pkg.DownloadURL, nil)
	if status != 200 || !bytes.Equal(data, payload) {
		t.Fatal("restored private package download differs")
	}
	if err := checkObject(dstObjects); err != nil {
		t.Fatalf("restored target object not verified: %v", err)
	}
	local, home := t.TempDir(), t.TempDir()
	remote := target.loreURL + "/" + repo.Native
	if out, err := target.native(t, tools.cli, local, home, token, "auth", "login", remote, "--token-type", "lore", "--auth-url", target.webURL, "--no-browser"); err != nil {
		t.Fatalf("pre-backup native token: %v %s", err, out)
	}
	native := func(dir string, args ...string) string {
		t.Helper()
		out, err := target.native(t, tools.cli, dir, home, "", args...)
		if err != nil {
			t.Fatalf("native %s: %v %s", args[0], err, out)
		}
		return out
	}
	readBack := func(rev string, expected []byte) {
		t.Helper()
		clone := filepath.Join(local, rev)
		native(local, "clone", remote, clone, "--revision", rev)
		if got := mirrorField(t, native(clone, "--offline", "history", "--oneline", "1"), "revisionHistoryEntry", "revision"); got != rev {
			t.Fatalf("recovered checkout %s, expected %s", got, rev)
		}
		if data, err := os.ReadFile(filepath.Join(clone, "payload.dat")); err != nil || !bytes.Equal(data, expected) {
			t.Fatal("restored Lore revision is not byte-identical")
		}
	}
	readBack(pin, repoBytes)
	readBack(head, headBytes)
	live := filepath.Join(local, "writer")
	native(local, "clone", remote, live)
	if got := mirrorField(t, native(live, "--offline", "history", "--oneline", "1"), "revisionHistoryEntry", "revision"); got != head {
		t.Fatal("restored branch head differs from the last acknowledged write")
	}
	nextBytes := []byte("first fresh native write after PostgreSQL recovery")
	mirrorWrite(t, filepath.Join(live, "payload.dat"), nextBytes)
	native(live, "stage", "payload.dat")
	native(live, "commit", "post-restore canary")
	native(live, "push")
	next := mirrorField(t, native(live, "--offline", "history", "--oneline", "1"), "revisionHistoryEntry", "revision")
	if len(next) != 64 || next == head || next == pin {
		t.Fatal("no fresh post-restore revision")
	}
	readBack(next, nextBytes)
	stopTarget()
	if drillArchiveDigest(t, archive) != digest {
		t.Fatal("original archive changed")
	}
	t.Logf("disposable same-version offline drill %s; historical pin=%s, acknowledged head=%s, post-restore push=%s, package SHA-256=%s, unchanged archive SHA-256=%x", time.Since(started), pin, head, next, pkg.SHA256, digest)
}
