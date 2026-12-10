package workfeed

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

const clock = "2026-12-07T15:00:00Z"

func database(t *testing.T) *gorm.DB {
	t.Helper()
	orm, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "activity.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	conn, err := orm.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	for _, stmt := range []string{
		"CREATE TABLE username_aliases (name_key TEXT PRIMARY KEY, user_id TEXT NOT NULL)",
		"CREATE TABLE users (id TEXT PRIMARY KEY, username TEXT, email TEXT, created_at TEXT)",
		"CREATE TABLE organisations (id TEXT PRIMARY KEY, slug TEXT, name TEXT, created_at TEXT)",
		"CREATE TABLE projects (id TEXT PRIMARY KEY, organisation_id TEXT, slug TEXT, name TEXT, created_at TEXT)",
		"CREATE TABLE memberships (id TEXT PRIMARY KEY, organisation_id TEXT, user_id TEXT, role TEXT, created_at TEXT)",
		"CREATE TABLE repositories (id TEXT PRIMARY KEY, project_id TEXT, storage_id TEXT, owner_id TEXT, slug TEXT, visibility TEXT, pulls_enabled BOOLEAN NOT NULL DEFAULT TRUE, issues_enabled BOOLEAN NOT NULL DEFAULT TRUE, lore_remote_name TEXT, provisioning_state TEXT, created_at TEXT)",
		"CREATE TABLE repository_collaborators (id TEXT PRIMARY KEY, repository_id TEXT, user_id TEXT, role TEXT, created_at TEXT)",
		"CREATE TABLE issues (id TEXT PRIMARY KEY, repository_id TEXT, author_id TEXT, title TEXT, body TEXT, state TEXT, created_at TEXT, closed_at TEXT)",
		"CREATE TABLE user_work_stars (user_id TEXT, repository_id TEXT, PRIMARY KEY (user_id, repository_id))",
		"CREATE TABLE issue_comments (id TEXT PRIMARY KEY, issue_id TEXT, author_id TEXT, body TEXT, created_at TEXT)",
		"CREATE TABLE pull_requests (id TEXT PRIMARY KEY, repository_id TEXT, author_id TEXT, title TEXT, description TEXT, state TEXT, source_branch TEXT, target_branch TEXT, created_at TEXT, updated_at TEXT, merged_at TEXT, merged_by TEXT)",
		"CREATE TABLE pull_request_discussion (id TEXT PRIMARY KEY, pull_request_id TEXT, author_id TEXT, body TEXT, kind TEXT, verdict TEXT, occurred_at TEXT)",
	} {
		exec(t, orm, stmt)
	}
	if err := orm.AutoMigrate(SchemaModels()...); err != nil {
		t.Fatal(err)
	}
	for _, user := range []string{"alice", "bob", "carol"} {
		exec(t, orm, "INSERT INTO users (id,username,email,created_at) VALUES (?,?,?,?)", user, user, user+"@example.test", clock)
	}
	for _, org := range []string{"org-member", "org-other"} {
		exec(t, orm, "INSERT INTO organisations (id,slug,name,created_at) VALUES (?,?,?,?)", org, org, org, clock)
		exec(t, orm, "INSERT INTO projects (id,organisation_id,slug,name,created_at) VALUES (?,?,?,?,?)", "project-"+org, org, "proj", "Project", clock)
	}
	return orm
}

func exec(t *testing.T, db *gorm.DB, q string, args ...any) {
	t.Helper()
	if err := db.Exec(q, args...).Error; err != nil {
		t.Fatal(err)
	}
}

func addRepo(t *testing.T, db *gorm.DB, id, owner, project, visibility, state string) {
	t.Helper()
	exec(t, db, `INSERT INTO repositories (id,project_id,storage_id,owner_id,slug,visibility,lore_remote_name,provisioning_state,created_at)
 VALUES (?,?,?,?,?,?,?,?,?)`, id, project, "storage-"+id, owner, id, visibility, "remote-"+id, state, clock)
}

func addIssue(t *testing.T, db *gorm.DB, id, repo, author, at string) {
	t.Helper()
	exec(t, db, `INSERT INTO issues (id,repository_id,author_id,title,body,state,created_at) VALUES (?,?,?,?,?,?,?)`, id, repo, author, "title of "+id, "secret body never used by the feed", "open", at)
}

