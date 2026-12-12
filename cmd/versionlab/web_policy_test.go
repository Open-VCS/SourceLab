package main

import (
	"database/sql"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/Open-VCS/VersionLab/internal/instanceconfig"
	"github.com/Open-VCS/VersionLab/internal/lore"
	"github.com/Open-VCS/VersionLab/internal/loreauth"
	"github.com/Open-VCS/VersionLab/internal/repoapi"
	"github.com/Open-VCS/VersionLab/internal/store"
)

func serveWebPolicyFixture(t *testing.T, web string) (*httptest.Server, *instanceconfig.Manager, *sql.DB) {
	t.Helper()
	root := t.TempDir()
	db, err := store.Open(t.Context(), "sqlite://"+filepath.Join(root, "policy.db")+"?mode=rwc")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := store.Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewUnstartedServer(nil)
	t.Cleanup(srv.Close)
	origin := "http://" + srv.Listener.Addr().(*net.TCPAddr).String()
	manager, err := instanceconfig.Open(filepath.Join(root, "versionlab.toml"), instanceconfig.Options{
		Seed: map[string]any{"server.public_url": origin}, Getenv: func(string) (string, bool) { return "", false },
	})
	if err != nil {
		t.Fatal(err)
	}
	srv.Config.Handler = applicationWithRepoOptions(lore.CLI{}, db, web, root, &serviceState{}, repoapi.Options{Root: root}, manager)
	srv.Start()
	return srv, manager, db
}

func TestRequiredWebPolicyAcceptance(t *testing.T) {
	srv, manager, db := serveWebPolicyFixture(t, "")
	const pass = "disposable-fixture-password"
	const policyAPI = "/api/v1/auth/terms"
	visitor := newSessionClient(t, srv.URL)
	owner := newSessionClient(t, srv.URL)
	ownerID := owner.register(t, "owner", "owner@fixture.test", pass)
	member := newSessionClient(t, srv.URL)
	memberID := member.register(t, "member", "member@fixture.test", pass)

	publish := func(c *sessionClient, required bool, markdown string, want int) {
		t.Helper()
		drillJSON(t, c, "PATCH", "/api/v1/admin/configuration", map[string]any{
			"revision": manager.Snapshot().Revision,
			"changes":  map[string]any{instanceconfig.WebPolicyRequiredKey: required, instanceconfig.WebPolicyMarkdownKey: markdown},
		}, nil, want)
	}
	publish(owner, true, " ", 422)
	if manager.WebPolicy().Required {
		t.Fatal("invalid enablement affected live state")
	}
	publish(owner, true, "# First version\n\nTest fixture only.", 200)
	original := manager.WebPolicy().Revision
	if original == "" {
		t.Fatal("enabled empty policy")
	}
	drillJSON(t, visitor, "GET", policyAPI, nil, nil, 200)
	drillJSON(t, visitor, "GET", "/api/v1/repos", nil, nil, 401)
	drillJSON(t, visitor, "POST", policyAPI, map[string]any{"accepted": true, "revision": original}, nil, 401)
	drillJSON(t, owner, "GET", "/api/v1/auth/me", nil, nil, 200)
	drillJSON(t, owner, "GET", "/api/v1/admin/configuration", nil, nil, 403)
	drillJSON(t, member, "GET", "/api/v1/repos", nil, nil, 403)
	if got := requestStatus(t, srv.URL+"/some.repo", ""); got.StatusCode != 302 || got.Header.Get("Location") != "/sign-in" {
		t.Fatalf("anonymous navigation: %d %s", got.StatusCode, got.Header.Get("Location"))
	}

	accept := func(c *sessionClient, revision string, yes bool, want int) {
		t.Helper()
		drillJSON(t, c, "POST", policyAPI, map[string]any{"accepted": yes, "revision": revision}, nil, want)
	}
	proof := owner.csrf
	owner.csrf = ""
	accept(owner, original, true, 403)
	owner.csrf = proof
	accept(owner, original, false, 400)
	accept(owner, original, true, 204)
	drillJSON(t, owner, "GET", "/api/v1/admin/configuration", nil, nil, 200)
	drillJSON(t, member, "GET", "/api/v1/repos", nil, nil, 403)
	accept(member, original, true, 204)

	// A repeated acceptance preserves its original timestamp instead of
	// manufacturing a new audit date. Use a distinguishable historic value.
	if _, err := db.ExecContext(t.Context(), "UPDATE web_policy_acceptances SET accepted_at=123 WHERE user_id=? AND revision=?", memberID, original); err != nil {
		t.Fatal(err)
	}
	accept(member, original, true, 204)
	var timestamp int64
	if err := db.QueryRowContext(t.Context(), "SELECT accepted_at FROM web_policy_acceptances WHERE user_id=? AND revision=?", memberID, original).Scan(&timestamp); err != nil || timestamp != 123 {
		t.Fatalf("first acknowledgement was replaced: %d %v", timestamp, err)
	}

	publish(owner, true, "# Updated policy\n\nTest fixture only.", 200)
	next := manager.WebPolicy().Revision
	if next == original {
		t.Fatal("revised policy did not require new consent")
	}
	accept(member, original, true, 409)
	drillJSON(t, member, "GET", "/api/v1/repos", nil, nil, 403)
	accept(member, next, true, 204)
	accept(owner, next, true, 204)
	var acknowledgements int
	if err := db.QueryRowContext(t.Context(), "SELECT COUNT(*) FROM web_policy_acceptances WHERE user_id IN (?,?)", memberID, ownerID).Scan(&acknowledgements); err != nil || acknowledgements != 4 {
		t.Fatalf("historical acknowledgements not retained: %d %v", acknowledgements, err)
	}
	drillJSON(t, member, "POST", "/api/v1/auth/logout", nil, nil, 204)
	drillJSON(t, member, "GET", "/api/v1/auth/me", nil, nil, 401)
	for _, path := range []string{loreauth.JWKSPath, loreauth.DiscoveryPath, loreauth.DeviceAuthorizationPath, loreauth.DeviceTokenPath, repoapi.CIWorkerPath, repoapi.RevisionStatusIngestPath} {
		if !webPolicyExemptPath(path) {
			t.Errorf("machine entry point blocked: %s", path)
		}
	}
	publish(owner, false, " ", 200)
	if manager.WebPolicy().Required {
		t.Fatal("disabling did not update policy")
	}
}

