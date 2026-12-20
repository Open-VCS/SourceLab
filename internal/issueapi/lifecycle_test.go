package issueapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestIssueLifecycleAuthorshipGrantsCloseButNotDelete(t *testing.T) {
	st, seed := newIssueTestStore(t)
	const creator = "creator-1"
	insertIssueCollaborator(t, st, seed.repository, creator, "write")
	mux := http.NewServeMux()
	Register(mux, st.db, func(*http.Request) (string, error) { return creator, nil })
	endpoint := "/api/v1/repos/" + seed.repository + "/issues"
	created := requestWith(t, mux, http.MethodPost, endpoint, `{"title":"Dispose this fixture","body":""}`)
	if created.Code != http.StatusCreated {
		t.Fatalf("create: %d: %s", created.Code, created.Body)
	}
	var issue issueDTO
	if err := json.Unmarshal(created.Body.Bytes(), &issue); err != nil {
		t.Fatal(err)
	}
	path := endpoint + "/" + issue.ID
	check := func(wantState string, wantDelete bool) {
		t.Helper()
		rec := requestWith(t, mux, http.MethodGet, path, "")
		var got issueDTO
		if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &got) != nil ||
			got.State != wantState || got.CanClose == nil || !*got.CanClose || got.CanDelete == nil || *got.CanDelete != wantDelete {
			t.Fatalf("creator capability: want state=%s close=true delete=%t, got HTTP %d: %s", wantState, wantDelete, rec.Code, rec.Body)
		}
	}
	check("open", false)
	// Once the author has only read access, close/reopen comes from
	// authorship alone. Neither this nor the original write grant permits deletion.
	setRole := func(role string) {
		t.Helper()
		if _, err := st.db.ExecContext(t.Context(), "UPDATE repository_collaborators SET role = ? WHERE repository_id = ? AND user_id = ?", role, seed.repository, creator); err != nil {
			t.Fatal(err)
		}
	}
	setRole("read")
	check("open", false)
	if rec := requestWith(t, mux, http.MethodPost, path+"/close", ""); rec.Code != http.StatusOK {
		t.Fatalf("creator close: %d: %s", rec.Code, rec.Body)
	}
	check("closed", false)
	if rec := requestWith(t, mux, http.MethodPost, path+"/reopen", ""); rec.Code != http.StatusOK {
		t.Fatalf("creator reopen: %d: %s", rec.Code, rec.Body)
	}
	if rec := requestWith(t, mux, http.MethodDelete, path, ""); rec.Code != http.StatusForbidden {
		t.Fatalf("creator without administration grant: %d: %s", rec.Code, rec.Body)
	}
	check("open", false)
	setRole("admin")
	check("open", true)
	if rec := requestWith(t, mux, http.MethodDelete, path, ""); rec.Code != http.StatusNoContent {
		t.Fatalf("creator with independent administration grant: %d: %s", rec.Code, rec.Body)
	}
	if rec := requestWith(t, mux, http.MethodGet, path, ""); rec.Code != http.StatusNotFound {
		t.Fatalf("deleted issue: %d: %s", rec.Code, rec.Body)
	}
}

