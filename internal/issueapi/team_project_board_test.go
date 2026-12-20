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

func TestTeamProjectBoardEditsStayIndependentAndScoped(t *testing.T) {
	s, seed := newIssueTestStore(t)
	const now = "2026-12-14T00:00:00Z"
	exec := func(q string, args ...any) {
		t.Helper()
		if err := s.orm.Exec(q, args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	exec("INSERT INTO users(id,username,email,created_at) VALUES(?,?,?,?)", "guest-1", "guest", "guest@example.test", now)
	first, second, other, otherProject, otherTeam := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	exec("INSERT INTO teams(id,slug,name,created_at) VALUES(?,?,?,?)", otherTeam, "other", "Other", now)
	exec("INSERT INTO projects(id,team_id,slug,name,created_at) VALUES(?,?,?,?,?)", otherProject, otherTeam, "other", "Other", now)
	exec("INSERT INTO repositories(id,project_id,owner_id,slug,name,visibility,created_at) VALUES(?,?,?,?,?,'public',?)", other, otherProject, "owner-1", "other", "Other", now)
	secondRepo := uuid.NewString()
	exec("INSERT INTO repositories(id,project_id,owner_id,slug,name,visibility,created_at) VALUES(?,?,?,?,?,'private',?)", secondRepo, seed.projectID, "repo-owner-1", "second", "Second", now)
	foreign := uuid.NewString()
	for _, p := range [][3]string{{first, seed.repository, "First"}, {second, secondRepo, "Second"}, {foreign, other, "Foreign"}} {
		exec("INSERT INTO issues(id,repository_id,author_id,title,body,state,created_at) VALUES(?,?,?,?,'','open',?)", p[0], p[1], "owner-1", p[2], now)
	}
	exec("INSERT INTO issue_board_cards(repository_id,issue_id,lane,position) VALUES(?,?,'todo',1)", seed.repository, first)

	mux := http.NewServeMux()
	registerTeamProjectBoard(mux, s, func(r *http.Request) (string, error) { return r.Header.Get("X-Test-User"), nil })
	call := func(actor, method string, body any, status int) teamProjectBoardView {
		t.Helper()
		reqBody, _ := json.Marshal(body)
		req := httptest.NewRequest(method, "/api/v1/teams/"+seed.orgID+"/project-board", bytes.NewReader(reqBody))
		req.Header.Set("X-Test-User", actor)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		if w.Code != status || w.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatalf("%s %s: %d %s", method, actor, w.Code, w.Body)
		}
		var out teamProjectBoardView
		if status == 200 {
			if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
				t.Fatal(err)
			}
		}
		return out
	}
	edit := func(actor string, revision int64, op, id, lane string, status int) teamProjectBoardView {
		t.Helper()
		return call(actor, http.MethodPatch, boardChange{Revision: &revision, Operation: op, IssueID: id, Lane: lane}, status)
	}
	call("", http.MethodGet, nil, 401)
	call("repo-owner-1", http.MethodGet, nil, 404)
	empty := call("guest-1", http.MethodGet, nil, 200)
	if empty.CanEdit || empty.Revision != 0 || len(empty.Cards) != 0 {
		t.Fatalf("unexpected empty board: %+v", empty)
	}
	edit("guest-1", 0, "add", first, "done", 403)
	edit("owner-1", 0, "add", foreign, "todo", 404)
	edit("owner-1", 0, "add", first, "done", 200)
	edit("owner-1", 0, "add", second, "todo", 409)
	edit("owner-1", 1, "add", first, "done", 409)
	result := edit("owner-1", 1, "add", second, "in_progress", 200)
	if !result.CanEdit || len(result.Cards) != 2 || result.Revision != 2 {
		t.Fatalf("unexpected aggregate: %+v", result)
	}
	moved := edit("owner-1", 2, "move", first, "in_progress", 200)
	if len(moved.Cards) != 2 || moved.Cards[1].IssueID != first || moved.Cards[1].Lane != "in_progress" {
		t.Fatalf("move did not persist: %+v", moved)
	}
	var lane string
	if err := s.orm.Raw("SELECT lane FROM issue_board_cards WHERE issue_id=?", first).Row().Scan(&lane); err != nil || lane != "todo" {
		t.Fatalf("source repository board changed: %q %v", lane, err)
	}
	exec("UPDATE repositories SET issues_enabled=FALSE WHERE id=?", secondRepo)
	result = call("guest-1", http.MethodGet, nil, 200)
	if len(result.Cards) != 1 || result.Cards[0].IssueID != first {
		t.Fatalf("disabled issue leaked: %+v", result)
	}
	edit("owner-1", 3, "move", second, "done", 404)
	exec("UPDATE repositories SET project_id=? WHERE id=?", otherProject, seed.repository)
	result = call("guest-1", http.MethodGet, nil, 200)
	if len(result.Cards) != 0 {
		t.Fatalf("transferred issue leaked: %+v", result)
	}
	exec("UPDATE repositories SET project_id=? WHERE id=?", seed.projectID, seed.repository)
	edit("owner-1", 3, "remove", first, "", 200)
	candidates, err := s.searchTeamProjectIssues(t.Context(), seed.orgID, "owner-1", "First")
	if err != nil || len(candidates) != 1 || candidates[0].IssueID != first {
		t.Fatalf("unexpected issue search: %+v %v", candidates, err)
	}
	if _, err := s.searchTeamProjectIssues(t.Context(), seed.orgID, "guest-1", "First"); err != errProjectBoardOwner {
		t.Fatalf("guest finder: %v", err)
	}
	candidates, err = s.searchTeamProjectIssues(t.Context(), seed.orgID, "owner-1", "Foreign")
	if err != nil || len(candidates) != 0 {
		t.Fatalf("foreign issue search: %+v %v", candidates, err)
	}

	start := make(chan struct{})
	finishes := make(chan error, 2)
	for range 2 {
		go func() {
			<-start
			r := int64(4)
			finishes <- s.changeTeamProjectBoard(t.Context(), seed.orgID, "owner-1", boardChange{Revision: &r, Operation: "add", IssueID: first, Lane: "todo"})
		}()
	}
	close(start)
	var success, stale int
	for range 2 {
		err := <-finishes
		if err == nil {
			success++
		} else if errors.Is(err, errBoardChanged) {
			stale++
		} else {
			t.Fatal(err)
		}
	}
	if success != 1 || stale != 1 {
		t.Fatalf("concurrent edits: %d committed, %d stale", success, stale)
	}

	// Stop counting hidden placements only after an explicit current owner
	// request. A role change is checked against the same edit fence.
	visible := call("owner-1", http.MethodGet, nil, 200)
	if visible.Unavailable != 1 || len(visible.Cards) != 1 {
		t.Fatalf("owner capacity incorrect: %+v", visible)
	}
	if guest := call("guest-1", http.MethodGet, nil, 200); guest.Unavailable != 0 {
		t.Fatalf("hidden count visible to reader: %+v", guest)
	}
	edit("guest-1", 5, "remove_unavailable", "", "", 403)
	edit("owner-1", 4, "remove_unavailable", "", "", 409)
	if pruned := edit("owner-1", 5, "remove_unavailable", "", "", 200); pruned.Unavailable != 0 || len(pruned.Cards) != 1 || pruned.Revision != 6 {
		t.Fatalf("unexpected prune: %+v", pruned)
	}
	var untouched int
	if err := s.orm.Raw("SELECT COUNT(*) FROM issues WHERE id=?", second).Row().Scan(&untouched); err != nil || untouched != 1 {
		t.Fatal("prune changed the original issue", err)
	}

	exec("UPDATE users SET suspended=TRUE WHERE id='owner-1'")
	edit("owner-1", 6, "add", first, "todo", 403)
	exec("UPDATE users SET suspended=FALSE WHERE id='owner-1'")
	exec("UPDATE memberships SET role='guest' WHERE team_id=? AND user_id='owner-1'", seed.orgID)
	exec("UPDATE memberships SET role='owner' WHERE team_id=? AND user_id='guest-1'", seed.orgID)
	edit("owner-1", 6, "remove", first, "", 403)
	if afterTransfer := edit("guest-1", 6, "remove", first, "", 200); len(afterTransfer.Cards) != 0 || afterTransfer.Revision != 7 {
		t.Fatalf("new owner cannot edit existing board: %+v", afterTransfer)
	}

}