func registered(db *gorm.DB) *http.ServeMux {
	mux := http.NewServeMux()
	Register(mux, db, func(r *http.Request) (string, error) {
		if id := r.Header.Get("X-Test-Caller"); id != "" {
			return id, nil
		}
		return "", errors.New("no session")
	})
	return mux
}

func hit(mux http.Handler, caller, q string) *httptest.ResponseRecorder {
	req := httptest.NewRequest("GET", "/api/v1/user/work/activity"+q, nil)
	if caller != "" {
		req.Header.Set("X-Test-Caller", caller)
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func readPage(t *testing.T, mux http.Handler, caller, q string) page {
	t.Helper()
	rec := hit(mux, caller, q)
	if rec.Code != 200 {
		t.Fatalf("GET %s: %d: %s", q, rec.Code, rec.Body)
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("private response can be cached")
	}
	if strings.Contains(rec.Body.String(), "secret body") {
		t.Fatal("private body serialized unnecessarily")
	}
	var result page
	if err := json.NewDecoder(rec.Body).Decode(&result); err != nil {
		t.Fatal(err)
	}
	if result.Items == nil {
		t.Fatal("expected JSON array, not null")
	}
	return result
}

func TestWorkFeedUsesStoredEventsAndAuthenticatedRepositoryACL(t *testing.T) {
	db := database(t)
	ownProject, otherProject := "project-org-member", "project-org-other"
	for _, repo := range []struct{ id, owner, project, visibility, state string }{
		{"owned", "alice", otherProject, "private", "active"},
		{"joined", "bob", ownProject, "private", "active"},
		{"collaboration", "bob", otherProject, "private", "active"},
		{"unlinked-public", "bob", otherProject, "public", "active"},
		{"inaccessible", "bob", otherProject, "private", "active"},
		{"unrecognized-role", "bob", otherProject, "private", "active"},
		{"broken", "alice", otherProject, "private", "failed"},
		{"being-deleted", "bob", otherProject, "public", "deleting"},
		{"pending", "alice", otherProject, "private", "pending"},
	} {
		addRepo(t, db, repo.id, repo.owner, repo.project, repo.visibility, repo.state)
		author := "bob"
		if repo.id == "inaccessible" || repo.id == "joined" || repo.id == "unlinked-public" {
			author = "alice"
		}
		addIssue(t, db, repo.id+"-issue", repo.id, author, clock)
	}
	exec(t, db, "INSERT INTO memberships (id,organisation_id,user_id,role,created_at) VALUES (?,?,?,?,?)", "periodic", "org-member", "alice", "guest", clock)
	exec(t, db, "INSERT INTO repository_collaborators (id,repository_id,user_id,role,created_at) VALUES (?,?,?,?,?)", "collab", "collaboration", "alice", "read", clock)
	exec(t, db, "INSERT INTO repository_collaborators (id,repository_id,user_id,role,created_at) VALUES (?,?,?,?,?)", "invalid", "unrecognized-role", "alice", "viewer", clock)
	// Matching both the collaborator and organisation predicates must not duplicate feed rows.
	exec(t, db, "INSERT INTO repository_collaborators (id,repository_id,user_id,role,created_at) VALUES (?,?,?,?,?)", "second-grant", "joined", "alice", "admin", clock)
	exec(t, db, "UPDATE issues SET state='closed',closed_at=? WHERE id=?", "2026-12-07T15:01:00Z", "owned-issue")
	exec(t, db, "INSERT INTO issue_comments (id,issue_id,author_id,body,created_at) VALUES (?,?,?,?,?)", "comment-one", "owned-issue", "carol", "secret body", "2026-12-07T15:01:00.2Z")
	exec(t, db, `INSERT INTO pull_requests (id,repository_id,author_id,title,description,state,source_branch,target_branch,created_at,updated_at)
 VALUES (?,?,?,?,?,?,?,?,?,?)`, "pull-one", "joined", "alice", "A real pull request", "secret body", "open", "feature", "Dev", "2026-12-07T15:02:00Z", "2026-12-07T17:02:00Z")
	mux := registered(db)
	rec := hit(mux, "", "?scope=all")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("without session: %d", rec.Code)
	}
	if rec := hit(mux, "alice", "?scope=someone"); rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid scope: %d", rec.Code)
	}
	if rec := hit(mux, "alice", "?offset=5001"); rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid offset: %d", rec.Code)
	}

	all := readPage(t, mux, "alice", "?scope=all")
	if len(all.Items) != 11 {
		t.Fatalf("all activity count: %d (%+v)", len(all.Items), all.Items)
	}
	if all.NextOffset != nil {
		t.Fatal("unexpected next page")
	}
	want := []struct{ kind, actor, path, at string }{
		{"pull_request_opened", "alice", "/dashboard/pulls/pull-one", "2026-12-07T15:02:00Z"},
		{"issue_commented", "carol", "/alice/owned/issues/owned-issue", "2026-12-07T15:01:00.2Z"},
		{"issue_closed", "", "/alice/owned/issues/owned-issue", "2026-12-07T15:01:00Z"},
	}
	for i, row := range all.Items[:len(want)] {
		if row.Kind != want[i].kind || row.Actor != want[i].actor || row.Href != want[i].path || row.OccurredAt != want[i].at {
			t.Fatalf("row %d has wrong linked event: %+v", i, row)
		}
	}
	keys := map[string]bool{}
	for _, row := range all.Items {
		if keys[row.ID] {
			t.Errorf("duplicate feed event %s", row.ID)
		}
		keys[row.ID] = true
		for _, name := range []string{"inaccessible", "unrecognized-role", "broken", "being-deleted", "pending"} {
			if strings.Contains(row.Repository, name) {
				t.Errorf("disallowed repository in feed: %+v", row)
			}
		}
		if row.Kind == "repository_created" && row.Actor != "" {
			t.Errorf("attributed a creation event to current owner: %+v", row)
		}
	}
	for _, id := range []string{"owned", "joined", "collaboration", "unlinked-public"} {
		if !keys["issue_opened:"+id+"-issue"] || !keys["repository_created:"+id] {
			t.Errorf("missing readable repository %s", id)
		}
	}
	mine := readPage(t, mux, "alice", "?scope=mine")
	ids := []string{}
	for _, row := range mine.Items {
		if row.Actor != "alice" {
			t.Errorf("foreign activity: %+v", row)
		}
		ids = append(ids, row.ID)
	}
	if !reflect.DeepEqual(ids, []string{"pull_request_opened:pull-one", "issue_opened:joined-issue", "issue_opened:unlinked-public-issue"}) {
		t.Fatalf("mine IDs: %v", ids)
	}
	linked := readPage(t, mux, "alice", "?scope=repositories")
	if len(linked.Items) != 9 {
		t.Fatalf("linked count: %d (%+v)", len(linked.Items), linked.Items)
	}
	for _, row := range linked.Items {
		if strings.Contains(row.Repository, "unlinked-public") {
			t.Fatal("unlinked public shown in linked scope")
		}
	}

	// Revoking the only explicit collaborator grant removes old activity too.
	exec(t, db, "DELETE FROM repository_collaborators WHERE id = ?", "collab")
	revoked := readPage(t, mux, "alice", "?scope=all")
	for _, row := range revoked.Items {
		if strings.HasSuffix(row.Repository, "/collaboration") {
			t.Fatal("revoked activity still readable")
		}
	}
}

