package main

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
)

func TestOfficialRepositoryTokenPolicyPreservesExistingNativeAccess(t *testing.T) {
	cli, loreServer := os.Getenv("SOURCELAB_TEST_LORE"), os.Getenv("SOURCELAB_TEST_LORESERVER")
	if cli == "" || loreServer == "" {
		t.Skip("set official Lore CLI and server paths")
	}
	site := newRestoreDrillSite(t, cli, loreServer, freePort(t), freePort(t), freePort(t))
	t.Cleanup(startMirrorProcess(t, site.root, site.webURL, site.config))
	admin := newSessionClient(t, site.webURL)
	admin.register(t, "token-admin", "token-admin@example.test", "disposable-repository-token-fixture")
	var org, project struct{ ID string }
	drillJSON(t, admin, "POST", "/api/v1/organisations", map[string]string{"name": "Token Lab", "slug": "token-lab"}, &org, 201)
	drillJSON(t, admin, "POST", "/api/v1/organisations/"+org.ID+"/projects", map[string]string{"name": "Project", "slug": "project"}, &project, 201)
	var repo struct {
		ID     string
		Remote string `json:"lore_remote_name"`
	}
	drillJSON(t, admin, "POST", "/api/v1/projects/"+project.ID+"/repos", map[string]any{
		"slug": "token-policy", "visibility": "private", "initialize_readme": true,
	}, &repo, 201)
	path := "/api/v1/repos/" + repo.ID + "/access-tokens"
	type issued struct {
		ID, Token string
		ExpiresAt string `json:"expires_at"`
	}
	create := func(days int, mode string) issued {
		t.Helper()
		var tok issued
		drillJSON(t, admin, "POST", path, map[string]any{"name": "fixture", "expires_in_days": days, "mode": mode}, &tok, 201)
		if tok.Token == "" || tok.ID == "" {
			t.Fatal("issuer returned no credential metadata")
		}
		return tok
	}
	before := create(30, "read")
	const config = "/api/v1/admin/configuration"
	var initial instanceconfig.Snapshot
	drillJSON(t, admin, "GET", config, nil, &initial, 200)
	drillJSON(t, admin, "PATCH", config, map[string]any{"revision": initial.Revision, "changes": map[string]any{
		instanceconfig.RepositoryTokenMaxDaysKey: 1,
	}}, nil, 200)
	for _, mode := range []string{"read", "mirror_write"} {
		status, body := admin.request(t, http.MethodPost, path, map[string]any{"name": "must fail", "expires_in_days": 2, "mode": mode})
		if status != 422 || !strings.Contains(string(body), "instance maximum") {
			t.Fatalf("%s failed to enforce limit: status %d (body omitted)", mode, status)
		}
	}
	current := create(1, "read")
	_ = create(1, "mirror_write")
	var listing struct {
		Tokens    []issued
		MaxExpiry int `json:"max_expiry_days"`
	}
	drillJSON(t, admin, "GET", path, nil, &listing, 200)
	if listing.MaxExpiry != 1 || len(listing.Tokens) != 3 {
		t.Fatalf("unexpected listing metadata (limit=%d, tokens=%d)", listing.MaxExpiry, len(listing.Tokens))
	}
	for _, row := range listing.Tokens {
		if row.Token != "" || row.ID == before.ID && row.ExpiresAt != before.ExpiresAt {
			t.Fatal("listing leaked credentials or shortened the pre-existing token")
		}
	}
	remote, ca := site.loreURL+"/"+repo.Remote, filepath.Join(site.lore, "tls", "ca.crt")
	for _, item := range []struct {
		name string
		tok  issued
	}{{"existing", before}, {"new", current}} {
		home, clone := filepath.Join(site.root, item.name+"-home"), filepath.Join(site.root, item.name+"-clone")
		e2eLoreLogin(t, cli, site.root, home, ca, site.webURL, remote, item.tok.Token)
		e2eLoreRun(t, cli, site.root, home, ca, "clone", remote, clone)
		if _, err := os.Stat(filepath.Join(clone, "README.md")); err != nil {
			t.Fatalf("native scoped clone did not return repository content: %v", err)
		}
	}
}
