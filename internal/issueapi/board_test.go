package issueapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
)

func TestIssueBoardOrderingIsolationAndWriteFences(t *testing.T) {
	s, seed := newIssueTestStore(t)
	ctx := t.Context()
	stamp := "2026-12-08T12:00:00Z"
	exec := func(q string, args ...any) {
		t.Helper()
		if err := s.orm.WithContext(ctx).Exec(q, args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	exec("ALTER TABLE users ADD COLUMN suspended BOOLEAN NOT NULL DEFAULT FALSE")
	for _, id := range []string{"boardwriter", "boardreader", "boardoutsider"} {
		exec("INSERT INTO users(id,username,email,created_at) VALUES(?,?,?,?)", id, id, id+"@example.test", stamp)
	}
	for user, role := range map[string]string{"boardwriter": "write", "boardreader": "read"} {
		exec("INSERT INTO repository_collaborators(id,repository_id,user_id,role,created_at) VALUES(?,?,?,?,?)", uuid.NewString(), seed.repository, user, role, stamp)
	}
	other := uuid.NewString()
	exec("INSERT INTO repositories(id,project_id,owner_id,slug,name,created_at) VALUES(?,?,?,?,?,?)", other, seed.projectID, "owner-1", "other", "Other", stamp)
	first, second, foreign := uuid.NewString(), uuid.NewString(), uuid.NewString()
	for _, v := range []struct{ id, repo, title, state string }{{first, seed.repository, "First issue", "open"}, {second, seed.repository, "Second issue", "closed"}, {foreign, other, "Other repository", "open"}} {
		exec("INSERT INTO issues(id,repository_id,author_id,title,body,state,created_at) VALUES(?,?,?,?,'',?,?)", v.id, v.repo, "owner-1", v.title, v.state, stamp)
	}
	newMux := func() *http.ServeMux {
		mux := http.NewServeMux()
		registerIssueBoard(mux, s, func(r *http.Request) (string, error) { return r.Header.Get("X-Test-User"), nil })
		return mux
	}
	mux := newMux()
	path := "/api/v1/repos/" + seed.repository + "/issue-board"
	call := func(method, user string, body any, want int) boardStatus {
		t.Helper()
		data, _ := json.Marshal(body)
		req := httptest.NewRequest(method, path, bytes.NewReader(data))
		req.Header.Set("X-Test-User", user)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("%s as %s = %d (want %d): %s", method, user, rec.Code, want, rec.Body)
		}
		var out boardStatus
		if want == 200 {
			if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
				t.Fatal(err)
			}
		}
		return out
	}
	update := func(user string, revision int64, op, id, lane string, status int) boardStatus {
		t.Helper()
		return call(http.MethodPatch, user, boardChange{Revision: &revision, Operation: op, IssueID: id, Lane: lane}, status)
	}
	call(http.MethodGet, "", nil, 404)
	call(http.MethodGet, "boardoutsider", nil, 404)
	if got := call(http.MethodGet, "boardreader", nil, 200); got.CanEdit || !got.Enabled || got.Cards == nil || len(got.Cards) != 0 || got.Revision != 0 {
		t.Fatalf("initial reader ACL/snapshot: %+v", got)
	}
	update("", 0, "add", first, "todo", 401)
	update("boardreader", 0, "add", first, "todo", 403)
	update("boardwriter", 0, "add", foreign, "todo", 409)
	if got := update("boardwriter", 0, "add", first, "todo", 200); got.Revision != 1 || len(got.Cards) != 1 || got.Cards[0].Title != "First issue" {
		t.Fatalf("first card not shown: %+v", got)
	}
	update("boardwriter", 0, "add", second, "todo", 409)
	update("boardwriter", 1, "add", first, "todo", 409)
	update("boardwriter", 1, "add", second, "todo", 200)
	if got := update("boardwriter", 2, "up", second, "", 200); len(got.Cards) != 2 || got.Cards[0].IssueID != second || got.Cards[1].Position <= got.Cards[0].Position {
		t.Fatalf("reorder not applied: %+v", got)
	}
	update("boardwriter", 3, "move", first, "done", 200)
	mux = newMux()
	got := call(http.MethodGet, "boardreader", nil, 200)
	if got.Revision != 4 || len(got.Cards) != 2 || got.Cards[0].Lane != "done" || got.Cards[0].State != "open" || got.Cards[1].State != "closed" {
		t.Fatalf("restart or issue state changed: %+v", got)
	}
	exec("UPDATE repositories SET archived=TRUE WHERE id=?", seed.repository)
	if got := call(http.MethodGet, "boardwriter", nil, 200); !got.Archived || got.CanEdit || len(got.Cards) != 2 {
		t.Fatalf("archive view: %+v", got)
	}
	update("boardwriter", 4, "remove", first, "", 409)
	exec("UPDATE repositories SET archived=FALSE,issues_enabled=FALSE WHERE id=?", seed.repository)
	if got := call(http.MethodGet, "boardreader", nil, 200); got.Enabled || len(got.Cards) != 0 {
		t.Fatalf("disabled board leaked data: %+v", got)
	}
	exec("UPDATE repositories SET issues_enabled=TRUE,visibility='public' WHERE id=?", seed.repository)
	call(http.MethodGet, "", nil, 200)

	// Skip the HTTP precheck to model a concurrent role revocation after it.
	exec("DELETE FROM repository_collaborators WHERE user_id='boardwriter'")
	version := int64(4)
	drop := boardChange{Revision: &version, Operation: "remove", IssueID: first}
	if err := s.changeBoard(ctx, seed.repository, "boardwriter", drop); !errors.Is(err, errBoardChanged) {
		t.Fatalf("SQL commit failed to fence revoked writer: %v", err)
	}
	exec("UPDATE users SET suspended=TRUE WHERE id='owner-1'")
	if err := s.changeBoard(ctx, seed.repository, "owner-1", drop); !errors.Is(err, errBoardChanged) {
		t.Fatalf("SQL commit failed to fence suspended owner: %v", err)
	}
	exec("UPDATE users SET suspended=FALSE WHERE id='owner-1'")
	update("owner-1", 4, "remove", first, "", 200)
	if err := s.deleteIssue(ctx, second, "owner-1"); err != nil {
		t.Fatal(err)
	}
	if got := call(http.MethodGet, "", nil, 200); len(got.Cards) != 0 || got.Revision != 6 {
		t.Fatalf("card survived issue deletion: %+v", got)
	}
}