// Exercise the real store through the registered HTTP routes. The caller
// resolver is a fixture; session and CSRF behavior is covered by the app tests.
func TestIssueLifecycleActionPermissions(t *testing.T) {
	st, seed := newIssueTestStore(t)
	const creator = "creator-1"
	insertIssueCollaborator(t, st, seed.repository, creator, "write")
	insertIssueCollaborator(t, st, seed.repository, "contributor-1", "write")
	insertIssueCollaborator(t, st, seed.repository, "delegate-1", "admin")
	insertIssueCollaborator(t, st, seed.repository, "reader-1", "read")
	mustExec := func(statement string, args ...any) {
		t.Helper()
		if _, err := st.db.ExecContext(t.Context(), statement, args...); err != nil {
			t.Fatal(err)
		}
	}
	for _, role := range []string{"maintainer", "reporter"} {
		mustExec("INSERT INTO memberships (id, team_id, user_id, role, created_at) VALUES (?, ?, ?, ?, '2026-12-01')",
			role, seed.orgID, role+"-1", role)
	}
	mustExec("INSERT INTO users (id, username, email, is_admin, created_at) VALUES (?, ?, ?, TRUE, '2026-12-01')",
		"instance-admin", "global-admin", "admin@example.test")
	mux := http.NewServeMux()
	var caller string
	Register(mux, st.db, func(*http.Request) (string, error) { return caller, nil })
	endpoint := "/api/v1/repos/" + seed.repository + "/issues"
	fixture := func(t *testing.T) string {
		t.Helper()
		item, err := st.createIssue(t.Context(), seed.repository, creator, "Disposable issue", "", issueCreateOptions{})
		if err != nil {
			t.Fatal(err)
		}
		return endpoint + "/" + item.ID
	}
	mustExec("UPDATE repositories SET visibility = 'public' WHERE id = ?", seed.repository)
	for _, tc := range []struct {
		name, actor   string
		close, delete bool
	}{
		{"creator", creator, true, false},
		{"owner of repository only", "repo-owner-1", true, true},
		{"owner of team only", "owner-1", true, true},
		{"instance administrator without repo role", "instance-admin", true, true},
		{"existing delegated repo administrator", "delegate-1", true, true},
		{"existing delegated team maintainer", "maintainer-1", true, true},
		{"existing contributor can close but not delete another author's issue", "contributor-1", true, false},
		{"existing reporter close rights preserved", "reporter-1", true, false},
		{"reader", "reader-1", false, false},
		{"guest", "guest-1", false, false},
		{"unrelated visitor", "unrelated", false, false},
		{"anonymous viewer", "", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := fixture(t)
			caller = tc.actor
			check := func(rec *httptest.ResponseRecorder, wantState string, status int) {
				t.Helper()
				if rec.Code != status {
					t.Fatalf("HTTP %d, want %d: %s", rec.Code, status, rec.Body)
				}
				if rec.Code != http.StatusOK {
					return
				}
				var got issueDTO
				if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
					t.Fatal(err)
				}
				if got.CanClose == nil || *got.CanClose != tc.close || got.CanDelete == nil || *got.CanDelete != tc.delete || got.State != wantState {
					t.Fatalf("inconsistent actions or state in %s", rec.Body)
				}
			}
			read := requestWith(t, mux, http.MethodGet, path, "")
			check(read, "open", http.StatusOK)
			if read.Header().Get("Cache-Control") != "private, no-store" {
				t.Fatal("viewer-specific actions must not be shared or cached")
			}
			closeStatus, deleteStatus := http.StatusForbidden, http.StatusForbidden
			if tc.actor == "" {
				closeStatus, deleteStatus = http.StatusUnauthorized, http.StatusUnauthorized
			}
			if tc.close {
				closeStatus = http.StatusOK
			}
			if tc.delete {
				deleteStatus = http.StatusNoContent
			}
			check(requestWith(t, mux, http.MethodPost, path+"/close", ""), "closed", closeStatus)
			check(requestWith(t, mux, http.MethodPost, path+"/reopen", ""), "open", closeStatus)
			check(requestWith(t, mux, http.MethodDelete, path, ""), "", deleteStatus)
			readStatus := http.StatusOK
			if tc.delete {
				readStatus = http.StatusNotFound
			}
			check(requestWith(t, mux, http.MethodGet, path, ""), "open", readStatus)
		})
	}

	path := fixture(t)
	caller = "instance-admin"
	mustExec("UPDATE repositories SET visibility = 'private' WHERE id = ?", seed.repository)
	for _, action := range []struct{ method, suffix string }{
		{http.MethodGet, ""},
		{http.MethodPost, "/close"},
		{http.MethodDelete, ""},
	} {
		if got := requestWith(t, mux, action.method, path+action.suffix, ""); got.Code != http.StatusForbidden {
			t.Fatalf("private repository without visibility: %s %d %s", action.method, got.Code, got.Body)
		}
	}

	// A creator who can still read their issue does not need a write grant.
	caller = creator
	mustExec("UPDATE repository_collaborators SET role = 'read' WHERE user_id = ?", creator)
	if got := requestWith(t, mux, http.MethodPost, path+"/close", ""); got.Code != http.StatusOK {
		t.Fatalf("creator with retained view: %d %s", got.Code, got.Body)
	}
	mustExec("UPDATE repositories SET archived = TRUE WHERE id = ?", seed.repository)
	for _, actor := range []string{creator, "repo-owner-1", "owner-1"} {
		caller = actor
		for _, action := range []struct{ method, suffix, body string }{
			{http.MethodPost, "/reopen", ""},
			{http.MethodDelete, "", ""},
			{http.MethodPatch, "", `{"title":"No edit","body":"","state":"open"}`},
		} {
			if got := requestWith(t, mux, action.method, path+action.suffix, action.body); got.Code != http.StatusForbidden {
				t.Fatalf("archived %s %s: %d %s", actor, action.method, got.Code, got.Body)
			}
		}
	}
}

func TestIssueLifecycleRequiresMatchingRepository(t *testing.T) {
	st, seed := newIssueTestStore(t)
	const otherRepo = "00000000-0000-4000-8000-000000000040"
	insertIssueRepository(t, st, seed, otherRepo, "private")
	const owner = "repo-owner-1" // owns both repositories
	item, err := st.createIssue(t.Context(), seed.repository, owner, "Keep this issue", "Original body", issueCreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	Register(mux, st.db, func(*http.Request) (string, error) { return owner, nil })
	wrong := "/api/v1/repos/" + otherRepo + "/issues/" + item.ID
	for _, action := range []struct{ method, suffix, body string }{
		{http.MethodPost, "/close", ""},
		{http.MethodPost, "/reopen", ""},
		{http.MethodPatch, "", `{"title":"Wrong repository","body":"","state":"closed"}`},
		{http.MethodDelete, "", ""},
	} {
		if got := requestWith(t, mux, action.method, wrong+action.suffix, action.body); got.Code != http.StatusNotFound {
			t.Fatalf("%s %s: %d %s", action.method, action.suffix, got.Code, got.Body)
		}
	}
	actual, err := st.getIssue(t.Context(), item.ID, owner)
	if err != nil || actual.Title != item.Title || actual.Body != item.Body || actual.State != "open" {
		t.Fatalf("issue changed through a mismatched repository route: %+v; %v", actual, err)
	}
}
