package main

import (
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/store"
)

func TestOfficialLiveCreationPolicies(t *testing.T) {
	cli, loreServer := os.Getenv("SOURCELAB_TEST_LORE"), os.Getenv("SOURCELAB_TEST_LORESERVER")
	if cli == "" || loreServer == "" {
		t.Skip("set official Lore CLI and server paths")
	}
	site := newRestoreDrillSite(t, cli, loreServer, freePort(t), freePort(t), freePort(t))
	browser, web := os.Getenv("SOURCELAB_TEST_CREATION_POLICIES_BROWSER"), os.Getenv("SOURCELAB_TEST_CREATION_POLICIES_WEB")
	if browser != "" && web != "" {
		config := string(mustReadCreationPolicyFile(t, site.config))
		mirrorWrite(t, site.config, []byte(strings.Replace(config, "[server]\n", fmt.Sprintf("[server]\nweb_directory = %q\n", web), 1)))
	}
	stop := startMirrorProcess(t, site.root, site.webURL, site.config)
	t.Cleanup(stop)
	const password = "disposable-creation-policy-passphrase"
	admin := newSessionClient(t, site.webURL)
	admin.register(t, "creation-admin", "creation-admin@example.test", password)
	member := newSessionClient(t, site.webURL)
	member.register(t, "creation-member", "creation-member@example.test", password)
	var org, project struct{ ID string }
	drillJSON(t, member, "POST", "/api/v1/teams", map[string]string{"name": "Creation Lab", "slug": "creation-lab"}, &org, 201)
	teamPath := "/api/v1/teams/" + org.ID + "/access-groups"
	drillJSON(t, member, "POST", "/api/v1/teams/"+org.ID+"/projects", map[string]string{"name": "Project", "slug": "project"}, &project, 201)
	repoPath := "/api/v1/projects/" + project.ID + "/repos"
	var existing struct {
		ID     string
		Remote string `json:"lore_remote_name"`
	}
	drillJSON(t, member, "POST", repoPath, map[string]any{"slug": "existing", "visibility": "private", "initialize_readme": true}, &existing, 201)
	drillJSON(t, member, "POST", teamPath, map[string]string{"name": "Existing-team"}, nil, 201)

	set := func(repos, teams bool) {
		t.Helper()
		const endpoint = "/api/v1/admin/configuration"
		var before, after instanceconfig.Snapshot
		drillJSON(t, admin, "GET", endpoint, nil, &before, 200)
		drillJSON(t, admin, "PATCH", endpoint, map[string]any{"revision": before.Revision, "changes": map[string]bool{
			instanceconfig.AllowUserRepositoryCreationKey: repos, instanceconfig.AllowUserAccessGroupCreationKey: teams,
		}}, &after, 200)
		for _, setting := range after.Settings {
			if (setting.Key == instanceconfig.AllowUserRepositoryCreationKey || setting.Key == instanceconfig.AllowUserAccessGroupCreationKey) &&
				(setting.RestartPending || setting.RestartRequired) {
				t.Fatalf("setting %s not live", setting.Key)
			}
		}
		var visible struct {
			Repos bool `json:"allow_user_repository_creation"`
			Teams bool `json:"allow_user_access_group_creation"`
		}
		drillJSON(t, admin, "GET", "/api/v1/instance", nil, &visible, 200)
		if visible.Repos != repos || visible.Teams != teams {
			t.Fatalf("public policy flags = %+v", visible)
		}
	}
	// Test the wiki companion as a repository creation, but keep existing
	// wiki edits independent of the instance creation setting.
	var blockedWiki, pendingWiki struct {
		ID     string
		Remote string `json:"lore_remote_name"`
	}
	drillJSON(t, member, "POST", repoPath, map[string]string{"slug": "wiki-blocked"}, &blockedWiki, 201)
	drillJSON(t, member, "POST", repoPath, map[string]string{"slug": "wiki-interrupted"}, &pendingWiki, 201)
	wikiPath := func(id string) string { return "/api/v1/repos/" + id + "/wiki" }
	wikiBody := map[string]string{"markdown": "# Wiki policy fixture"}
	var activeWiki struct{ Revision string }
	drillJSON(t, member, "POST", wikiPath(existing.ID), wikiBody, &activeWiki, 201)
	db, err := store.Open(t.Context(), "sqlite:"+site.db)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TRIGGER fixture_hold_wiki_binding BEFORE UPDATE ON repository_wikis
		WHEN NEW.state='active' BEGIN SELECT RAISE(ABORT,'fixture binding hold'); END`); err != nil {
		t.Fatal(err)
	}
	drillJSON(t, member, "POST", wikiPath(pendingWiki.ID), wikiBody, nil, 500)
	if _, err := db.Exec("DROP TRIGGER fixture_hold_wiki_binding"); err != nil {
		t.Fatal(err)
	}
	pendingReceipt := func() (id, revision string) {
		t.Helper()
		if err := db.QueryRow(`SELECT w.lore_id,c.initial_revision FROM repository_wikis w
			JOIN repository_creations c ON c.lore_id=w.lore_id WHERE w.repository_id=? AND w.state='preparing'`, pendingWiki.ID).Scan(&id, &revision); err != nil || len(revision) != 64 {
			t.Fatalf("interrupted wiki lost its verified native identity/revision: %v", err)
		}
		return id, revision
	}
	pendingID, pendingRevision := pendingReceipt()
	set(false, true)
	for _, id := range []string{blockedWiki.ID, pendingWiki.ID} {
		status, body := member.request(t, http.MethodPost, wikiPath(id), wikiBody)
		if status != 403 || !strings.Contains(string(body), "only instance administrators") {
			t.Fatalf("wiki creation gate: %d %s", status, body)
		}
	}
	var reservations int
	if err := db.QueryRow(`SELECT (SELECT COUNT(*) FROM repository_wikis WHERE repository_id=?)
		+ (SELECT COUNT(*) FROM repository_creations WHERE remote_name=?)`, blockedWiki.ID, blockedWiki.Remote+".wiki").Scan(&reservations); err != nil || reservations != 0 {
		t.Fatalf("denied wiki must not reserve a native name: %d %v", reservations, err)
	}
	if id, revision := pendingReceipt(); id != pendingID || revision != pendingRevision {
		t.Fatal("denying a retry changed its pending wiki identity")
	}
	drillJSON(t, member, "PUT", wikiPath(existing.ID), map[string]string{"expected_revision": activeWiki.Revision, "markdown": "# Existing wiki remains editable"}, nil, 200)
	status, body := member.request(t, http.MethodPost, repoPath, map[string]any{"slug": "restricted", "initialize_readme": true})
	if status != 403 || !strings.Contains(string(body), "only instance administrators") {
		t.Fatalf("web repository creation not restricted: %d %s", status, body)
	}
	drillJSON(t, member, "POST", teamPath, map[string]string{"name": "Teams-still-open"}, nil, 201)
	drillJSON(t, admin, "POST", repoPath, map[string]string{"slug": "admin-not-member"}, nil, 403)
	token := member.createManagedToken(t, "creation-policy")
	home := filepath.Join(site.root, "client-home")
	e2eLoreLogin(t, cli, site.root, home, filepath.Join(site.lore, "tls", "ca.crt"), site.webURL, site.loreURL, token)
	output, err := e2eLoreRunErr(cli, site.root, home, filepath.Join(site.lore, "tls", "ca.crt"), "repository", "create", site.loreURL+"/creation-member/native-restricted")
	if err == nil || !loreAuthorizationDenied(output) {
		t.Fatalf("native repository creation not denied by live policy: %v %s", err, output)
	}
	ca := filepath.Join(site.lore, "tls", "ca.crt")
	clone := filepath.Join(site.root, "existing-clone")
	e2eLoreRun(t, cli, site.root, home, ca, "clone", site.loreURL+"/"+existing.Remote, clone)
	e2eWriteFile(t, filepath.Join(clone, "policy.txt"), "existing writes still work\n")
	e2eLoreRun(t, cli, clone, home, ca, "--repository", clone, "stage", "policy.txt")
	e2eLoreRun(t, cli, clone, home, ca, "--repository", clone, "commit", "existing repository is writable under creation restriction")
	e2eLoreRun(t, cli, clone, home, ca, "--repository", clone, "push")
	set(true, false)
	var retried struct{ Revision string }
	drillJSON(t, member, "POST", wikiPath(pendingWiki.ID), wikiBody, &retried, 201)
	var activeID string
	if err := db.QueryRow("SELECT lore_id FROM repository_wikis WHERE repository_id=? AND state='active'", pendingWiki.ID).Scan(&activeID); err != nil || activeID != pendingID || retried.Revision != pendingRevision {
		t.Fatalf("wiki retry did not publish the same verified native repository and revision: %v", err)
	}
	drillJSON(t, member, "POST", repoPath, map[string]string{"slug": "repository-still-open"}, nil, 201)
	drillJSON(t, member, "POST", teamPath, map[string]string{"name": "Team-restricted"}, nil, 403)
	drillJSON(t, admin, "POST", teamPath, map[string]string{"name": "Admin-not-owner"}, nil, 403)
	set(true, true)
	if browser != "" && web != "" {
		child := exec.CommandContext(t.Context(), "node", browser, site.webURL, org.ID, project.ID)
		data, err := child.CombinedOutput()
		if err != nil {
			t.Fatalf("browser: %v\n%s", err, data)
		}
		t.Log(string(data))
	}
}
func mustReadCreationPolicyFile(t *testing.T, file string) []byte {
	t.Helper()
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
