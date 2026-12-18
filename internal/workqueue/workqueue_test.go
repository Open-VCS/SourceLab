package workqueue_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/authapi"
	"github.com/Open-VCS/SourceLab/internal/store"
	"github.com/Open-VCS/SourceLab/internal/websession"
	"github.com/Open-VCS/SourceLab/internal/workqueue"
)

type testItem struct {
	ID         string
	Kind       string
	Repository string
	Href       string
	OccurredAt string `json:"occurred_at"`
}

type itemList struct {
	Items      []testItem
	Counts     map[string]int
	NextOffset *int `json:"next_offset"`
}

type pullDetail struct {
	testItem
	Description           string
	SourceBranch          string `json:"source_branch"`
	TargetBranch          string `json:"target_branch"`
	RepositoryHref        string `json:"repository_href"`
	RepositoryID          string `json:"repository_id"`
	BaseRevision          string `json:"base_revision"`
	HeadRevision          string `json:"head_revision"`
	SourceBranchID        string `json:"source_branch_id"`
	CanManagePeople       bool   `json:"can_manage_people"`
	CanDeleteSourceBranch bool   `json:"can_delete_source_branch"`
	Assignees             []struct{ ID, Username string }
	Reviewers             []struct {
		ID, Username string
		Pending      bool
	}
}

const pageSize = 25

const createdAt = "2026-12-07T11:00:00Z"
const updatedAt = "2026-12-07T12:00:00Z"

