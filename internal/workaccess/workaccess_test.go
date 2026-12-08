package workaccess_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/store"
	"github.com/Open-VCS/SourceLab/internal/workaccess"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

const endpoint = "/api/v1/user/work"
const owner = "11111111-1111-4111-8111-111111111111"
const guest = "22222222-2222-4222-8222-222222222222"
const org = "33333333-3333-4333-8333-333333333333"
const project = "44444444-4444-4444-8444-444444444444"
const epoch = "2026-01-01T00:00:00Z"

type fixture struct {
	db  *gorm.DB
	mux *http.ServeMux
	url string
}

func open(t *testing.T, url string) (*gorm.DB, *http.ServeMux) {
	t.Helper()
	ctx := context.Background()
	gdb, err := store.OpenGORM(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	db, err := gdb.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := store.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	if err := workaccess.Migrate(gdb); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	workaccess.Register(mux, gdb, func(r *http.Request) (string, error) {
		if r.Method != http.MethodGet && r.Header.Get("X-Test-CSRF") != "same-origin" {
			return "", errors.New("failed delegated authorization")
		}
		return r.Header.Get("X-Test-User"), nil
	})
	return gdb, mux
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	url := "sqlite://" + filepath.Join(t.TempDir(), "work.db")
	db, mux := open(t, url)
	for _, member := range []struct{ id, name string }{{owner, "owner"}, {guest, "guest"}} {
		exec(t, db, "INSERT INTO users (id, username, email, created_at) VALUES (?, ?, ?, ?)", member.id, member.name, member.name+"@example.invalid", epoch)
	}
	exec(t, db, "INSERT INTO organisations (id, slug, name, created_at) VALUES (?, 'org', 'Organisation', ?)", org, epoch)
	exec(t, db, "INSERT INTO projects (id, organisation_id, slug, name, created_at) VALUES (?, ?, 'project', 'Project', ?)", project, org, epoch)
	return fixture{db, mux, url}
}

func exec(t *testing.T, db *gorm.DB, query string, args ...any) {
	t.Helper()
	if err := db.Exec(query, args...).Error; err != nil {
		t.Fatal(err)
	}
}

func repository(t *testing.T, db *gorm.DB, slug, visibility, state string) string {
	t.Helper()
	id := uuid.NewString()
	exec(t, db, `INSERT INTO repositories
		(id, project_id, storage_id, owner_id, slug, visibility, lore_remote_name, provisioning_state, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, id, project, uuid.NewString(), owner, slug, visibility, slug, state, epoch)
	return id
}

func hit(t *testing.T, mux *http.ServeMux, method, path, user, body string, status int, csrf bool) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(method, endpoint+path, strings.NewReader(body))
	r.Header.Set("X-Test-User", user)
	if csrf {
		r.Header.Set("X-Test-CSRF", "same-origin")
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, r)
	if rec.Code != status {
		t.Fatalf("%s %s => %d, want %d: %s", method, path, rec.Code, status, rec.Body.String())
	}
	return rec
}

func record(t *testing.T, mux *http.ServeMux, user, kind, id string, status int) {
	t.Helper()
	hit(t, mux, http.MethodPost, "/recent", user, fmt.Sprintf(`{"kind":%q,"id":%q}`, kind, id), status, true)
}

type page struct {
	Items []struct {
		ID           string
		Title        string
		Kind         string
		Href         string
		Starred      bool
		RepositoryID string `json:"repository_id"`
	}
	Next *int `json:"next_offset"`
}

func list(t *testing.T, mux *http.ServeMux, user, query string) page {
	t.Helper()
	rec := hit(t, mux, http.MethodGet, "/access?"+query, user, "", http.StatusOK, false)
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("work response allows caching")
	}
	var result page
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Items == nil {
		t.Fatal("empty items must be []")
	}
	return result
}

func TestPersistentVisitsAndStars(t *testing.T) {
	f := newFixture(t)
	repoID := repository(t, f.db, "work", "public", "active")
	issueID := uuid.NewString()
	exec(t, f.db, `INSERT INTO issues (id, repository_id, author_id, title, body, state, created_at)
		VALUES (?, ?, ?, 'Real issue', '', 'open', ?)`, issueID, repoID, owner, epoch)
	pullID := uuid.NewString()
	exec(t, f.db, `INSERT INTO pull_requests (id, repository_id, author_id, title, description, state, source_branch, target_branch, created_at, updated_at)
		VALUES (?, ?, ?, 'Real pull', '', 'open', 'feature', 'main', ?, ?)`, pullID, repoID, owner, epoch, epoch)
	record(t, f.mux, owner, "repository", repoID, http.StatusNoContent)
	record(t, f.mux, owner, "issue", issueID, http.StatusNoContent)
	record(t, f.mux, owner, "pull", pullID, http.StatusNoContent)
	record(t, f.mux, owner, "repository", repoID, http.StatusNoContent)
	for range 2 {
		hit(t, f.mux, http.MethodPut, "/stars/"+repoID, owner, "", http.StatusNoContent, true)
	}
	_, mux := open(t, f.url)
	history := list(t, mux, owner, "filter=recent")
	if len(history.Items) != 3 || history.Items[0].ID != repoID || !history.Items[0].Starred ||
		history.Items[1].Href != "/dashboard/pulls/"+pullID || history.Items[1].Title != "Real pull" ||
		history.Items[2].Href != "/owner/work/issues/"+issueID || history.Items[2].Title != "Real issue" {
		t.Fatalf("history = %+v", history)
	}
	for _, filter := range []string{"recent", "starred", "repositories"} {
		if got := list(t, mux, guest, "filter="+filter); len(got.Items) != 0 {
			t.Fatalf("guest %s: %+v", filter, got)
		}
	}
	if got := list(t, mux, owner, "filter=starred"); len(got.Items) != 1 {
		t.Fatalf("stars: %+v", got)
	}
	hit(t, mux, http.MethodDelete, "/stars/"+repoID, owner, "", http.StatusNoContent, true)
	if got := list(t, mux, owner, "filter=starred"); len(got.Items) != 0 {
		t.Fatalf("removed star: %+v", got)
	}

	exec(t, f.db, "UPDATE repositories SET issues_enabled = ? WHERE id = ?", false, repoID)
	record(t, mux, owner, "issue", issueID, http.StatusNotFound)
	if got := list(t, mux, owner, "filter=recent"); len(got.Items) != 2 {
		t.Fatalf("disabled issues: %+v", got)
	}
	exec(t, f.db, "DELETE FROM pull_requests WHERE id = ?", pullID)
	if got := list(t, mux, owner, "filter=recent"); len(got.Items) != 1 {
		t.Fatalf("deleted pull: %+v", got)
	}
}

func TestPrivateAccessAndRevocation(t *testing.T) {
	f := newFixture(t)
	id := repository(t, f.db, "private", "private", "active")
	hidden := repository(t, f.db, "hidden", "public", "deleting")
	hit(t, f.mux, http.MethodGet, "/access", "", "", http.StatusUnauthorized, false)
	hit(t, f.mux, http.MethodPut, "/stars/"+id, owner, "", http.StatusUnauthorized, false)
	record(t, f.mux, guest, "repository", id, http.StatusNotFound)
	record(t, f.mux, owner, "repository", hidden, http.StatusNotFound)
	hit(t, f.mux, http.MethodPut, "/stars/"+id, guest, "", http.StatusNotFound, true)
	exec(t, f.db, `INSERT INTO repository_collaborators (id, repository_id, user_id, role, created_at)
		VALUES (?, ?, ?, 'read', ?)`, uuid.NewString(), id, guest, epoch)
	record(t, f.mux, guest, "repository", id, http.StatusNoContent)
	hit(t, f.mux, http.MethodPut, "/stars/"+id, guest, "", http.StatusNoContent, true)
	for _, filter := range []string{"recent", "starred", "repositories"} {
		if got := list(t, f.mux, guest, "filter="+filter); len(got.Items) != 1 || got.Items[0].RepositoryID != id {
			t.Fatalf("collaborator %s: %+v", filter, got)
		}
	}
	exec(t, f.db, "DELETE FROM repository_collaborators WHERE repository_id = ?", id)
	for _, filter := range []string{"recent", "starred", "repositories"} {
		if got := list(t, f.mux, guest, "filter="+filter); len(got.Items) != 0 {
			t.Fatalf("revoked %s: %+v", filter, got)
		}
	}
	exec(t, f.db, `INSERT INTO memberships (id, organisation_id, user_id, role, created_at)
		VALUES (?, ?, ?, 'guest', ?)`, uuid.NewString(), org, guest, epoch)
	if got := list(t, f.mux, guest, "filter=repositories"); len(got.Items) != 1 {
		t.Fatalf("member: %+v", got)
	}
	hit(t, f.mux, http.MethodPost, "/recent", guest, `{"kind":"issue","id":"not-an-id"}`, http.StatusBadRequest, true)
	hit(t, f.mux, http.MethodGet, "/access?offset=2401", guest, "", http.StatusBadRequest, false)
}

func TestPublicReadDoesNotLinkDashboardRepository(t *testing.T) {
	f := newFixture(t)
	id := repository(t, f.db, "public-only", "public", "active")
	record(t, f.mux, guest, "repository", id, http.StatusNoContent)
	hit(t, f.mux, http.MethodPut, "/stars/"+id, guest, "", http.StatusNoContent, true)
	for _, filter := range []string{"recent", "starred"} {
		got := list(t, f.mux, guest, "filter="+filter)
		if len(got.Items) != 1 || got.Items[0].RepositoryID != id {
			t.Fatalf("public %s: %+v", filter, got)
		}
	}
	if got := list(t, f.mux, guest, "filter=repositories"); len(got.Items) != 0 {
		t.Fatalf("public-only repository became linked: %+v", got)
	}
	exec(t, f.db, `INSERT INTO repository_collaborators (id,repository_id,user_id,role,created_at) VALUES (?, ?, ?, 'read', ?)`, uuid.NewString(), id, guest, epoch)
	if got := list(t, f.mux, guest, "filter=repositories"); len(got.Items) != 1 || got.Items[0].RepositoryID != id {
		t.Fatalf("directly linked public repository hidden: %+v", got)
	}
	exec(t, f.db, "DELETE FROM repository_collaborators WHERE repository_id=?", id)
	if got := list(t, f.mux, guest, "filter=repositories"); len(got.Items) != 0 {
		t.Fatalf("linked listing survived removal: %+v", got)
	}
	if got := list(t, f.mux, guest, "filter=starred"); len(got.Items) != 1 {
		t.Fatalf("public access was inadvertently revoked: %+v", got)
	}
}

func TestAccessPagination(t *testing.T) {
	f := newFixture(t)
	seen := make(map[string]bool)
	for n := range 25 {
		repository(t, f.db, fmt.Sprintf("repository-%02d", n), "private", "active")
	}
	first := list(t, f.mux, owner, "filter=repositories")
	if len(first.Items) != 24 || first.Next == nil || *first.Next != 24 {
		t.Fatalf("page one: %+v", first)
	}
	for _, item := range first.Items {
		seen[item.ID] = true
	}
	last := list(t, f.mux, owner, "filter=repositories&offset=24")
	if len(last.Items) != 1 || last.Next != nil || seen[last.Items[0].ID] {
		t.Fatalf("last page: %+v", last)
	}
}

func todoPage(t *testing.T, mux *http.ServeMux, user string, offset int) (page, int) {
	t.Helper()
	rec := hit(t, mux, http.MethodGet, fmt.Sprintf("/todos?offset=%d", offset), user, "", http.StatusOK, false)
	var result struct {
		page
		Total int `json:"total"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Items == nil {
		t.Fatal("empty todos must be []")
	}
	return result.page, result.Total
}

func TestTodosArePersistentPrivateAndRemoveOnlyCallerEntry(t *testing.T) {
	f := newFixture(t)
	id := repository(t, f.db, "public-todo", "public", "active")
	issueID := uuid.NewString()
	exec(t, f.db, `INSERT INTO issues (id, repository_id, author_id, title, body, state, created_at)
		VALUES (?, ?, ?, 'Review this issue', '', 'open', ?)`, issueID, id, owner, epoch)
	body := fmt.Sprintf(`{"kind":"issue","id":%q}`, issueID)
	hit(t, f.mux, http.MethodGet, "/todos", "", "", http.StatusUnauthorized, false)
	hit(t, f.mux, http.MethodPost, "/todos", owner, body, http.StatusUnauthorized, false)
	hit(t, f.mux, http.MethodPost, "/todos", owner, body, http.StatusNoContent, true)
	hit(t, f.mux, http.MethodPost, "/todos", owner, body, http.StatusNoContent, true)
	hit(t, f.mux, http.MethodPost, "/todos", guest, body, http.StatusNoContent, true)
	_, mux := open(t, f.url)
	got, total := todoPage(t, mux, owner, 0)
	if total != 1 || len(got.Items) != 1 || got.Items[0].Title != "Review this issue" || got.Items[0].Href != "/owner/public-todo/issues/"+issueID {
		t.Fatalf("owner todos: %+v, total %d", got, total)
	}
	for range 2 {
		hit(t, mux, http.MethodDelete, "/todos/issue/"+issueID, guest, "", http.StatusNoContent, true)
	}
	if got, total := todoPage(t, mux, guest, 0); total != 0 || len(got.Items) != 0 {
		t.Fatalf("completed: %+v, total %d", got, total)
	}
	if got, total := todoPage(t, mux, owner, 0); total != 1 || len(got.Items) != 1 {
		t.Fatalf("other user's to-do changed: %+v, total %d", got, total)
	}
	exec(t, f.db, "UPDATE repositories SET issues_enabled = ? WHERE id = ?", false, id)
	if got, total := todoPage(t, mux, owner, 0); total != 0 || len(got.Items) != 0 {
		t.Fatalf("disabled issue remained in count/page: %+v, total %d", got, total)
	}
	hit(t, mux, http.MethodDelete, "/todos/issue/"+issueID, owner, "", http.StatusNoContent, true)
}

func TestTodoPaginationAndVisibility(t *testing.T) {
	f := newFixture(t)
	for n := range 25 {
		id := repository(t, f.db, fmt.Sprintf("todo-repo-%02d", n), "public", "active")
		body := fmt.Sprintf(`{"kind":"repository","id":%q}`, id)
		hit(t, f.mux, http.MethodPost, "/todos", guest, body, http.StatusNoContent, true)
	}
	private := repository(t, f.db, "private-todo", "private", "active")
	body := fmt.Sprintf(`{"kind":"repository","id":%q}`, private)
	hit(t, f.mux, http.MethodPost, "/todos", guest, body, http.StatusNotFound, true)
	exec(t, f.db, `INSERT INTO repository_collaborators (id, repository_id, user_id, role, created_at)
		VALUES (?, ?, ?, 'read', ?)`, uuid.NewString(), private, guest, epoch)
	hit(t, f.mux, http.MethodPost, "/todos", guest, body, http.StatusNoContent, true)
	first, total := todoPage(t, f.mux, guest, 0)
	if total != 26 || len(first.Items) != 24 || first.Next == nil || *first.Next != 24 || first.Items[0].ID != private {
		t.Fatalf("first page: %+v, total %d", first, total)
	}
	exec(t, f.db, "DELETE FROM repository_collaborators WHERE repository_id = ?", private)
	after, total := todoPage(t, f.mux, guest, 0)
	if total != 25 || len(after.Items) != 24 || after.Items[0].ID == private {
		t.Fatalf("revocation: %+v, total %d", after, total)
	}
	last, total := todoPage(t, f.mux, guest, *after.Next)
	if total != 25 || len(last.Items) != 1 || last.Next != nil || last.Items[0].ID == private {
		t.Fatalf("last page: %+v, total %d", last, total)
	}
}
