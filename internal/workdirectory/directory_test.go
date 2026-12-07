package workdirectory_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/store"
	"github.com/Open-VCS/SourceLab/internal/workdirectory"
)

func TestDirectoryFiltersBeforeListingAndLinksMilestones(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(ctx, "sqlite::memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := store.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.ExecContext(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO users (id,username,email,password_hash,created_at)
		VALUES ('owner','owner','owner@example.test','x','2026-01-01T00:00:00Z')`)
	exec(`INSERT INTO organisations (id,slug,name,created_at)
		VALUES ('org','sample','Sample org','2026-01-01T00:00:00Z')`)
	exec(`INSERT INTO projects (id,organisation_id,slug,name,created_at)
		VALUES ('p','org','workspace','Workspace','2026-01-01T00:00:00Z')`)
	exec(`INSERT INTO memberships (id,organisation_id,user_id,role,created_at)
		VALUES ('m','org','member','developer','2026-01-01T00:00:00Z')`)
	exec(`INSERT INTO repositories (id,project_id,storage_id,owner_id,slug,visibility,provisioning_state,lore_remote_name,created_at)
		VALUES ('private','p','storage-private','owner','private','private','active','native-private','2026-01-01T00:00:00Z'),
		('public','p','storage-public','owner','public','public','active','native-public','2026-01-01T00:00:00Z')`)
	exec(`INSERT INTO milestones (id,repository_id,title,description,state,created_at)
		VALUES ('10000000-0000-4000-8000-000000000001','private','Private milestone','','open','2026-01-01T00:00:00Z'),
		('10000000-0000-4000-8000-000000000002','public','Public milestone','','open','2026-01-02T00:00:00Z')`)
	orm, err := store.OpenGORMFromDB(db)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	workdirectory.Register(mux, orm, func(r *http.Request) (string, error) { return r.Header.Get("Test-User"), nil })
	type row struct {
		Title string
		Href  string
	}
	list := func(user, query string, status int) []row {
		t.Helper()
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "/api/v1/user/work/directory?"+query, nil)
		r.Header.Set("Test-User", user)
		mux.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("status %d, expected %d: %s", w.Code, status, w.Body)
		}
		if status != http.StatusOK {
			return nil
		}
		var result struct{ Items []row }
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		return result.Items
	}
	list("", "view=milestones", 401)
	list("member", "view=milestones&offset=-1", 400)
	if got := list("outsider", "view=milestones", 200); len(got) != 1 || got[0].Title != "Public milestone" {
		t.Fatalf("outsider milestone list = %+v", got)
	}
	if got := list("member", "view=milestones", 200); len(got) != 2 || got[1].Href != "/owner/private/issues?milestone=10000000-0000-4000-8000-000000000001" {
		t.Fatalf("member milestone list = %+v", got)
	}
	if got := list("member", "view=organisations", 200); len(got) != 1 || got[0].Href != "/dashboard/directory?view=organisation&id=org" {
		t.Fatalf("member organisation list = %+v", got)
	}
	if got := list("outsider", "view=organisation&id=org", 200); len(got) != 0 {
		t.Fatalf("outsider browsed organisation private directory: %+v", got)
	}
	if got := list("member", "view=organisation&id=org", 200); len(got) != 2 || got[0].Href != "/owner/private" {
		t.Fatalf("organisation repository list = %+v", got)
	}
	exec("DELETE FROM memberships WHERE id = 'm'")
	if got := list("member", "view=milestones", 200); len(got) != 1 || got[0].Title != "Public milestone" {
		t.Fatalf("former member still sees private milestone: %+v", got)
	}
}

func TestMilestoneDirectoryCountsSearchProgressAndManageGrants(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(ctx, "sqlite::memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := store.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.ExecContext(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	const stamp = "2026-01-01T00:00:00Z"
	exec("INSERT INTO users (id,username,email,password_hash,created_at) VALUES ('owner','owner','owner@example.test','x',?)", stamp)
	for _, org := range []string{"one", "two"} {
		exec("INSERT INTO organisations (id,slug,name,created_at) VALUES (?,?,?,?)", org, org, org, stamp)
		exec("INSERT INTO projects (id,organisation_id,slug,name,created_at) VALUES (?,?,?,?,?)", "p-"+org, org, org, org, stamp)
	}
	exec(`INSERT INTO memberships (id,organisation_id,user_id,role,created_at)
		VALUES ('d','one','developer','developer',?), ('r','one','reader','reporter',?)`, stamp, stamp)
	for _, repo := range []struct {
		id, org, visibility, status string
		issues                      bool
	}{
		{"public", "one", "public", "active", true},
		{"private", "one", "private", "active", true},
		{"others", "two", "private", "active", true},
		{"disabled", "one", "public", "active", false},
		{"gone", "one", "public", "deleting", true},
	} {
		exec(`INSERT INTO repositories (id,project_id,storage_id,owner_id,slug,visibility,provisioning_state,issues_enabled,lore_remote_name,created_at)
		 VALUES (?,?,?,'owner',?,?,?,?,?,?)`, repo.id, "p-"+repo.org, "storage-"+repo.id, repo.id, repo.visibility, repo.status, repo.issues, "native-"+repo.id, stamp)
	}
	exec(`INSERT INTO repository_collaborators (id,repository_id,user_id,role,created_at)
		 VALUES ('c','others','collaborator','write',?)`, stamp)
	for _, ml := range []struct{ id, repo, title, description, state string }{
		{"open-public", "public", "Alpha 25%_!", "Actual description", "open"},
		{"closed-public", "public", "Other release", "Alpha 25abc!", "closed"},
		{"open-private", "private", "Alpha 25%_!", "", "open"},
		{"closed-private", "private", "Alpha 25%_!", "", "closed"},
		{"open-others", "others", "Alpha 25%_!", "", "open"},
		{"open-disabled", "disabled", "Alpha 25%_!", "", "open"},
		{"open-gone", "gone", "Alpha 25%_!", "", "open"},
	} {
		exec(`INSERT INTO milestones (id,repository_id,title,description,state,created_at)
		 VALUES (?,?,?,?,?,?)`, ml.id, ml.repo, ml.title, ml.description, ml.state, stamp)
	}
	exec("UPDATE milestones SET due_date = ? WHERE id = 'open-public'", stamp)
	for _, issue := range []struct{ id, repo, state string }{
		{"first", "public", "open"}, {"second", "public", "closed"}, {"foreign", "others", "closed"},
	} {
		exec(`INSERT INTO issues (id,repository_id,author_id,title,body,state,created_at)
			VALUES (?,?,'owner','title','body',?,?)`, issue.id, issue.repo, issue.state, stamp)
		exec("INSERT INTO issue_milestones (issue_id,milestone_id) VALUES (?, 'open-public')", issue.id)
	}
	orm, err := store.OpenGORMFromDB(db)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	workdirectory.Register(mux, orm, func(r *http.Request) (string, error) { return r.Header.Get("Test-User"), nil })
	type row struct {
		ID           string
		Description  string
		Context      string
		RepositoryID string  `json:"repository_id"`
		DueDate      *string `json:"due_date"`
		IssuesTotal  *int    `json:"issues_total"`
		IssuesClosed *int    `json:"issues_closed"`
		CanManage    *bool   `json:"can_manage"`
	}
	type stateCounts struct{ Open, Closed, All int }
	type response struct {
		Items      []row
		Counts     *stateCounts
		NextOffset *int `json:"next_offset"`
	}
	get := func(who, query string, status int) response {
		t.Helper()
		r := httptest.NewRequest("GET", "/api/v1/user/work/directory?"+query, nil)
		r.Header.Set("Test-User", who)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s %s: %d, wanted %d: %s", who, query, w.Code, status, w.Body)
		}
		var got response
		if status == 200 && json.Unmarshal(w.Body.Bytes(), &got) != nil {
			t.Fatal(w.Body.String())
		}
		return got
	}
	assertCounts := func(got response, open, closed int) {
		t.Helper()
		want := stateCounts{open, closed, open + closed}
		if got.Counts == nil || *got.Counts != want {
			t.Fatalf("counts: got %+v, want %+v", got.Counts, want)
		}
	}
	assertManage := func(got response, want bool, n int) {
		t.Helper()
		if len(got.Items) != n {
			t.Fatalf("got %d milestones, want %d: %+v", len(got.Items), n, got.Items)
		}
		for _, item := range got.Items {
			if item.CanManage == nil || *item.CanManage != want {
				t.Fatalf("%s: expected manage=%t, got %v", item.ID, want, item.CanManage)
			}
		}
	}

	defaultView := get("outsider", "view=milestones", 200)
	assertCounts(defaultView, 1, 1)
	assertManage(defaultView, false, 1)
	item := defaultView.Items[0]
	if item.RepositoryID != "public" || item.DueDate == nil || *item.DueDate != stamp ||
		item.IssuesTotal == nil || *item.IssuesTotal != 2 || item.IssuesClosed == nil || *item.IssuesClosed != 1 ||
		item.Description != "Actual description" {
		t.Fatalf("incorrect milestone details: %+v", item)
	}
	closed := get("developer", "view=milestones&state=closed", 200)
	assertCounts(closed, 2, 2)
	assertManage(closed, true, 2)
	for _, item := range closed.Items {
		if item.DueDate == nil || *item.DueDate != "" || item.IssuesTotal == nil || *item.IssuesTotal != 0 {
			t.Fatalf("missing zero-value details: %+v", item)
		}
	}
	search := get("reader", "view=milestones&state=all&q=aLpHa+25%25_%21", 200)
	assertCounts(search, 2, 1)
	assertManage(search, false, 3)
	assertCounts(get("outsider", "view=milestones&q=missing", 200), 0, 0)
	assertCounts(get("outsider", "view=milestones&q=25ABC%21", 200), 0, 1)
	get("owner", "view=milestones&state=unknown", 400)

	repositories := get("developer", "view=milestone_repositories", 200)
	if len(repositories.Items) != 2 || repositories.Items[0].RepositoryID != "private" ||
		repositories.Items[1].RepositoryID != "public" || repositories.Items[0].Context != "owner/private" {
		t.Fatalf("developer writable repositories: %+v", repositories.Items)
	}
	for _, user := range []string{"outsider", "reader", "collaborator"} {
		if got := get(user, "view=milestone_repositories", 200); len(got.Items) != 0 || got.Items == nil {
			t.Fatalf("%s could create milestones: %+v", user, got.Items)
		}
	}
	for i := 0; i < 25; i++ {
		id := fmt.Sprintf("extra-%d", i)
		exec("INSERT INTO milestones (id,repository_id,title,description,state,created_at) VALUES (?,'public',?,'','open',?)", id, id, stamp)
	}
	firstPage := get("outsider", "view=milestones", 200)
	assertCounts(firstPage, 26, 1)
	if len(firstPage.Items) != 25 || firstPage.NextOffset == nil || *firstPage.NextOffset != 25 {
		t.Fatalf("bad first page: %d rows; offset %v", len(firstPage.Items), firstPage.NextOffset)
	}
	secondPage := get("outsider", "view=milestones&offset=25", 200)
	assertCounts(secondPage, 26, 1)
	if len(secondPage.Items) != 1 || secondPage.NextOffset != nil {
		t.Fatalf("bad second page: %v", secondPage)
	}
}