func TestWorkFeedAppliesPagingAfterVisibilityAndStabilizesTies(t *testing.T) {
	db := database(t)
	project := "project-org-other"
	addRepo(t, db, "visible", "bob", project, "public", "active")
	addRepo(t, db, "hidden", "bob", project, "private", "active")
	for i := 49; i >= 0; i-- {
		addIssue(t, db, fmt.Sprintf("private-%02d", i), "hidden", "alice", "2026-12-08T21:00:00Z")
		if i < 43 {
			addIssue(t, db, fmt.Sprintf("visible-%02d", i), "visible", "alice", "2026-12-07T15:00:00Z")
		}
	}
	// Interleave sources so separate ordered branches cannot mispage a global result.
	exec(t, db, `INSERT INTO pull_requests (id,repository_id,author_id,title,description,state,source_branch,target_branch,created_at,updated_at)
 VALUES (?,?,?,?,?,?,?,?,?,?)`, "between", "visible", "alice", "A real pull request", "secret body", "open", "feature", "Dev", "2026-12-07T15:00:00Z", "2026-12-07T17:00:00Z")
	mux := registered(db)
	got := []string{}
	for offset := 0; ; {
		p := readPage(t, mux, "alice", "?offset="+fmt.Sprint(offset))
		for _, row := range p.Items {
			got = append(got, row.ID)
		}
		if p.NextOffset == nil {
			break
		}
		if *p.NextOffset != offset+pageSize {
			t.Fatalf("nonsequential cursor: %v", *p.NextOffset)
		}
		offset = *p.NextOffset
	}
	want := []string{}
	for i := 0; i < 43; i++ {
		want = append(want, fmt.Sprintf("issue_opened:visible-%02d", i))
	}
	want = append(want, "pull_request_opened:between", "repository_created:visible")
	if !slices.Equal(got, want) {
		t.Fatalf("paged activity: %v", got)
	}
	p := readPage(t, mux, "alice", "?offset=5000")
	if len(p.Items) != 0 || p.NextOffset != nil {
		t.Fatalf("nonempty terminal page: %+v", p)
	}
}

