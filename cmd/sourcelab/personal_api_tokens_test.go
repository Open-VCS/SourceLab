package main

import (
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/opaquebearer"
	"github.com/Open-VCS/SourceLab/internal/personalapi"
	"github.com/google/uuid"
)

const personalTokenPath = "/api/v1/auth/personal-api-tokens"

func personalFixtureData(t *testing.T, db *sql.DB, owner string) (repo, issue string) {
	t.Helper()
	team, project := uuid.NewString(), uuid.NewString()
	repo, issue = uuid.NewString(), uuid.NewString()
	const created = "2026-12-01T00:00:00Z"
	run := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	run("INSERT INTO teams(id,slug,name,created_at) VALUES (?,?,?,?)", team, "pat-"+team, "PAT examples", created)
	run("INSERT INTO projects(id,team_id,slug,name,created_at) VALUES (?,?,?,?,?)", project, team, "test", "PAT examples", created)
	run(`INSERT INTO repositories(id,project_id,storage_id,owner_id,slug,description,visibility,lore_repository_id,lore_remote_name,provisioning_state,created_at)
		VALUES(?,?,?,?,?,'private example','private',?,?,'active',?)`, repo, project, uuid.NewString(), owner, "pat-"+repo,
		strings.ReplaceAll(uuid.NewString(), "-", ""), "patowner/pat-"+repo, created)
	run("INSERT INTO issues(id,repository_id,author_id,title,body,state,created_at) VALUES(?,?,?,?,?,'open',?)",
		issue, repo, owner, "Read PAT fixture issue", "Private issue body", created)
	run(`INSERT INTO pull_requests(id,repository_id,author_id,title,description,state,source_branch,target_branch,created_at,updated_at)
		VALUES(?,?,?,?,?,'open','topic','main',?,?)`, uuid.NewString(), repo, owner, "Read PAT fixture PR", " Private PR description", created, created)
	return repo, issue
}

