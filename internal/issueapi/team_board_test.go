package issueapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
)

func TestTeamIssueBoardReadsLiveScopedRepositoryCards(t *testing.T) {
	s, seed := newIssueTestStore(t)
	const now = "2026-12-14T00:00:00Z"
	exec := func(q string, args ...any) {
		t.Helper()
		if err := s.orm.Exec(q, args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	repo := func(project, slug, visibility string) string {
		id := uuid.NewString()
		exec("INSERT INTO repositories(id,project_id,owner_id,slug,name,visibility,created_at) VALUES(?,?,?,?,?,?,?)", id, project, "repo-owner-1", slug, slug, visibility, now)
		return id
	}
	card := func(repository, title, lane string, position int) string {
		id := uuid.NewString()
		exec("INSERT INTO issues(id,repository_id,author_id,title,body,state,created_at) VALUES(?,?,?,?,'','open',?)", id, repository, "owner-1", title, now)
		exec("INSERT INTO issue_board_cards(repository_id,issue_id,lane,position) VALUES(?,?,?,?)", repository, id, lane, position)
		return id
	}
	public := repo(seed.projectID, "public", "public")
	hidden := repo(seed.projectID, "hidden", "public")
	detached := repo(seed.projectID, "detached", "public")
	exec("UPDATE repositories SET issues_enabled=FALSE WHERE id=?", hidden)
	exec("UPDATE repositories SET provisioning_state='pending' WHERE id=?", detached)
	otherTeam, otherProject := uuid.NewString(), uuid.NewString()
	exec("INSERT INTO teams(id,slug,name,created_at) VALUES(?,?,?,?)", otherTeam, "other", "Other", now)
	exec("INSERT INTO projects(id,team_id,slug,name,created_at) VALUES(?,?,?,?,?)", otherProject, otherTeam, "other", "Other", now)
	remote := repo(otherProject, "remote", "public")
	first := card(seed.repository, "Private card", "done", 1)
	second := card(public, "Visible card", "todo", 2)
	card(hidden, "Disabled issue", "todo", 1)
	card(detached, "Provisioning issue", "todo", 1)
	card(remote, "Other team issue", "todo", 1)
	mux := http.NewServeMux()
	registerTeamIssueBoard(mux, s, func(r *http.Request) (string, error) { return r.Header.Get("X-Test-User"), nil })
	call := func(user, params string, status int) teamBoardPage {
		t.Helper()
		req := httptest.NewRequest("GET", "/api/v1/teams/"+seed.orgID+"/issue-board"+params, nil)
		req.Header.Set("X-Test-User", user)
		out := httptest.NewRecorder()
		mux.ServeHTTP(out, req)
		if out.Code != status || out.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatalf("team board %s %s: %d %s", user, params, out.Code, out.Body)
		}
		if status != 200 {
			return teamBoardPage{}
		}
		var result teamBoardPage
		if err := json.Unmarshal(out.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	call("", "", 401)
	call("repo-owner-1", "", 404)
	call("owner-1", "?page=10001", 400)
	result := call("owner-1", "", 200)
	if len(result.Cards) != 2 || result.Cards[0].IssueID != first || result.Cards[1].IssueID != second || result.Cards[0].Lane != "done" || result.Cards[1].RepositoryOwner != "repo-owner" || result.Cards[1].RepositorySlug != "public" {
		t.Fatalf("wrong aggregate: %+v", result)
	}
	exec("INSERT INTO users(id,username,email,created_at) VALUES(?,?,?,?)", "invalid-role", "invalid-role", "invalid-role@example.test", now)
	exec("INSERT INTO memberships(id,team_id,user_id,role,created_at) VALUES(?,?,?,?,?)", uuid.NewString(), seed.orgID, "invalid-role", "unknown", now)
	if got := call("invalid-role", "", 200); len(got.Cards) != 1 || got.Cards[0].IssueID != second {
		t.Fatalf("membership bypassed repository issue authorization: %+v", got)
	}
	exec("UPDATE repositories SET owner_id='owner-1' WHERE id=?", public)
	if got := call("owner-1", "", 200).Cards[1]; got.RepositoryOwner != "owner" {
		t.Fatalf("stale URL after ownership change: %+v", got)
	}
	exec("UPDATE repositories SET project_id=? WHERE id=?", otherProject, seed.repository)
	if got := call("owner-1", "", 200); len(got.Cards) != 1 || got.Cards[0].IssueID != second {
		t.Fatalf("transferred card leaked: %+v", got)
	}
	for i := 3; i <= teamBoardPageSize+2; i++ {
		card(public, "Page card", "todo", i)
	}
	firstPage, nextPage := call("owner-1", "?page=1", 200), call("owner-1", "?page=2", 200)
	if len(firstPage.Cards) != teamBoardPageSize || !firstPage.HasMore || len(nextPage.Cards) != 1 || nextPage.HasMore {
		t.Fatalf("wrong paging: %d %t / %d %t", len(firstPage.Cards), firstPage.HasMore, len(nextPage.Cards), nextPage.HasMore)
	}
	exec("UPDATE users SET suspended=TRUE WHERE id='owner-1'")
	call("owner-1", "", 404)
	exec("UPDATE users SET suspended=FALSE WHERE id='owner-1'")
	exec("DELETE FROM memberships WHERE team_id=? AND user_id='owner-1'", seed.orgID)
	call("owner-1", "", 404)
}