func TestFeedTimestampAndLinkEncoding(t *testing.T) {
	input := "2026-12-07 17:08:00 +02:00"
	got, err := normalizeTimestamp(input)
	if err != nil || got != "2026-12-07T15:08:00Z" {
		t.Fatalf("legacy timestamp: %q, %v", got, err)
	}
	if _, err := time.Parse(time.RFC3339, got); err != nil {
		t.Fatal(err)
	}
	row := activityRow{EventID: "some-id", SubjectID: "some-id", Kind: "issue_opened", OccurredAt: clock, OwnerUsername: "with?query", RepositorySlug: "repo#name"}
	v, err := row.asItem()
	if err != nil || v.Href != "/with%3Fquery/repo%23name/issues/some-id" {
		t.Fatalf("invalid path: %+v, %v", v, err)
	}
	row.OwnerUsername = ".."
	if _, err := row.asItem(); err == nil {
		t.Fatal("directory path segment accepted")
	}
}

func TestRecordedLoreRevisionPreservesFirstActorAndRepositoryAccess(t *testing.T) {
	db := database(t)
	addRepo(t, db, "private", "alice", "project-org-other", "private", "active")
	addRepo(t, db, "public", "alice", "project-org-other", "public", "active")
	revision := strings.Repeat("ab", 32)
	for _, event := range []struct{ repo, who, revision, message string }{
		{"private", "alice", revision, "Private Lore subject\nDo not emit body"},
		{"private", "bob", strings.ToUpper(revision), "Duplicate cannot replace the actor or subject"},
		{"public", "bob", revision, "Public Lore subject"},
	} {
		if err := RecordRevision(context.Background(), db, event.repo, event.who, event.revision, event.message); err != nil {
			t.Fatal(err)
		}
	}
	if err := RecordRevision(context.Background(), db, "private", "alice", strings.Repeat("0", 64), "Not a revision"); err == nil {
		t.Fatal("zero placeholder revision was accepted")
	}
	check := func(caller, q string, want map[string]string) {
		t.Helper()
		rec := hit(registered(db), caller, q)
		var response page
		if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &response) != nil {
			t.Fatalf("%s %s: %d %s", caller, q, rec.Code, rec.Body)
		}
		for _, event := range response.Items {
			if event.Kind != "lore_revision" {
				continue
			}
			actor, ok := want[event.Title]
			if !ok || actor != event.Actor || event.Href != "/"+event.Repository+"/commits?revision="+revision {
				t.Fatalf("%s %s: unexpected Lore event %+v", caller, q, event)
			}
			delete(want, event.Title)
		}
		if len(want) > 0 {
			t.Fatalf("%s %s: missing Lore events %v", caller, q, want)
		}
	}
	check("alice", "?scope=all", map[string]string{"Private Lore subject": "alice", "Public Lore subject": "bob"})
	check("alice", "?scope=mine", map[string]string{"Private Lore subject": "alice"})
	check("bob", "?scope=mine", map[string]string{"Public Lore subject": "bob"})
	check("bob", "?scope=repositories", map[string]string{})
}

