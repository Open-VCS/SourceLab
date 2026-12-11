package main

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
)

func TestOfficialPublicVisibilityPolicyPreservesNativeLore(t *testing.T) {
	cli, loreServer := os.Getenv("SOURCELAB_TEST_LORE"), os.Getenv("SOURCELAB_TEST_LORESERVER")
	if cli == "" || loreServer == "" {
		t.Skip("set official Lore CLI and server paths")
	}
	site := newRestoreDrillSite(t, cli, loreServer, freePort(t), freePort(t), freePort(t))
	t.Cleanup(startMirrorProcess(t, site.root, site.webURL, site.config))
	const password = "disposable-public-visibility-passphrase"
	admin := newSessionClient(t, site.webURL)
	admin.register(t, "visibility-admin", "visibility-admin@example.test", password)
	member := newSessionClient(t, site.webURL)
	member.register(t, "visibility-member", "visibility-member@example.test", password)
	createProject := func(c *sessionClient, slug string) string {
		t.Helper()
		var org, project struct{ ID string }
		drillJSON(t, c, "POST", "/api/v1/organisations", map[string]string{"name": slug, "slug": slug}, &org, 201)
		drillJSON(t, c, "POST", "/api/v1/organisations/"+org.ID+"/projects", map[string]string{"name": "Project", "slug": "project"}, &project, 201)
		return "/api/v1/projects/" + project.ID + "/repos"
	}
	adminRepoPath := createProject(admin, "admin-lab")
	memberRepoPath := createProject(member, "member-lab")
	var existing struct {
		ID     string
		Remote string `json:"lore_remote_name"`
	}
	drillJSON(t, member, "POST", memberRepoPath, map[string]any{"slug": "existing-public", "visibility": "public", "initialize_readme": true}, &existing, 201)
	const config = "/api/v1/admin/configuration"
	var initial instanceconfig.Snapshot
	drillJSON(t, admin, "GET", config, nil, &initial, 200)
	drillJSON(t, admin, "PATCH", config, map[string]any{"revision": initial.Revision, "changes": map[string]any{
		instanceconfig.AllowUserPublicVisibilityKey: false, "repositories.default_visibility": "public",
	}}, nil, 200)
	rejected := func(method, path string, payload any) {
		t.Helper()
		status, body := member.request(t, method, path, payload)
		if status != 403 || !strings.Contains(string(body), "only instance administrators can make repositories public") {
			t.Fatalf("visibility policy was not enforced: %d %s", status, body)
		}
	}
	rejected(http.MethodPost, memberRepoPath, map[string]string{"slug": "inherited-public"})
	rejected(http.MethodPost, memberRepoPath, map[string]string{"slug": "explicit-public", "visibility": "public"})
	drillJSON(t, admin, "POST", adminRepoPath, map[string]string{"slug": "admin-public", "visibility": "public"}, nil, 201)
	drillJSON(t, member, "GET", "/api/v1/repos/"+existing.ID, nil, nil, 200)

	ca := filepath.Join(site.lore, "tls", "ca.crt")
	home := filepath.Join(site.root, "member-native-home")
	token := member.createManagedToken(t, "visibility-policy")
	e2eLoreLogin(t, cli, site.root, home, ca, site.webURL, site.loreURL, token)
	clone := filepath.Join(site.root, "existing-public-clone")
	e2eLoreRun(t, cli, site.root, home, ca, "clone", site.loreURL+"/"+existing.Remote, clone)
	e2eWriteFile(t, filepath.Join(clone, "policy.txt"), "existing native writes still work\n")
	e2eLoreRun(t, cli, clone, home, ca, "--repository", clone, "stage", "policy.txt")
	e2eLoreRun(t, cli, clone, home, ca, "--repository", clone, "commit", "native write under public visibility policy")
	e2eLoreRun(t, cli, clone, home, ca, "--repository", clone, "push")
	drillJSON(t, member, "PATCH", "/api/v1/repos/"+existing.ID, map[string]string{"visibility": "private"}, nil, 200)
	rejected(http.MethodPatch, "/api/v1/repos/"+existing.ID, map[string]string{"visibility": "public"})
	// A legitimate owner can still create a private native-backed repository.
	drillJSON(t, member, "POST", memberRepoPath, map[string]string{"slug": "allowed-private", "visibility": "private"}, nil, 201)
}
