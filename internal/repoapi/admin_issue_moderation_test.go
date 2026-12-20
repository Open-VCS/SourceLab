package repoapi

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/authapi"
	"github.com/Open-VCS/SourceLab/internal/issueapi"
	"github.com/Open-VCS/SourceLab/internal/store"
	"github.com/google/uuid"
)

func TestExactAdminIssueModerationPreservesPrivateACLAndAudit(t *testing.T) {
	db, err := store.Open(t.Context(), "sqlite:"+filepath.Join(t.TempDir(), "issue-admin.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := store.Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	const origin = "https://moderation.fixture.test"
	t.Setenv("SOURCELAB_PUBLIC_URL", origin)
	mux := http.NewServeMux()
	authapi.Register(mux, db)
	caller := func(r *http.Request) (string, error) { return authapi.UserID(r, db) }
	RegisterWithCLI(mux, db, caller, &revisionFake{}, t.TempDir())
	issueMux := http.NewServeMux()
	issueapi.Register(issueMux, db, caller)
	anon := inventoryTestAccount{}
	request := func(method, path string, who inventoryTestAccount, csrf, from, body string, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Origin", from)
		r.Header.Set("Content-Type", "application/json")
		for _, cookie := range who.cookies {
			r.AddCookie(cookie)
		}
		if csrf != "" {
			r.Header.Set("X-CSRF-Token", csrf)
		}
		w := httptest.NewRecorder()
		if strings.HasPrefix(path, "/api/v1/repos/") && strings.Contains(path, "/issues/") || strings.HasPrefix(path, "/api/v1/comments/") {
			issueMux.ServeHTTP(w, r)
		} else {
			mux.ServeHTTP(w, r)
		}
		if w.Code != want {
			t.Fatalf("%s %s: %d want %d (%s)", method, path, w.Code, want, w.Body)
		}
		return w
	}
	check := func(method, path string, who inventoryTestAccount, want int) *httptest.ResponseRecorder {
		t.Helper()
		return request(method, path, who, who.csrf, origin, "", want)
	}
	register := func(name string) inventoryTestAccount {
		t.Helper()
		w := request(http.MethodPost, "/api/v1/auth/register", anon, "", origin,
			fmt.Sprintf(`{"username":%q,"email":%q,"password":"disposable-moderation-fixture-password"}`, name, name+"@fixture.test"), http.StatusCreated)
		out := decode[struct{ User struct{ ID string } }](t, w)
		who := inventoryTestAccount{id: out.User.ID, cookies: w.Result().Cookies()}
		for _, cookie := range who.cookies {
			if cookie.Name == "sourcelab_csrf" {
				who.csrf = cookie.Value
			}
		}
		if !isUUID(who.id) || who.csrf == "" {
			t.Fatal("missing account or CSRF token")
		}
		return who
	}
	admin, owner := register("issue-admin"), register("private-owner")
	execSQL := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	team, project, repo, other, issue := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	execSQL("INSERT INTO teams (id,slug,name,created_at) VALUES (?,?,?,?)", team, "tools", "Tools", nowTimestamp())
	execSQL("INSERT INTO projects (id,team_id,slug,name,created_at) VALUES (?,?,?,?,?)", project, team, "tools", "Tools", nowTimestamp())
	for i, id := range []string{repo, other} {
		execSQL("INSERT INTO repositories (id,project_id,storage_id,owner_id,slug,visibility,provisioning_state,lore_remote_name,created_at,issues_enabled) VALUES (?,?,?,?,?,'private','active',?,?,TRUE)",
			id, project, uuid.NewString(), owner.id, fmt.Sprintf("private-%d", i), "tools/"+id, nowTimestamp())
	}
	execSQL("INSERT INTO issues (id,repository_id,author_id,title,body,state,created_at) VALUES (?,?,?,'restricted issue title','restricted issue body','open',?)", issue, repo, owner.id, nowTimestamp())
	comment := uuid.NewString()
	execSQL("INSERT INTO issue_comments (id,issue_id,author_id,body,created_at) VALUES (?,?,?,'restricted issue comment',?)", comment, issue, owner.id, nowTimestamp())
	detail := "/api/v1/repos/" + repo + "/issues/" + issue
	route := func(repoID, issueID string) string {
		return "/api/v1/admin/repositories/" + repoID + "/issues/" + issueID
	}
	path := route(repo, issue)
	check(http.MethodGet, "/api/v1/repos/"+repo, admin, http.StatusNotFound)
	check(http.MethodGet, detail, admin, http.StatusForbidden)
	check(http.MethodGet, path, admin, http.StatusMethodNotAllowed)
	check(http.MethodGet, "/api/v1/admin/repositories/"+repo+"/issues", admin, http.StatusNotFound)

	for _, op := range []struct{ method, extension string }{{http.MethodPost, "/close"}, {http.MethodDelete, ""}} {
		target := path + op.extension
		check(op.method, target, anon, http.StatusUnauthorized)
		memberDenied := check(op.method, target, owner, http.StatusForbidden)
		missingDenied := check(op.method, route(repo, uuid.NewString())+op.extension, owner, http.StatusForbidden)
		if memberDenied.Body.String() != missingDenied.Body.String() {
			t.Fatal("denial distinguishes a matching private issue from a missing one")
		}
		request(op.method, target, admin, "", origin, "", http.StatusForbidden)
		request(op.method, target, admin, admin.csrf, "https://other.fixture.test", "", http.StatusForbidden)
		mismatch := check(op.method, route(other, issue)+op.extension, admin, http.StatusNotFound)
		unknown := check(op.method, route(other, uuid.NewString())+op.extension, admin, http.StatusNotFound)
		if mismatch.Body.String() != unknown.Body.String() || mismatch.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatal("cross-repository mismatch differs from a missing issue or is cacheable")
		}
		execSQL("UPDATE repositories SET archived=TRUE WHERE id=?", repo)
		check(op.method, target, admin, http.StatusNotFound)
		execSQL("UPDATE repositories SET archived=FALSE, issues_enabled=FALSE WHERE id=?", repo)
		check(op.method, target, admin, http.StatusNotFound)
		execSQL("UPDATE repositories SET issues_enabled=TRUE, provisioning_state='failed' WHERE id=?", repo)
		check(op.method, target, admin, http.StatusNotFound)
		execSQL("UPDATE repositories SET provisioning_state='active' WHERE id=?", repo)
	}
	state := func(want string) {
		t.Helper()
		var actual string
		if err := db.QueryRow("SELECT state FROM issues WHERE id=?", issue).Scan(&actual); err != nil || actual != want {
			t.Fatalf("issue state=%q, want %q (%v)", actual, want, err)
		}
	}
	state("open")
	execSQL("CREATE TRIGGER veto_exact_issue_audit BEFORE INSERT ON repository_audit_events BEGIN SELECT RAISE(ABORT, 'veto audit'); END")
	check(http.MethodPost, path+"/close", admin, http.StatusInternalServerError)
	state("open")
	check(http.MethodDelete, path, admin, http.StatusInternalServerError)
	state("open")
	execSQL("DROP TRIGGER veto_exact_issue_audit")
	for range 2 {
		w := check(http.MethodPost, route(repo, strings.ToUpper(issue))+"/close", admin, http.StatusNoContent)
		if w.Body.Len() != 0 || w.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatal("moderation exposed private response data")
		}
	}
	state("closed")
	check(http.MethodGet, detail, owner, http.StatusOK)
	check(http.MethodGet, "/api/v1/comments/"+comment, owner, http.StatusOK)
	w := check(http.MethodDelete, path, admin, http.StatusNoContent)
	if w.Body.Len() != 0 {
		t.Fatal("deletion returned private data")
	}
	check(http.MethodDelete, path, admin, http.StatusNotFound)
	check(http.MethodGet, detail, owner, http.StatusNotFound)
	check(http.MethodGet, "/api/v1/repos/"+repo, admin, http.StatusNotFound)
	var count int
	check(http.MethodGet, "/api/v1/comments/"+comment, owner, http.StatusNotFound)
	if err := db.QueryRow("SELECT count(*) FROM repository_audit_events WHERE repository_id=? AND actor_id=? AND action IN ('instance_admin_close_issue','instance_admin_delete_issue')", repo, admin.id).Scan(&count); err != nil || count != 2 {
		t.Fatalf("expected audit for each actual change exactly once: %d (%v)", count, err)
	}
	execSQL("UPDATE users SET is_admin=FALSE WHERE id=?", admin.id)
	check(http.MethodPost, path+"/close", admin, http.StatusForbidden)
	execSQL("UPDATE users SET is_admin=TRUE, suspended=TRUE WHERE id=?", admin.id)
	check(http.MethodDelete, path, admin, http.StatusForbidden)
}