func TestPullDiscussionActivityUsesStoredEventsAndCurrentReadGrant(t *testing.T) {
	db := database(t)
	for _, repo := range []struct{ id, visibility string }{
		{"visible", "public"}, {"private", "private"}, {"disabled", "public"},
	} {
		addRepo(t, db, repo.id, "alice", "project-org-other", repo.visibility, "active")
		exec(t, db, `INSERT INTO pull_requests (id, repository_id, author_id, title, state, created_at)
		 VALUES (?, ?, 'alice', ?, 'open', ?)`, "pull-"+repo.id, repo.id, "title-"+repo.id, clock)
	}
	exec(t, db, "UPDATE repositories SET pulls_enabled = FALSE WHERE id = 'disabled'")
	const commentAt = "2026-12-07T15:07:04.000000002Z"
	const reviewAt = "2026-12-07T15:07:04.000000001Z"
	for _, row := range []struct{ id, repo, author, kind, verdict, at string }{
		{"comment", "visible", "bob", "comment", "comment", commentAt},
		{"review", "visible", "carol", "review", "request_changes", reviewAt},
		{"approval", "visible", "carol", "review", "approve", clock},
		{"private-comment", "private", "bob", "comment", "comment", commentAt},
		{"disabled-review", "disabled", "bob", "review", "approve", reviewAt},
		{"unknown", "visible", "bob", "review", "unknown", clock},
		{"orphan", "orphan", "bob", "comment", "comment", commentAt},
	} {
		exec(t, db, `INSERT INTO pull_request_discussion
		 (id, pull_request_id, author_id, body, kind, verdict, occurred_at) VALUES (?, ?, ?, 'secret body', ?, ?, ?)`,
			row.id, "pull-"+row.repo, row.author, row.kind, row.verdict, row.at)
	}

	mux := registered(db)
	check := func(caller, scope string, want ...string) {
		t.Helper()
		p := readPage(t, mux, caller, "?scope="+scope)
		got := []string{}
		for _, item := range p.Items {
			if item.Repository == "alice/disabled" && strings.HasPrefix(item.Kind, "pull_request_") {
				t.Fatalf("disabled PR feature was exposed for scope %s: %+v", scope, item)
			}
			if item.Kind != "pull_request_commented" && item.Kind != "pull_request_reviewed" {
				continue
			}
			repo := strings.TrimPrefix(item.Repository, "alice/")
			if item.Title != "title-"+repo || item.Href != "/dashboard/pulls/pull-"+repo {
				t.Fatalf("discussion event has wrong subject/link: %+v", item)
			}
			got = append(got, item.ID+"@"+item.Actor)
		}
		if !slices.Equal(got, want) {
			t.Fatalf("%s %s: got %v; want %v", caller, scope, got, want)
		}
	}

	check("bob", "all", "pull_request_commented:comment@bob", "pull_request_reviewed:review@carol", "pull_request_reviewed:approval@carol")
	check("bob", "mine", "pull_request_commented:comment@bob")
	check("bob", "repositories")
	exec(t, db, "INSERT INTO repository_collaborators (id,repository_id,user_id,role) VALUES ('grant', 'private', 'bob', 'read')")
	check("bob", "repositories", "pull_request_commented:private-comment@bob")
	check("bob", "mine", "pull_request_commented:comment@bob", "pull_request_commented:private-comment@bob")
	exec(t, db, "DELETE FROM repository_collaborators WHERE id = 'grant'")
	check("bob", "mine", "pull_request_commented:comment@bob")
}

