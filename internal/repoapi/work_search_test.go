package repoapi

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/listpage"
	"github.com/google/uuid"
)

func TestGlobalWorkSearchUsesLiveReadGrantsBeforePagination(t *testing.T) {
	db := newTestDB(t)
	seed := seedBase(t, db)
	public, _ := insertSearchRepository(t, db, seed, "public-one", "", "public", "active")
	second, _ := insertSearchRepository(t, db, seed, ".sourcelab", "", "public", "active")
	private, _ := insertSearchRepository(t, db, seed, "private-one", "", "private", "active")
	disabled, _ := insertSearchRepository(t, db, seed, "disabled-work", "", "public", "active")
	pending, _ := insertSearchRepository(t, db, seed, "pending-work", "", "public", "pending")
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.ExecContext(t.Context(), query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec("UPDATE repositories SET issues_enabled=FALSE,pulls_enabled=FALSE WHERE id=?", disabled)

	insert := func(repo, title, detail, date, state string, number int) (string, string) {
		t.Helper()
		issue, pull := uuid.NewString(), uuid.NewString()
		exec(`INSERT INTO issues(id,repository_id,author_id,title,body,state,created_at,work_number)
			VALUES(?,?,?,?,?,'open',?,?)`, issue, repo, seed.OwnerID, title, detail, date, number)
		exec(`INSERT INTO pull_requests(id,repository_id,author_id,title,description,state,source_branch,target_branch,created_at,updated_at,work_number,draft)
			VALUES(?,?,?,?,?,?,'topic/search-world','main',?,?,?,TRUE)`, pull, repo, seed.OwnerID, title, detail, state, date, date, number)
		return issue, pull
	}
	const term = "world %_!"
	const date = "2026-12-17T08:00:00Z"
	issueOne, pullOne := insert(public, "Public title", term+" body only", date, "open", 41)
	issueTwo, pullTwo := insert(second, "Part two: "+term, "", "2026-12-16T08:00:00Z", "merged", 1)
	insert(public, "Wildcard near miss", "world ABC!", date, "open", 42)
	insert(disabled, "Disabled "+term, "", date, "open", 1)
	insert(pending, "Pending "+term, "", date, "open", 1)
	for i := 1; i <= 30; i++ {
		insert(private, fmt.Sprintf("Unshared %02d: %s", i, term), "", "2026-12-18T08:00:00Z", "open", i)
	}
	exec(`INSERT INTO pull_requests(id,repository_id,author_id,title,description,state,source_branch,target_branch,created_at,updated_at)
		VALUES(?,?,?,?,'','deleted','old','main',?,?)`, uuid.NewString(), public, seed.OwnerID, "Deleted "+term, date, date)

	mux := newTestMux(t, db, nil, t.TempDir())
	get := func(user, kind, query string, page, status int) listpage.Result[workSearchItem] {
		t.Helper()
		path := fmt.Sprintf("/api/v1/search/work?kind=%s&q=%s&page=%d&per_page=1", kind, url.QueryEscape(query), page)
		rec := request(t, mux, http.MethodGet, path, user, nil)
		if rec.Code != status || rec.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatalf("GET %s: status=%d headers=%v body=%s", path, rec.Code, rec.Header(), rec.Body)
		}
		if strings.Contains(rec.Body.String(), "body only") || strings.Contains(rec.Body.String(), "Deleted") {
			t.Fatalf("unexpected search result payload: %s", rec.Body)
		}
		if status != http.StatusOK {
			return listpage.Result[workSearchItem]{}
		}
		return decode[listpage.Result[workSearchItem]](t, rec)
	}
	for _, scenario := range []struct{ kind, user, first, second, route string }{
		{"issue", "", issueOne, issueTwo, "issues"},
		{"issue", seed.OutsiderID, issueOne, issueTwo, "issues"},
		{"pull", seed.OutsiderID, pullOne, pullTwo, "pulls"},
	} {
		first := get(scenario.user, scenario.kind, strings.ToUpper(term), 1, 200)
		second := get(scenario.user, scenario.kind, term, 2, 200)
		empty := get(scenario.user, scenario.kind, term, 999, 200)
		if first.Total != 2 || first.TotalPages != 2 || first.Page != 1 || first.PerPage != 1 || len(first.Items) != 1 ||
			first.Items[0].ID != scenario.first || first.Items[0].Number == nil || *first.Items[0].Number != 41 ||
			first.Items[0].Href != "/owner/public-one/"+scenario.route+"/"+scenario.first ||
			first.Items[0].Draft != (scenario.kind == "pull") ||
			second.Total != 2 || len(second.Items) != 1 || second.Items[0].ID != scenario.second ||
			second.Items[0].Href != "/test-org/.sourcelab/"+scenario.route+"/"+scenario.second ||
			empty.Total != 2 || empty.Page != 999 || empty.Items == nil || len(empty.Items) != 0 {
			t.Fatalf("visible paged %s results: first=%+v second=%+v empty=%+v", scenario.kind, first, second, empty)
		}
	}

	get("", "pull", term, 1, 401)
	for _, bad := range []string{"\xff", "q\x00", strings.Repeat("q", 101)} {
		get("", "issue", bad, 1, 400)
	}
	get(seed.OwnerID, "invalid", term, 1, 400)
	get("", "issue", term, -1, 400)
	if results := get("", "issue", "", 1, 200); results.Total != 0 || results.Items == nil {
		t.Fatalf("blank query searched all work: %+v", results)
	}

	assertTotals := func(user string, issues, pulls int) {
		t.Helper()
		if i, p := get(user, "issue", term, 1, 200).Total, get(user, "pull", term, 1, 200).Total; i != issues || p != pulls {
			t.Fatalf("visible issue/pull totals = %d/%d, want %d/%d", i, p, issues, pulls)
		}
	}
	assertTotals(seed.OwnerID, 32, 32)
	// Issues support the historic collaborator "viewer" alias. Pulls don't.
	exec("INSERT INTO repository_collaborators(id,repository_id,user_id,role,created_at) VALUES(?,?,?,'viewer',?)", uuid.NewString(), private, seed.OutsiderID, date)
	assertTotals(seed.OutsiderID, 32, 2)
	exec("UPDATE repository_collaborators SET role='read' WHERE repository_id=? AND user_id=?", private, seed.OutsiderID)
	assertTotals(seed.OutsiderID, 32, 32)
	exec("INSERT INTO memberships(id,team_id,user_id,role,created_at) VALUES(?,?,?,'guest',?)", uuid.NewString(), seed.TeamNamespaceID, seed.OutsiderID, date)
	assertTotals(seed.OutsiderID, 32, 32) // overlapping grants never duplicate rows
	exec("DELETE FROM repository_collaborators WHERE user_id=?", seed.OutsiderID)
	assertTotals(seed.OutsiderID, 32, 32) // current membership alone grants read
	exec("DELETE FROM memberships WHERE user_id=?", seed.OutsiderID)
	assertTotals(seed.OutsiderID, 2, 2)
	exec("UPDATE repositories SET visibility='private' WHERE id=?", public)
	assertTotals(seed.OutsiderID, 1, 1)
	if actual := get("", "issue", term, 1, 200).Total; actual != 1 {
		t.Fatalf("public-to-private change left %d discoverable items", actual)
	}
	exec("UPDATE users SET suspended=TRUE WHERE id=?", seed.OwnerID)
	assertTotals(seed.OwnerID, 0, 0)

	if result := get(seed.OutsiderID, "pull", "topic/search-world", 1, 200); result.Total != 1 {
		t.Fatalf("pull branch match = %+v", result)
	}
}