func TestPersonalAPITokenReadBoundaries(t *testing.T) {
	srv, manager, db := serveWebPolicyFixture(t, "")
	setRequireAuthentication(t, db, true)
	admin, owner, other := newSessionClient(t, srv.URL), newSessionClient(t, srv.URL), newSessionClient(t, srv.URL)
	const password = "disposable-fixture-password"
	adminID := admin.register(t, "patadmin", "admin@pat.fixture", password)
	ownerID := owner.register(t, "patowner", "owner@pat.fixture", password)
	other.register(t, "patother", "other@pat.fixture", password)
	repo, issue := personalFixtureData(t, db, ownerID)
	wrong, wrongIssue := personalFixtureData(t, db, ownerID)
	base := "/api/v1/repos/" + repo
	visitor := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	read := func(token, method, path string, want int) string {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), method, srv.URL+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		res, err := visitor.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		body, err := io.ReadAll(res.Body)
		if err != nil {
			t.Fatal(err)
		}
		if res.StatusCode != want {
			t.Fatalf("%s %s gave %d, want %d: %s", method, path, res.StatusCode, want, body)
		}
		if strings.Contains(string(body), token) || res.Header.Get("Set-Cookie") != "" ||
			res.Header.Get("Cache-Control") != "private, no-store" {
			t.Fatal("bearer response did not preserve the token and cookie boundary")
		}
		return string(body)
	}
	type issued struct{ ID, Token string }
	create := func(c *sessionClient, grants []string, want int) (id, token string) {
		t.Helper()
		var result issued
		drillJSON(t, c, "POST", personalTokenPath, map[string]any{
			"name": "reporting fixture", "repository_id": repo, "scopes": grants, "expires_in_days": 1,
		}, &result, want)
		if want == 201 && (!opaquebearer.ValidID(result.ID) || !strings.HasPrefix(result.Token, personalapi.Prefix)) {
			t.Fatal("response omitted a one-time secret or ID")
		}
		return result.ID, result.Token
	}
	// The normal browser management routes still require a session and CSRF.
	saved := owner.csrf
	owner.csrf = ""
	create(owner, []string{"repository:read"}, 403)
	owner.csrf = saved
	create(owner, []string{"repository:read", "repository:read"}, 422)
	create(owner, []string{"repository:write"}, 422)
	create(other, []string{"repository:read"}, 404)

	id, header := create(owner, []string{"repository:read"}, 201)
	_, issues := create(owner, []string{"issues:read"}, 201)
	_, pulls := create(owner, []string{"pull_requests:read"}, 201)
	var digest string
	if err := db.QueryRow("SELECT digest FROM personal_api_tokens WHERE id=?", id).Scan(&digest); err != nil ||
		digest == header || !opaquebearer.Matches(header, digest) {
		t.Fatal("credential was not stored as a digest")
	}
	code, list := owner.request(t, "GET", personalTokenPath, nil)
	if code != 200 || !strings.Contains(string(list), id) || strings.Contains(string(list), digest) || strings.Contains(string(list), header) {
		t.Fatal("management listing did not keep its secret boundary")
	}
	origin := owner.url.Scheme + "://" + owner.url.Host
	req, err := http.NewRequestWithContext(t.Context(), "POST", origin+personalTokenPath, strings.NewReader(`{"name":"bad origin"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "https://another.fixture")
	req.Header.Set("X-CSRF-Token", owner.csrf)
	rsp, err := owner.http.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	rsp.Body.Close()
	if rsp.StatusCode != 403 {
		t.Fatalf("unexpected cross-origin management status %d", rsp.StatusCode)
	}

	for _, item := range []struct{ token, path, contains string }{
		{header, base, "private example"},
		{issues, base + "/issues?q=fixture%20issue&page=1", "Read PAT fixture issue"},
		{issues, base + "/issues/" + issue, "Private issue body"},
		{pulls, base + "/pulls?q=fixture%20PR&page=1", "Read PAT fixture PR"},
	} {
		if got := read(item.token, "GET", item.path, 200); !strings.Contains(got, item.contains) || strings.Contains(got, "can_delete") {
			t.Fatalf("expected read-only result for %s", item.path)
		}
	}
	read(header, "GET", base+"/issues", 401)
	read(issues, "GET", base, 401)
	read(issues, "GET", base+"/pulls", 401)
	read(pulls, "GET", base+"/issues", 401)
	read(issues, "GET", base+"/issues/"+wrongIssue, 404)
	read(header, "GET", "/api/v1/repos/"+wrong, 401)
	read(header, "GET", base+"/metadata", 401)
	read(header, "GET", base+"/tree", 401)
	read(header, "GET", "/api/v1/auth/me", 401)
	read(header, "GET", personalTokenPath, 401)
	read(header, "GET", "/dashboard", 401)
	read(issues, "POST", base+"/issues", 401)
	read(issues, "PATCH", base+"/issues/"+issue, 401)
	read(issues, "DELETE", base+"/issues/"+issue, 401)
	drillJSON(t, other, "DELETE", personalTokenPath+"/"+id, nil, nil, 404)

	run := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	run("UPDATE repositories SET issues_enabled=FALSE,pulls_enabled=FALSE WHERE id=?", repo)
	read(issues, "GET", base+"/issues", 404)
	read(issues, "GET", base+"/issues/"+issue, 404)
	read(pulls, "GET", base+"/pulls", 404)
	read(header, "GET", base, 200)
	run("UPDATE repositories SET issues_enabled=TRUE,pulls_enabled=TRUE WHERE id=?", repo)

	run("UPDATE repositories SET owner_id=? WHERE id=?", adminID, repo)
	read(header, "GET", base, 404)
	read(pulls, "GET", base+"/pulls", 404)
	read(issues, "GET", base+"/issues", 404)
	run("UPDATE repositories SET owner_id=? WHERE id=?", ownerID, repo)

	if _, err := manager.Update(manager.Snapshot().Revision, map[string]json.RawMessage{
		instanceconfig.WebPolicyRequiredKey: json.RawMessage("true"),
		instanceconfig.WebPolicyMarkdownKey: json.RawMessage(`"# Version one"`),
	}); err != nil {
		t.Fatal(err)
	}
	read(header, "GET", base, 403)
	drillJSON(t, owner, "POST", "/api/v1/auth/terms", map[string]any{
		"accepted": true, "revision": manager.WebPolicy().Revision,
	}, nil, 204)
	read(header, "GET", base, 200)
	if _, err := manager.Update(manager.Snapshot().Revision, map[string]json.RawMessage{
		instanceconfig.WebPolicyMarkdownKey: json.RawMessage(`"# Version two"`),
	}); err != nil {
		t.Fatal(err)
	}
	read(header, "GET", base, 403)
	for _, client := range []*sessionClient{owner, admin} {
		drillJSON(t, client, "POST", "/api/v1/auth/terms", map[string]any{
			"accepted": true, "revision": manager.WebPolicy().Revision,
		}, nil, 204)
	}
	read(header, "GET", base, 200)

	drillJSON(t, owner, "DELETE", personalTokenPath+"/"+id, nil, nil, 204)
	drillJSON(t, owner, "DELETE", personalTokenPath+"/"+id, nil, nil, 204)
	read(header, "GET", base, 401)
	var creation, revocation int
	if err := db.QueryRow("SELECT COUNT(*) FROM repository_audit_events WHERE repository_id=? AND actor_id=? AND action='create_personal_api_token'", repo, ownerID).Scan(&creation); err != nil || creation != 3 {
		t.Fatalf("creation audit count %d: %v", creation, err)
	}
	if err := db.QueryRow("SELECT COUNT(*) FROM repository_audit_events WHERE repository_id=? AND actor_id=? AND action='revoke_personal_api_token'", repo, ownerID).Scan(&revocation); err != nil || revocation != 1 {
		t.Fatalf("revocation audit count %d: %v", revocation, err)
	}
	expiredID, expired := create(owner, []string{"repository:read"}, 201)
	run("UPDATE personal_api_tokens SET expires_at=1 WHERE id=?", expiredID)
	read(expired, "GET", base, 401)
	drillJSON(t, admin, "PATCH", "/api/v1/admin/users/"+ownerID, map[string]bool{"suspended": true}, nil, 200)
	read(issues, "GET", base+"/issues", 401)
	drillJSON(t, admin, "PATCH", "/api/v1/admin/users/"+ownerID, map[string]bool{"suspended": false}, nil, 200)
	read(pulls, "GET", base+"/pulls", 401)
}

func TestPersonalAPITokensInBrowser(t *testing.T) {
	web := os.Getenv("SOURCELAB_TEST_PERSONAL_API_WEB_DIR")
	if web == "" {
		t.Skip("requires built SourceLab frontend and Chromium")
	}
	srv, _, db := serveWebPolicyFixture(t, web)
	account := newSessionClient(t, srv.URL)
	user := account.register(t, "patowner", "owner@pat.fixture", "disposable-fixture-password")
	repo, _ := personalFixtureData(t, db, user)
	setRequireAuthentication(t, db, true)
	script := filepath.Join("..", "..", "apps", "web", "scripts", "personal-api-tokens-browser.mjs")
	cmd := exec.CommandContext(t.Context(), "node", script, srv.URL, repo)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("personal API token workflow in Chromium: %v\n%s", err, output)
	} else {
		t.Logf("%s", output)
	}
}