func TestStarredActivityDoesNotGrantPrivateAccess(t *testing.T) {
	db := database(t)
	for _, r := range []struct{ id, visibility string }{
		{"private-star", "private"}, {"public-star", "public"},
		{"public-unstarred", "public"}, {"someone-else-star", "public"},
	} {
		addRepo(t, db, r.id, "bob", "project-org-other", r.visibility, "active")
		addIssue(t, db, r.id+"-issue", r.id, "bob", clock)
	}
	exec(t, db, "INSERT INTO user_work_stars (user_id, repository_id) VALUES ('alice','private-star'),('alice','public-star'),('bob','someone-else-star')")
	exec(t, db, "INSERT INTO memberships (id, organisation_id, user_id, role) VALUES ('member','org-other','alice','guest')")
	mux := registered(db)
	expect := func(want ...string) {
		t.Helper()
		response := readPage(t, mux, "alice", "?scope=starred&kind=issues")
		got := []string{}
		for _, event := range response.Items {
			got = append(got, event.Repository)
		}
		if !slices.Equal(got, want) || response.NextOffset != nil {
			t.Fatalf("starred repositories = %v; want %v", got, want)
		}
	}
	expect("bob/private-star", "bob/public-star")
	exec(t, db, "DELETE FROM memberships WHERE id='member'")
	expect("bob/public-star")
	exec(t, db, "UPDATE repositories SET visibility='private' WHERE id='public-star'")
	expect()
}

func TestActivityGroupsFilterStoredEventsBeforePagination(t *testing.T) {
	db := database(t)
	addRepo(t, db, "tracked", "alice", "project-org-other", "private", "active")
	addIssue(t, db, "ticket", "tracked", "alice", clock)
	exec(t, db, "UPDATE issues SET state = 'closed', closed_at = ? WHERE id = 'ticket'", clock)
	exec(t, db, `INSERT INTO pull_requests (id, repository_id, author_id, title, state, created_at)
		VALUES ('pull', 'tracked', 'alice', 'Patch', 'open', ?)`, clock)
	exec(t, db, `INSERT INTO pull_request_discussion (id, pull_request_id, author_id, body, kind, verdict, occurred_at) VALUES
		('comment', 'pull', 'bob', 'secret body', 'comment', 'comment', ?),
		('neutral', 'pull', 'bob', 'secret body', 'review', 'comment', ?),
		('approved', 'pull', 'carol', 'secret body', 'review', 'approve', ?)`, clock, clock, clock)
	if err := RecordRevision(context.Background(), db, "tracked", "alice", strings.Repeat("a", 64), "A change"); err != nil {
		t.Fatal(err)
	}
	// A full page of newer issue comments must not displace a matching event.
	for i := range pageSize + 2 {
		exec(t, db, `INSERT INTO issue_comments (id, issue_id, author_id, body, created_at)
			VALUES (?, 'ticket', 'alice', 'secret body', '2026-12-07T16:00:00Z')`, fmt.Sprintf("comment-%02d", i))
	}
	mux := registered(db)
	for group, want := range map[string][]string{
		"issues": {"issue_closed", "issue_opened"}, "pulls": {"pull_request_opened"},
		"revisions": {"lore_revision"}, "repositories": {"repository_created"},
		"reviews": {"pull_request_reviewed", "pull_request_reviewed"},
	} {
		response := readPage(t, mux, "alice", "?kind="+group)
		got := []string{}
		for _, event := range response.Items {
			got = append(got, event.Kind)
		}
		if !slices.Equal(got, want) || response.NextOffset != nil {
			t.Fatalf("kind %s = %v; want %v", group, got, want)
		}
	}
	first := readPage(t, mux, "alice", "?kind=comments")
	if len(first.Items) != pageSize || first.NextOffset == nil || *first.NextOffset != pageSize {
		t.Fatalf("first comments page: %+v", first)
	}
	second := readPage(t, mux, "alice", fmt.Sprintf("?kind=comments&offset=%d", pageSize))
	if len(second.Items) != 3 || second.NextOffset != nil || second.Items[2].Kind != "pull_request_commented" {
		t.Fatalf("second comments page: %+v", second)
	}
	if mine := readPage(t, mux, "alice", "?scope=mine&kind=repositories"); len(mine.Items) > 0 || mine.NextOffset != nil {
		t.Fatalf("creation without persisted actor leaked into mine: %+v", mine)
	}
	for _, query := range []string{"?kind=made-up", "?kind=pulls&kind=reviews", "?scope=all&scope=starred", "?kind=%zz"} {
		if result := hit(mux, "alice", query); result.Code != http.StatusBadRequest {
			t.Fatalf("GET %s: %d (%s)", query, result.Code, result.Body)
		}
	}
}