func requestStatus(t *testing.T, address, cookie string) *http.Response {
	t.Helper()
	r, err := http.NewRequestWithContext(t.Context(), "GET", address, nil)
	if err != nil {
		t.Fatal(err)
	}
	if cookie != "" {
		r.Header.Set("Cookie", cookie)
	}
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	return res
}

func TestWebPolicyBrowser(t *testing.T) {
	web, script := os.Getenv("VERSIONLAB_TEST_POLICY_WEB"), os.Getenv("VERSIONLAB_TEST_POLICY_BROWSER")
	if web == "" || script == "" {
		t.Skip("requires built VersionLab and browser script")
	}
	for _, viewport := range []struct{ width, theme string }{{"1440", "light"}, {"390", "dark"}} {
		t.Run(viewport.theme, func(t *testing.T) {
			srv, _, _ := serveWebPolicyFixture(t, web)
			cmd := exec.CommandContext(t.Context(), "node", script, srv.URL, viewport.width, viewport.theme)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("browser on real VersionLab: %v\n%s", err, out)
			} else {
				t.Log(string(out))
			}
		})
	}
}

func TestWebPolicyRecoveryOverride(t *testing.T) {
	path := filepath.Join(t.TempDir(), "versionlab.toml")
	active, err := instanceconfig.Open(path, instanceconfig.Options{Seed: map[string]any{
		instanceconfig.WebPolicyRequiredKey: true, instanceconfig.WebPolicyMarkdownKey: "# Version one",
	}, Getenv: func(string) (string, bool) { return "", false }})
	if err != nil {
		t.Fatal(err)
	}
	recovered, err := instanceconfig.Open(path, instanceconfig.Options{Getenv: func(k string) (string, bool) { return "false", k == "VERSIONLAB_REQUIRE_WEB_POLICY_ACCEPTANCE" }})
	if err != nil || recovered.WebPolicy().Required || recovered.WebPolicy().Revision != active.WebPolicy().Revision {
		t.Fatal("deployment override did not preserve the published document", err)
	}
	before := active.Snapshot().Revision
	if _, err := active.Update(before, map[string]json.RawMessage{instanceconfig.WebPolicyMarkdownKey: json.RawMessage(`""`)}); err == nil || active.Snapshot().Revision != before {
		t.Fatal("enabled policy could become empty", err)
	}
}

func TestOfficialNativeLoreDuringWebPolicy(t *testing.T) {
	binary, server := os.Getenv("VERSIONLAB_TEST_LORE"), os.Getenv("VERSIONLAB_TEST_LORESERVER")
	if binary == "" || server == "" {
		t.Skip("official stock Lore binaries not supplied")
	}
	d := startMirrorInstance(t, binary, server)
	repo := d.create(t, "web-policy-native")
	const fixture = "native data remains readable with browser-only acceptance\n"
	d.seed(t, repo, "native-policy.txt", []byte(fixture))
	native := d.loreURL + "/" + repo.Native
	home := filepath.Join(t.TempDir(), "lore")
	key := d.owner.createManagedToken(t, "native-policy-fixture")
	var before instanceconfig.Snapshot
	drillJSON(t, d.owner, "GET", "/api/v1/admin/configuration", nil, &before, 200)
	drillJSON(t, d.owner, "PATCH", "/api/v1/admin/configuration", map[string]any{"revision": before.Revision, "changes": map[string]any{
		instanceconfig.WebPolicyRequiredKey: true, instanceconfig.WebPolicyMarkdownKey: "# Disposable test policy",
	}}, nil, 200)
	drillJSON(t, d.owner, "GET", "/api/v1/repos/"+repo.ID, nil, nil, 403)
	drillJSON(t, d.owner, "GET", "/api/v1/auth/device", nil, nil, 403)
	drillJSON(t, d.owner, "POST", "/api/v1/auth/device/approve", map[string]string{"user_code": "AAAA-BBBB"}, nil, 403)
	mirrorLogin(t, binary, t.TempDir(), home, d.ca, d.webURL, native, key)
	clone := filepath.Join(t.TempDir(), "checkout")
	mirrorCLI(t, binary, t.TempDir(), home, d.ca, "clone", native, clone)
	if data, err := os.ReadFile(filepath.Join(clone, "native-policy.txt")); err != nil || string(data) != fixture {
		t.Fatalf("stock Lore access changed after browser policy enforcement: %v", err)
	}
}
