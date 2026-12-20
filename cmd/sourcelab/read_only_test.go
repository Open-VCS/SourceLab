package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
)

func TestReadOnlyWebMethodAndAuthExceptions(t *testing.T) {
	app := readOnlyWebPolicy(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	for _, tc := range []struct {
		method, path string
		want         int
	}{
		{"GET", "/api/v1/repos/example/branches", 204},
		{"HEAD", "/api/v1/repos/example/files", 204},
		{"POST", "/api/v1/auth/login", 204},
		{"POST", "/api/v1/auth/oidc/complete", 204},
		{"PATCH", "/api/v1/admin/configuration", 204},
		{"POST", "/api/v1/auth/register", 403},
		{"POST", "/api/v1/auth/oidc/unlink", 403},
		{"POST", "/api/v1/auth/lore-tokens", 403},
		{"PATCH", "/api/v1/admin/configuration/history", 403},
		{"POST", "/api/v1/repos/example/commit", 403},
		{"PATCH", "/api/v1/repos/example/ci-pipeline-schedule", 403},
		{"POST", "/api/v1/repos/example/issues", 403},
		{"POST", "/api/v1/repos/example/issues/example/close", 403},
		{"POST", "/api/v1/repos/example/issues/example/reopen", 403},
		{"DELETE", "/api/v1/repos/example/issues/example", 403},
		{"POST", "/api/v1/admin/repositories/example/issues/example/close", 403},
		{"DELETE", "/api/v1/admin/repositories/example/issues/example", 403},
		{"DELETE", "/api/v1/repos/example", 403},
		{"PUT", "/api/v1/ci/runner/output", 403},
	} {
		w := httptest.NewRecorder()
		app.ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, nil))
		if w.Code != tc.want || tc.want == 403 && !strings.Contains(w.Body.String(), "read-only") {
			t.Errorf("%s %s: %d %s", tc.method, tc.path, w.Code, w.Body)
		}
	}
}

