package issueapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	sourcestore "github.com/Open-VCS/SourceLab/internal/store"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func TestIssueHierarchyRoutesRespectScopeAndLifecycle(t *testing.T) {
	s, seed := newIssueTestStore(t)
	ctx := t.Context()
	exec := func(query string, args ...any) {
		t.Helper()
		if err := s.orm.WithContext(ctx).Exec(query, args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	const owner = "repo-owner-1"
	const reader = "hierarchy-reader"
	const outsider = "hierarchy-outsider"
	for _, actor := range []string{reader, outsider} {
		exec("INSERT INTO users(id,username,email,created_at) VALUES (?,?,?,'2026-12-17')", actor, actor, actor+"@example.test")
	}
	insertIssueCollaborator(t, s, seed.repository, reader, "read")
	anotherRepository := uuid.NewString()
	insertIssueRepository(t, s, seed, anotherRepository, "private")
	newIssue := func(repository, title string) issueDTO {
		t.Helper()
		item, err := s.createIssue(ctx, repository, owner, title, "", issueCreateOptions{})
		if err != nil {
			t.Fatal(err)
		}
		return item
	}
	parent := newIssue(seed.repository, "Parent issue")
	child := newIssue(seed.repository, "Child issue")
	grandchild := newIssue(seed.repository, "Grandchild issue")
	other := newIssue(anotherRepository, "Private foreign title")
	mux := http.NewServeMux()
	resolve := func(r *http.Request) (string, error) { return r.Header.Get("X-Test-Actor"), nil }
	Register(mux, s.db, resolve)
	path := func(repo, issue string) string { return "/api/v1/repos/" + repo + "/issues/" + issue + "/sub-issues" }
	p, c, g := path(seed.repository, parent.ID), path(seed.repository, child.ID), path(seed.repository, grandchild.ID)
	call := func(handler http.Handler, method, url, actor string, status int) issueHierarchy {
		t.Helper()
		r := httptest.NewRequest(method, url, nil)
		r.Header.Set("X-Test-Actor", actor)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, r)
		if rec.Code != status || strings.Contains(rec.Body.String(), "Private foreign title") {
			t.Fatalf("%s %s for %s: HTTP %d want %d: %s", method, url, actor, rec.Code, status, rec.Body)
		}
		var view issueHierarchy
		if status == http.StatusOK {
			if rec.Header().Get("Cache-Control") != "private, no-store" {
				t.Fatal("viewer-dependent issue links must be uncached")
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil {
				t.Fatal(err)
			}
		}
		return view
	}
	if empty := call(mux, "GET", p, owner, 200); !empty.CanEdit || empty.Parent != nil || empty.Children == nil || len(empty.Children) != 0 {
		t.Fatalf("inconsistent empty relationship state: %+v", empty)
	}
	for _, actor := range []string{"", outsider} {
		call(mux, "GET", p, actor, 404)
	}
	call(mux, "PUT", p+"/"+child.ID, "", 401)
	call(mux, "PUT", p+"/"+child.ID, outsider, 404)
	call(mux, "PUT", p+"/"+child.ID, reader, 403)
	call(mux, "PUT", p+"/"+other.ID, owner, 404)
	call(mux, "GET", path(anotherRepository, parent.ID), owner, 404)
	call(mux, "PUT", p+"/"+strings.ToUpper(parent.ID), owner, 409)
	call(mux, "PUT", p+"/"+child.ID, owner, 204)
	call(mux, "PUT", p+"/"+child.ID, owner, 204)
	call(mux, "PUT", c+"/"+grandchild.ID, owner, 204)
	call(mux, "PUT", g+"/"+parent.ID, owner, 409)
	call(mux, "PUT", g+"/"+child.ID, owner, 409)
	if got := call(mux, "GET", p, reader, 200); got.CanEdit || got.Parent != nil || len(got.Children) != 1 ||
		got.Children[0].ID != child.ID || got.Children[0].Number == nil || *got.Children[0].Number != 2 || got.Children[0].State != "open" {
		t.Fatalf("invalid child projection: %+v", got)
	}
	if got := call(mux, "GET", c, owner, 200); got.Parent == nil || got.Parent.ID != parent.ID || len(got.Children) != 1 {
		t.Fatalf("invalid parent projection: %+v", got)
	}
	// Disabling creation does not disable edits to existing issues.
	exec("UPDATE repositories SET pause_new_issues=TRUE WHERE id=?", seed.repository)
	call(mux, "DELETE", p+"/"+child.ID, owner, 204)
	call(mux, "PUT", p+"/"+child.ID, owner, 204)
	exec("UPDATE repositories SET archived=TRUE WHERE id=?", seed.repository)
	if got := call(mux, "GET", p, owner, 200); got.CanEdit || len(got.Children) != 1 {
		t.Fatalf("invalid archived view: %+v", got)
	}
	call(mux, "DELETE", p+"/"+child.ID, owner, 403)
	exec("UPDATE repositories SET archived=FALSE,issues_enabled=FALSE WHERE id=?", seed.repository)
	call(mux, "GET", p, owner, 409)
	call(mux, "DELETE", p+"/"+child.ID, owner, 409)
	exec("UPDATE repositories SET issues_enabled=TRUE,visibility='public' WHERE id=?", seed.repository)
	if got := call(mux, "GET", p, "", 200); got.CanEdit || len(got.Children) != 1 {
		t.Fatalf("invalid public view: %+v", got)
	}
	exec("UPDATE users SET suspended=TRUE WHERE id=?", owner)
	call(mux, "DELETE", p+"/"+child.ID, owner, 403)
	exec("UPDATE users SET suspended=FALSE WHERE id=?", owner)
	readOnly, err := instanceconfig.Open(filepath.Join(t.TempDir(), "sourcelab.toml"), instanceconfig.Options{
		Getenv: func(key string) (string, bool) { return "true", key == "SOURCELAB_READ_ONLY" },
	})
	if err != nil {
		t.Fatal(err)
	}
	readOnlyMux := http.NewServeMux()
	RegisterWithConfiguration(readOnlyMux, s.db, resolve, readOnly)
	if got := call(readOnlyMux, "GET", p, owner, 200); got.CanEdit || len(got.Children) != 1 {
		t.Fatalf("invalid read-only view: %+v", got)
	}
	call(readOnlyMux, "DELETE", p+"/"+child.ID, owner, 403)
	if err := s.orm.Transaction(func(tx *gorm.DB) error { return DeleteExactIssue(tx, seed.repository, child.ID) }); err != nil {
		t.Fatal(err)
	}
	if len(call(mux, "GET", p, owner, 200).Children) != 0 || call(mux, "GET", g, owner, 200).Parent != nil {
		t.Fatal("administrative deletion did not unlink both directions")
	}
	call(mux, "PUT", p+"/"+grandchild.ID, owner, 204)
	req := httptest.NewRequest("DELETE", "/api/v1/repos/"+seed.repository+"/issues/"+parent.ID, nil)
	req.Header.Set("X-Test-Actor", owner)
	res := httptest.NewRecorder()
	mux.ServeHTTP(res, req)
	if res.Code != 204 || call(mux, "GET", g, owner, 200).Parent != nil {
		t.Fatalf("ordinary deletion did not remove parent relationship: %d %s", res.Code, res.Body)
	}
}

func TestConcurrentIssueHierarchyMutations(t *testing.T) {
	s, seed := newIssueTestStore(t)
	ctx := t.Context()
	var path string
	if err := s.db.QueryRowContext(ctx, "SELECT file FROM pragma_database_list WHERE name='main'").Scan(&path); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec("PRAGMA busy_timeout=5000"); err != nil {
		t.Fatal(err)
	}
	secondDB, err := sourcestore.Open(ctx, "sqlite://"+path+"?mode=rwc")
	if err != nil {
		t.Fatal(err)
	}
	defer secondDB.Close()
	second := newSQLStore(secondDB)
	for _, kind := range []string{"reciprocal edges", "two parents"} {
		t.Run(kind, func(t *testing.T) {
			ctx := t.Context()
			create := func(title string) string {
				t.Helper()
				item, err := s.createIssue(ctx, seed.repository, "repo-owner-1", title, "", issueCreateOptions{})
				if err != nil {
					t.Fatal(err)
				}
				return item.ID
			}
			a, b, c := create("First issue"), create("Second issue"), create("Third issue")
			attempt := func(db *sqlStore, parent, child string) func(context.Context) error {
				return func(ctx context.Context) error {
					return db.changeSubIssue(ctx, seed.repository, parent, child, "repo-owner-1", true)
				}
			}
			one, two := attempt(s, a, b), attempt(second, b, a)
			if kind == "two parents" {
				two = attempt(second, c, b)
			}
			start := make(chan struct{})
			results := make(chan error, 2)
			for _, operation := range []func(context.Context) error{one, two} {
				go func() { <-start; results <- operation(ctx) }()
			}
			close(start)
			first, last := <-results, <-results
			if !((first == nil && errors.Is(last, errConflict)) || (last == nil && errors.Is(first, errConflict))) {
				t.Fatalf("expected exactly one commit and one constraint conflict, got %v and %v", first, last)
			}
		})
	}
}