func newFixture(t *testing.T) (*sql.DB, *http.ServeMux) {
	t.Helper()
	db, err := store.Open(t.Context(), "sqlite:"+filepath.Join(t.TempDir(), "work.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := store.Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"viewer", "owner", "stranger"} {
		execute(t, db, "INSERT INTO users (id, username, email, created_at) VALUES (?, ?, ?, ?)", id, id, id+"@example.test", createdAt)
	}
	mux := http.NewServeMux()
	workqueue.Register(mux, db, func(r *http.Request) (string, error) { return r.Header.Get("X-Test-User"), nil })
	return db, mux
}

func execute(t *testing.T, db *sql.DB, query string, args ...any) {
	t.Helper()
	if _, err := db.ExecContext(t.Context(), query, args...); err != nil {
		t.Fatal(err)
	}
}

func repository(t *testing.T, db *sql.DB, id, project, owner, visibility, provisioning string, issues, pulls bool) {
	t.Helper()
	execute(t, db, `INSERT INTO repositories
		(id, project_id, storage_id, owner_id, slug, visibility, provisioning_state,
			issues_enabled, pulls_enabled, lore_remote_name, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, project, id, owner, id, visibility, provisioning, issues, pulls, id, createdAt)
}

func issue(t *testing.T, db *sql.DB, id, repository, state string, isAssigned bool) {
	t.Helper()
	execute(t, db, `INSERT INTO issues (id, repository_id, author_id, title, body, state, created_at)
		VALUES (?, ?, 'owner', ?, 'issue body', ?, ?)`, id, repository, id, state, createdAt)
	if isAssigned {
		execute(t, db, "INSERT INTO issue_assignees (issue_id, user_id) VALUES (?, 'viewer')", id)
	}
}

func pull(t *testing.T, db *sql.DB, id, repository, state, author string) {
	t.Helper()
	execute(t, db, `INSERT INTO pull_requests
		(id, repository_id, author_id, title, description, state, source_branch, target_branch, created_at, updated_at)
		VALUES (?, ?, ?, ?, 'Fix renderer', ?, 'feature/fix', 'Dev', ?, ?)`,
		id, repository, author, id, state, createdAt, updatedAt)
}

func request(mux *http.ServeMux, user, path string) *httptest.ResponseRecorder {
	return requestMethod(mux, user, http.MethodGet, path)
}

func requestMethod(mux *http.ServeMux, user, method, path string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "/api/v1/user/work/"+path, nil)
	req.Header.Set("X-Test-User", user)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	return w
}

func listResult(t *testing.T, response *httptest.ResponseRecorder) itemList {
	t.Helper()
	if response.Code != http.StatusOK {
		t.Fatalf("list status = %d, body = %s", response.Code, response.Body)
	}
	var result itemList
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	return result
}

func TestWorkQueueAccessDoesNotLeakItemsOrCounts(t *testing.T) {
	db, mux := newFixture(t)
	execute(t, db, "INSERT INTO projects (id, team_id, slug, name, created_at) VALUES ('group-project', 'org', 'group', 'Group', ?)", createdAt)
	execute(t, db, "INSERT INTO memberships (id, team_id, user_id, role, created_at) VALUES ('m1', 'org', 'viewer', 'guest', ?)", createdAt)
	type repo struct {
		id, project, owner, visibility, provisioning string
		enabled                                      bool
	}
	for _, entry := range []repo{
		{"mine", "none", "viewer", "private", "active", true},
		{"public", "none", "owner", "public", "active", true},
		{"group", "group-project", "owner", "private", "active", true},
		{"shared", "none", "owner", "private", "active", true},
		{"secret", "none", "owner", "private", "active", true},
		{"failed", "none", "viewer", "public", "failed", true},
		{"deleting", "none", "viewer", "public", "deleting", true},
		{"disabled", "none", "viewer", "public", "active", false},
	} {
		repository(t, db, entry.id, entry.project, entry.owner, entry.visibility, entry.provisioning, entry.enabled, entry.enabled)
		issue(t, db, "i-"+entry.id, entry.id, "open", true)
		pull(t, db, "p-"+entry.id, entry.id, "open", "viewer")
	}
	execute(t, db, `INSERT INTO repository_collaborators (id, repository_id, user_id, role, created_at)
		VALUES ('c1', 'shared', 'viewer', 'read', ?), ('c2', 'group', 'viewer', 'write', ?),
			('c3', 'secret', 'viewer', 'invalid', ?)`, createdAt, createdAt, createdAt)
	issue(t, db, "i-closed", "mine", "closed", true)
	issue(t, db, "i-unassigned", "mine", "open", false)
	pull(t, db, "p-closed", "mine", "closed", "viewer")
	pull(t, db, "p-not-mine", "mine", "open", "owner")

	for filter, want := range map[string]int{"attention": 4, "assigned_issues": 4, "all_issues": 6, "all_pulls": 6, "created_pulls": 4} {
		result := listResult(t, request(mux, "viewer", "items?filter="+filter))
		if len(result.Items) != want || result.Counts[filter] != want || result.NextOffset != nil {
			t.Fatalf("%s = %+v, want %d", filter, result, want)
		}
		if result.Counts["assigned_pulls"] != 0 || result.Counts["review_requested"] != 0 {
			t.Fatal("reported nonexistent PR people")
		}
		for _, value := range result.Items {
			switch value.Repository {
			case "viewer/mine", "owner/public", "owner/group", "owner/shared":
			default:
				t.Fatalf("%s exposed %+v", filter, value)
			}
			if value.Kind == "issue" && value.Href != "/"+value.Repository+"/issues/"+value.ID {
				t.Fatalf("issue link = %q", value.Href)
			}
			if value.Kind == "pull" && value.Href != "/dashboard/pulls/"+value.ID {
				t.Fatalf("pull link = %q", value.Href)
			}
		}
	}

	if unlocked := listResult(t, request(mux, "stranger", "items?filter=all_issues")); len(unlocked.Items) != 1 || unlocked.Items[0].ID != "i-public" || unlocked.Counts["all_pulls"] != 1 {
		t.Fatalf("other user saw %+v", unlocked)
	}
	execute(t, db, "DELETE FROM repository_collaborators WHERE id = 'c1'")
	if hidden := request(mux, "viewer", "pulls/p-shared"); hidden.Code != http.StatusNotFound {
		t.Fatalf("revoked shared pull status = %d, body = %s", hidden.Code, hidden.Body)
	}
}

func TestWorkQueuePullDetail(t *testing.T) {
	db, mux := newFixture(t)
	repository(t, db, "repo", "project", "owner", "private", "active", true, true)
	pull(t, db, "pr", "repo", "open", "owner")
	for user, status := range map[string]int{"": http.StatusUnauthorized, "stranger": http.StatusNotFound} {
		if got := request(mux, user, "pulls/pr"); got.Code != status {
			t.Fatalf("user %q got %d / %s, want %d", user, got.Code, got.Body, status)
		}
	}
	w := request(mux, "owner", "pulls/pr")
	if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatalf("pull status = %d, cache = %q, body = %s", w.Code, w.Header().Get("Cache-Control"), w.Body)
	}
	var got pullDetail
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.ID != "pr" || got.Kind != "pull" || got.Description != "Fix renderer" || got.SourceBranch != "feature/fix" ||
		got.TargetBranch != "Dev" || got.Repository != "owner/repo" || got.RepositoryHref != "/owner/repo" ||
		got.Href != "/dashboard/pulls/pr" || got.OccurredAt != updatedAt || got.RepositoryID != "repo" ||
		got.BaseRevision != "" || got.HeadRevision != "" {
		t.Fatalf("pull detail = %+v", got)
	}
	execute(t, db, "UPDATE pull_requests SET base_revision = 'pinned-base', head_revision = 'pinned-head' WHERE id = 'pr'")
	pinned := request(mux, "owner", "pulls/pr")
	if err := json.Unmarshal(pinned.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if pinned.Code != http.StatusOK || got.BaseRevision != "pinned-base" || got.HeadRevision != "pinned-head" {
		t.Fatalf("pinned pull detail = %+v (%d)", got, pinned.Code)
	}
}

func TestWorkQueuePullExposesSourceBranchDeletionCapability(t *testing.T) {
	db, _ := newFixture(t)
	repository(t, db, "repo", "project", "owner", "private", "active", true, true)
	pull(t, db, "pr", "repo", "merged", "owner")
	branchID := strings.Repeat("a", 32)
	head := strings.Repeat("b", 64)
	execute(t, db, "UPDATE pull_requests SET source_branch_id=?, head_revision=? WHERE id='pr'", branchID, head)
	execute(t, db, `INSERT INTO repository_collaborators (id, repository_id, user_id, role, created_at)
		VALUES ('c1', 'repo', 'viewer', 'write', ?)`, createdAt)
	mux := http.NewServeMux()
	calls := 0
	verified := true
	workqueue.RegisterManagedWithMergeActions(mux, db, func(r *http.Request) (string, error) {
		return r.Header.Get("X-Test-User"), nil
	}, true, nil, func(_ context.Context, actor, repo, branch, revision string) bool {
		if actor != "owner" || repo != "repo" || branch != branchID || revision != head {
			t.Fatalf("unexpected native archive verification: %s %s %s %s", actor, repo, branch, revision)
		}
		calls++
		return verified
	}, nil)
	for actor, want := range map[string]bool{"owner": true, "viewer": false} {
		w := request(mux, actor, "pulls/pr")
		var detail pullDetail
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &detail) != nil ||
			detail.SourceBranchID != branchID || detail.CanDeleteSourceBranch != want {
			t.Fatalf("%s detail = %+v (%d %s), want deletion %v", actor, detail, w.Code, w.Body, want)
		}
	}
	if calls != 1 {
		t.Fatalf("verification must run only for the repository administrator, got %d calls", calls)
	}
	verified = false
	unverified := request(mux, "owner", "pulls/pr")
	var detail pullDetail
	if unverified.Code != http.StatusOK || json.Unmarshal(unverified.Body.Bytes(), &detail) != nil || detail.CanDeleteSourceBranch {
		t.Fatalf("unverified merged pull incorrectly offered archive: %d %s", unverified.Code, unverified.Body)
	}
	execute(t, db, "UPDATE pull_requests SET state='open' WHERE id='pr'")
	open := request(mux, "owner", "pulls/pr")
	if open.Code != http.StatusOK || json.Unmarshal(open.Body.Bytes(), &detail) != nil || !detail.CanDeleteSourceBranch || calls != 2 {
		t.Fatalf("open pull must keep its merge option and not cause a new verification: %d %s (%d calls)", open.Code, open.Body, calls)
	}
}

func TestWorkQueuePaginationAndRequestBounds(t *testing.T) {
	db, mux := newFixture(t)
	repository(t, db, "repo", "project", "owner", "public", "active", true, true)
	for n := 0; n < pageSize+1; n++ {
		issue(t, db, fmt.Sprintf("issue-%03d", n), "repo", "open", false)
	}
	page1 := listResult(t, request(mux, "viewer", "items?filter=all_issues&offset=0"))
	if len(page1.Items) != pageSize || page1.NextOffset == nil || *page1.NextOffset != pageSize || page1.Items[0].ID != fmt.Sprintf("issue-%03d", pageSize) {
		t.Fatalf("first page = %+v", page1)
	}
	page2 := listResult(t, request(mux, "viewer", fmt.Sprintf("items?filter=all_issues&offset=%d", pageSize)))
	if len(page2.Items) != 1 || page2.Items[0].ID != "issue-000" || page2.NextOffset != nil ||
		page2.Counts["all_issues"] != pageSize+1 {
		t.Fatalf("second page = %+v", page2)
	}
	empty := listResult(t, request(mux, "viewer", "items?filter=all_issues&offset=10000"))
	if empty.Items == nil || len(empty.Items) != 0 || empty.NextOffset != nil {
		t.Fatalf("empty page = %+v", empty)
	}

	for path, want := range map[string]int{
		"items?offset=-1":                          http.StatusBadRequest,
		"items?offset=10001":                       http.StatusBadRequest,
		"items?offset=1.5":                         http.StatusBadRequest,
		"items?offset=1&offset=2":                  http.StatusBadRequest,
		"items?filter=bad":                         http.StatusBadRequest,
		"items?filter=all_issues&filter=all_pulls": http.StatusBadRequest,
	} {
		if got := request(mux, "viewer", path); got.Code != want {
			t.Fatalf("%s got %d, want %d", path, got.Code, want)
		}
	}
	if w := request(mux, "", "items"); w.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous items status = %d", w.Code)
	}
}

func TestPullAssignmentsAndReviewRequests(t *testing.T) {
	db, mux := newFixture(t)
	repository(t, db, "repo", "project", "owner", "public", "active", true, true)
	pull(t, db, "pr", "repo", "open", "owner")
	pull(t, db, "closed-pr", "repo", "closed", "owner")
	execute(t, db, `INSERT INTO repository_collaborators (id, repository_id, user_id, role, created_at)
		VALUES ('c1', 'repo', 'viewer', 'read', ?)`, createdAt)

	for _, trial := range []struct {
		user, method, path string
		status             int
	}{
		{"", http.MethodPut, "pulls/pr/people/assignee/viewer", http.StatusUnauthorized},
		{"viewer", http.MethodGet, "pulls/pr/people", http.StatusForbidden},
		{"viewer", http.MethodPut, "pulls/pr/people/assignee/viewer", http.StatusForbidden},
		{"stranger", http.MethodDelete, "pulls/pr/people/assignee/viewer", http.StatusForbidden},
		{"owner", http.MethodPut, "pulls/pr/people/assignee/stranger", http.StatusUnprocessableEntity},
		{"owner", http.MethodPut, "pulls/pr/people/approval/viewer", http.StatusBadRequest},
		{"owner", http.MethodPut, "pulls/closed-pr/people/assignee/viewer", http.StatusConflict},
		{"owner", http.MethodPut, "pulls/pr/people/assignee/viewer", http.StatusNoContent},
		{"owner", http.MethodPut, "pulls/pr/people/assignee/viewer", http.StatusNoContent},
		{"owner", http.MethodPut, "pulls/pr/people/reviewer/viewer", http.StatusNoContent},
	} {
		w := requestMethod(mux, trial.user, trial.method, trial.path)
		if w.Code != trial.status {
			t.Fatalf("%s %s %s got %d (%s), want %d", trial.user, trial.method, trial.path, w.Code, w.Body, trial.status)
		}
	}

	for _, filter := range []string{"attention", "assigned_pulls", "review_requested"} {
		result := listResult(t, request(mux, "viewer", "items?filter="+filter))
		if len(result.Items) != 1 || result.Items[0].ID != "pr" || result.Counts[filter] != 1 {
			t.Fatalf("%s = %+v", filter, result)
		}
	}
	candidates := request(mux, "owner", "pulls/pr/people?q=vi")
	if candidates.Code != http.StatusOK || candidates.Body.String() != "{\"users\":[{\"id\":\"viewer\",\"username\":\"viewer\"}]}\n" {
		t.Fatalf("candidates status = %d, body = %s", candidates.Code, candidates.Body)
	}
	// Search must not interpret SQL wildcards as part of the selector.
	none := request(mux, "owner", "pulls/pr/people?q=%25")
	if none.Code != http.StatusOK || none.Body.String() != "{\"users\":[]}\n" {
		t.Fatalf("candidate wildcard: %d, %s", none.Code, none.Body)
	}
	var detail pullDetail
	w := request(mux, "owner", "pulls/pr")
	if err := json.Unmarshal(w.Body.Bytes(), &detail); err != nil {
		t.Fatal(err)
	}
	if w.Code != http.StatusOK || !detail.CanManagePeople || len(detail.Assignees) != 1 || detail.Assignees[0].Username != "viewer" ||
		len(detail.Reviewers) != 1 || detail.Reviewers[0].Username != "viewer" {
		t.Fatalf("assigned detail = %+v / %d", detail, w.Code)
	}

	for range 2 {
		if w := requestMethod(mux, "owner", http.MethodDelete, "pulls/pr/people/reviewer/viewer"); w.Code != http.StatusNoContent {
			t.Fatalf("remove reviewer status = %d, body = %s", w.Code, w.Body)
		}
	}
	remaining := listResult(t, request(mux, "viewer", "items?filter=attention"))
	if remaining.Counts["assigned_pulls"] != 1 || remaining.Counts["review_requested"] != 0 || remaining.Counts["attention"] != 1 {
		t.Fatalf("remaining = %+v", remaining.Counts)
	}
	// Losing private read access hides the work even if a prior assignment remains.
	execute(t, db, "UPDATE repositories SET visibility = 'private' WHERE id = 'repo'")
	execute(t, db, "DELETE FROM repository_collaborators WHERE id = 'c1'")
	revoked := listResult(t, request(mux, "viewer", "items?filter=attention"))
	if len(revoked.Items) != 0 || revoked.Counts["assigned_pulls"] != 0 {
		t.Fatalf("assignment leaked after removal of private access: %+v", revoked)
	}
}

func TestPullMutationsRequireSessionAndCSRF(t *testing.T) {
	const rawSession = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	const rawCSRF = "BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBA"
	const origin = "http://localhost:8080"
	t.Setenv("SOURCELAB_PUBLIC_URL", origin)
	db, _ := newFixture(t)
	repository(t, db, "repo", "project", "owner", "private", "active", true, true)
	pull(t, db, "pr", "repo", "open", "owner")
	now := time.Now().UTC()
	execute(t, db, `INSERT INTO sessions (id, user_id, session_token, csrf_token, created_at, expires_at, last_rotated_at)
		VALUES ('session', 'owner', ?, ?, ?, ?, ?)`,
		websession.IDDigest(rawSession), websession.CSRFDigest(rawCSRF),
		now.Format(time.RFC3339Nano), now.Add(time.Hour).Format(time.RFC3339Nano), now.Format(time.RFC3339Nano))
	mux := http.NewServeMux()
	userID := func(r *http.Request) (string, error) { return authapi.UserID(r, db) }
	workqueue.Register(mux, db, userID, authapi.WriteError)
	workqueue.RegisterCodeOwnerSuggestions(mux, db, userID, nil, authapi.WriteError)
	for _, test := range []struct {
		session, csrf, origin string
		status                int
	}{
		{"", rawCSRF, origin, http.StatusUnauthorized},
		{rawSession, "", origin, http.StatusForbidden},
		{rawSession, "invalid", origin, http.StatusForbidden},
		{rawSession, rawCSRF, "https://untrusted.example", http.StatusForbidden},
		{rawSession, rawCSRF, origin, http.StatusNoContent},
	} {
		for _, endpoint := range []struct {
			method, path, body string
			success            int
		}{
			{http.MethodPut, "/people/assignee/owner", "", http.StatusNoContent},
			// Authorized session/CSRF reaches normal selection validation.
			{http.MethodPost, "/people/code-owner-requests", `{}`, http.StatusBadRequest},
			{http.MethodPatch, "/state", `{"state":"open"}`, http.StatusNoContent},
			{http.MethodPost, "/discussion", `{"kind":"comment","verdict":"comment","body":"authorized"}`, http.StatusCreated},
		} {
			req := httptest.NewRequest(endpoint.method, "/api/v1/user/work/pulls/pr"+endpoint.path, strings.NewReader(endpoint.body))
			req.AddCookie(&http.Cookie{Name: "sourcelab_session", Value: test.session})
			req.Header.Set("X-CSRF-Token", test.csrf)
			req.Header.Set("Origin", test.origin)
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, req)
			want := test.status
			if want == http.StatusNoContent {
				want = endpoint.success
			}
			if w.Code != want {
				t.Fatalf("%s status = %d, body = %s, want %d", endpoint.path, w.Code, w.Body, want)
			}
		}
	}
}