func TestOfficialLoreReadOnlyDemoAfterRestart(t *testing.T) {
	cli, server := os.Getenv("SOURCELAB_TEST_LORE"), os.Getenv("SOURCELAB_TEST_LORESERVER")
	if cli == "" || server == "" {
		t.Skip("set official Lore CLI and server paths")
	}
	site := newRestoreDrillSite(t, cli, server, freePort(t), freePort(t), freePort(t))
	admin := newSessionClient(t, site.webURL)
	const password = "local-demo-fixture-password"
	stop := startMirrorProcess(t, site.root, site.webURL, site.config)
	admin.register(t, "demo-admin", "demo-admin@example.test", password)
	unseeded := newSessionClient(t, site.webURL)
	unseeded.register(t, "reader-demo", "reader-demo@example.test", password)
	var team, project struct{ ID string }
	drillJSON(t, admin, "POST", "/api/v1/teams", map[string]string{"name": "Example Team", "slug": "example-team"}, &team, 201)
	drillJSON(t, admin, "POST", "/api/v1/teams/"+team.ID+"/projects", map[string]string{"name": "Examples", "slug": "examples"}, &project, 201)
	type repoInfo struct {
		ID     string
		Remote string `json:"lore_remote_name"`
	}
	var repo repoInfo
	drillJSON(t, admin, "POST", "/api/v1/projects/"+project.ID+"/repos", map[string]any{
		"slug": "demo", "visibility": "public", "initialize_readme": true,
	}, &repo, 201)
	// Establish real owner overrides before restart; read-only inspection must
	// return the saved values and must not accept any reset to inheritance.
	type policy = map[string]any
	teamPolicyPath := "/api/v1/teams/" + team.ID + "/"
	teamPolicies := []struct {
		path         string
		saved, reset policy
		expected     policy // local and effective projection in read-only mode
	}{
		{"issue-defaults", policy{"default": "disabled"}, policy{"default": "inherit"}, policy{"default": "disabled", "effective_enabled": false}},
		{"visibility-defaults", policy{"default": "private", "require_private": true}, policy{"default": "inherit", "require_private": false}, policy{"default": "private", "require_private": true, "effective_visibility": "private"}},
		{"repository-quota", policy{"limit": 3}, policy{"limit": 0}, policy{"local": float64(3), "effective": float64(3)}},
		{"issue-intake", policy{"policy": "paused"}, policy{"policy": "inherit"}, policy{"policy": "paused", "effective_intake": "paused"}},
		{"deletion-policy", policy{"policy": "paused"}, policy{"policy": "inherit"}, policy{"policy": "paused", "effective_deletion": "paused", "applicable": true}},
		{"mirroring-policy", policy{"policy": "paused"}, policy{"policy": "inherit"}, policy{"policy": "paused", "instance_mirroring": "paused", "effective_mirroring": "paused"}},
	}
	for _, tc := range teamPolicies {
		drillJSON(t, admin, "PUT", teamPolicyPath+tc.path, tc.saved, nil, 200)
	}
	token := admin.createManagedToken(t, "token-issued-before-readonly")
	stop()

	cfg, err := os.ReadFile(site.config)
	if err != nil {
		t.Fatal(err)
	}
	next := strings.Replace(string(cfg), "read_only = false", "read_only = true", 1)
	if next == string(cfg) {
		t.Fatal("first boot did not populate the read-only setting")
	}
	mirrorWrite(t, site.config, []byte(next))

	stop = startMirrorProcess(t, site.root, site.webURL, site.config)
	assertQueueMode := func(want bool) {
		t.Helper()
		for _, queue := range []string{"ci", "revision_checks", "merges", "mirrors", "webhooks"} {
			var snapshot struct {
				ReadOnly bool `json:"instance_read_only"`
			}
			drillJSON(t, admin, "GET", "/api/v1/admin/background-jobs?queue="+queue, nil, &snapshot, 200)
			if snapshot.ReadOnly != want {
				t.Fatalf("queue %s: running read-only mode = %t, want %t", queue, snapshot.ReadOnly, want)
			}
		}
	}
	assertQueueMode(true)
	for _, tc := range teamPolicies {
		t.Run("read-only-"+tc.path, func(t *testing.T) {
			path := teamPolicyPath + tc.path
			var before, after policy
			drillJSON(t, admin, "GET", path, nil, &before, 200)
			for key, want := range tc.expected {
				if before[key] != want {
					t.Fatalf("%s = %v, want %v", key, before[key], want)
				}
			}
			drillJSON(t, admin, "PUT", path, tc.reset, nil, 403)
			drillJSON(t, admin, "GET", path, nil, &after, 200)
			if !reflect.DeepEqual(after, before) {
				t.Fatalf("blocked reset changed policy: %v => %v", before, after)
			}
		})
	}
	var profile struct {
		ReadOnly     bool `json:"read_only"`
		Registration bool `json:"allow_public_registration"`
	}
	guest := newSessionClient(t, site.webURL)
	drillJSON(t, guest, "GET", "/api/v1/instance", nil, &profile, 200)
	if !profile.ReadOnly || profile.Registration {
		t.Fatal("public metadata did not reflect the enforced demo mode")
	}
	var branches struct {
		Branches []struct{ Name, Revision string }
	}
	// The public metadata stays available to anonymous visitors. Native
	// branch resolution still uses the site's existing authenticated ACL.
	drillJSON(t, guest, "GET", "/api/v1/repos/"+repo.ID, nil, nil, 200)
	drillJSON(t, admin, "GET", "/api/v1/repos/"+repo.ID+"/branches", nil, &branches, 200)
	if len(branches.Branches) != 1 || branches.Branches[0].Name != "main" {
		t.Fatalf("public demo branch unreadable: %+v", branches)
	}
	var readOnlySettings struct {
		ManagedDeletionAllowed *bool `json:"managed_deletion_allowed"`
	}
	drillJSON(t, admin, "GET", "/api/v1/repos/"+repo.ID+"/settings?include_storage=false", nil, &readOnlySettings, 200)
	if readOnlySettings.ManagedDeletionAllowed == nil || *readOnlySettings.ManagedDeletionAllowed {
		t.Fatal("repository settings advertised deletion on a read-only instance")
	}
	for _, policy := range []struct{ method, path string }{
		{"PUT", "/api/v1/teams/" + team.ID + "/merge-governance"},
		{"PATCH", "/api/v1/repos/" + repo.ID + "/pull-settings"},
	} {
		drillJSON(t, admin, "GET", policy.path, nil, nil, 200)
		drillJSON(t, admin, policy.method, policy.path, map[string]int{"minimum_approvals": 3}, nil, 403)
	}
	drillJSON(t, guest, "POST", "/api/v1/auth/register", map[string]string{"username": "blocked", "email": "blocked@example.test", "password": password}, nil, 403)
	reader := newSessionClient(t, site.webURL)
	drillJSON(t, reader, "POST", "/api/v1/auth/login", map[string]string{"email": "reader-demo@example.test", "password": password}, nil, 200)
	drillJSON(t, reader, "GET", "/api/v1/user/default-project", nil, nil, 403)
	drillJSON(t, reader, "GET", "/api/v1/user/repository-destinations", nil, nil, 403)
	drillJSON(t, admin, "GET", "/api/v1/user/repository-destinations", nil, nil, 403)
	var unseededProjects []struct{ ID string }
	drillJSON(t, reader, "GET", "/api/v1/user/projects", nil, &unseededProjects, 200)
	if len(unseededProjects) != 0 {
		t.Fatal("destination discovery provisioned a project in read-only mode")
	}
	drillJSON(t, admin, "POST", "/api/v1/repos/"+repo.ID+"/commit", map[string]any{"message": "blocked", "files": []string{"README.md"}}, nil, 403)
	drillJSON(t, admin, "POST", "/api/v1/projects/"+project.ID+"/repos", map[string]string{"slug": "blocked"}, nil, 403)

	ca := filepath.Join(site.lore, "tls", "ca.crt")
	remote := site.loreURL + "/" + repo.Remote
	home := filepath.Join(site.root, "readonly-native-home")
	e2eLoreLogin(t, cli, site.root, home, ca, site.webURL, remote, token)
	clone := filepath.Join(site.root, "readonly-clone")
	e2eLoreRun(t, cli, site.root, home, ca, "clone", remote, clone)
	e2eReadFile(t, filepath.Join(clone, "README.md"))
	e2eWriteFile(t, filepath.Join(clone, "local.txt"), "local change\n")
	e2eLoreRun(t, cli, clone, home, ca, "stage", "local.txt")
	e2eLoreRun(t, cli, clone, home, ca, "commit", "local-only")
	out, err := e2eLoreRunErr(cli, clone, home, ca, "push")
	if err == nil || !loreAuthorizationDenied(out) {
		t.Fatalf("expected fresh native session to deny push with the old write token, got %v: %s", err, out)
	}
	var unchanged struct {
		Branches []struct{ Name, Revision string }
	}
	drillJSON(t, admin, "GET", "/api/v1/repos/"+repo.ID+"/branches", nil, &unchanged, 200)
	if len(unchanged.Branches) != 1 || unchanged.Branches[0].Revision != branches.Branches[0].Revision {
		t.Fatal("read-only mode changed the authoritative branch")
	}

	var snapshot instanceconfig.Snapshot
	drillJSON(t, admin, "GET", "/api/v1/admin/configuration", nil, &snapshot, 200)
	drillJSON(t, admin, "PATCH", "/api/v1/admin/configuration", map[string]any{
		"revision": snapshot.Revision, "changes": map[string]bool{instanceconfig.ReadOnlyModeKey: false},
	}, nil, 200)
	drillJSON(t, guest, "GET", "/api/v1/instance", nil, &profile, 200)
	if !profile.ReadOnly {
		t.Fatal("read-only mode changed before restart")
	}
	assertQueueMode(true)
	stop()
	startMirrorProcess(t, site.root, site.webURL, site.config)
	assertQueueMode(false)
	e2eLoreRun(t, cli, clone, home, ca, "push")
}
