package issueapi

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

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	sourcestore "github.com/Open-VCS/SourceLab/internal/store"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

const dependencyOwner = "repo-owner-1"

func dependencyIssue(t *testing.T, s *sqlStore, repository, title string) issueDTO {
	t.Helper()
	item, err := s.createIssue(t.Context(), repository, dependencyOwner, title, "", issueCreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	return item
}

func TestIssueDependenciesDirectionAndPermissions(t *testing.T) {
	s, seed := newIssueTestStore(t)
	exec := func(query string, args ...any) {
		t.Helper()
		if err := s.orm.WithContext(t.Context()).Exec(query, args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	const reader, outsider = "dependency-reader", "dependency-outsider"
	for _, actor := range []string{reader, outsider} {
		exec("INSERT INTO users(id,username,email,created_at) VALUES (?,?,?,'2026-12-17')", actor, actor, actor+"@example.test")
	}
	insertIssueCollaborator(t, s, seed.repository, reader, "read")
	otherRepository := uuid.NewString()
	insertIssueRepository(t, s, seed, otherRepository, "private")
	a := dependencyIssue(t, s, seed.repository, "First dependency fixture")
	b := dependencyIssue(t, s, seed.repository, "Second dependency fixture")
	c := dependencyIssue(t, s, seed.repository, "Third dependency fixture")
	other := dependencyIssue(t, s, otherRepository, "Private foreign title")
	resolve := func(r *http.Request) (string, error) { return r.Header.Get("X-Test-Actor"), nil }
	mux := http.NewServeMux()
	Register(mux, s.db, resolve)
	path := func(repo, issue string) string { return "/api/v1/repos/" + repo + "/issues/" + issue + "/dependencies" }
	aa, bb, cc := path(seed.repository, a.ID), path(seed.repository, b.ID), path(seed.repository, c.ID)
	call := func(h http.Handler, method, url, actor string, want int) issueDependencies {
		t.Helper()
		req := httptest.NewRequest(method, url, nil)
		req.Header.Set("X-Test-Actor", actor)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != want || strings.Contains(rec.Body.String(), "Private foreign title") {
			t.Fatalf("%s %s for %s: got HTTP %d, want %d: %s", method, url, actor, rec.Code, want, rec.Body)
		}
		if want != 200 {
			return issueDependencies{}
		}
		if rec.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatal("viewer-specific dependency response must not be cached")
		}
		var view issueDependencies
		if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil {
			t.Fatal(err)
		}
		return view
	}
	if empty := call(mux, "GET", aa, dependencyOwner, 200); !empty.CanEdit || empty.BlockedBy == nil || empty.Blocks == nil || empty.Limit != maxIssueDependencies {
		t.Fatalf("invalid empty graph: %+v", empty)
	}
	call(mux, "GET", aa, "", 404)
	call(mux, "GET", aa, outsider, 404)
	call(mux, "GET", path(otherRepository, a.ID), dependencyOwner, 404)
	call(mux, "POST", aa+"/blocks/"+b.ID, "", 401)
	call(mux, "POST", aa+"/blocks/"+b.ID, outsider, 404)
	call(mux, "POST", aa+"/blocks/"+b.ID, reader, 403)
	call(mux, "POST", aa+"/blocks/"+other.ID, dependencyOwner, 404)
	call(mux, "POST", aa+"/invalid/"+b.ID, dependencyOwner, 422)
	call(mux, "POST", aa+"/blocked_by/"+strings.ToUpper(a.ID), dependencyOwner, 409)

	call(mux, "POST", aa+"/blocks/"+b.ID, dependencyOwner, 204)
	call(mux, "POST", bb+"/blocked_by/"+a.ID, dependencyOwner, 409)
	call(mux, "POST", aa+"/blocked_by/"+c.ID, dependencyOwner, 204)
	call(mux, "POST", bb+"/blocks/"+c.ID, dependencyOwner, 409)
	if _, err := s.closeIssue(t.Context(), b.ID, dependencyOwner); err != nil {
		t.Fatal(err)
	}
	if view := call(mux, "GET", aa, reader, 200); view.CanEdit || len(view.Blocks) != 1 || view.Blocks[0].ID != b.ID ||
		view.Blocks[0].State != "closed" || view.Blocks[0].Number == nil || *view.Blocks[0].Number != 2 ||
		len(view.BlockedBy) != 1 || view.BlockedBy[0].ID != c.ID || view.BlockedBy[0].State != "open" {
		t.Fatalf("wrong projection, number, or current linked issue state: %+v", view)
	}
	if inverse := call(mux, "GET", bb, dependencyOwner, 200); len(inverse.BlockedBy) != 1 || inverse.BlockedBy[0].ID != a.ID ||
		inverse.BlockedBy[0].State != "open" || len(inverse.Blocks) != 0 {
		t.Fatalf("wrong inverse view, or dependency changed issue status: %+v", inverse)
	}
	exec("UPDATE repositories SET archived=TRUE WHERE id=?", seed.repository)
	if view := call(mux, "GET", aa, dependencyOwner, 200); view.CanEdit || len(view.Blocks) != 1 {
		t.Fatalf("archived dependencies should be browseable: %+v", view)
	}
	call(mux, "DELETE", aa+"/blocks/"+b.ID, dependencyOwner, 403)
	exec("UPDATE repositories SET archived=FALSE,issues_enabled=FALSE WHERE id=?", seed.repository)
	call(mux, "GET", aa, dependencyOwner, 409)
	call(mux, "DELETE", aa+"/blocks/"+b.ID, dependencyOwner, 409)
	exec("UPDATE repositories SET issues_enabled=TRUE,visibility='public' WHERE id=?", seed.repository)
	if view := call(mux, "GET", aa, "", 200); view.CanEdit || len(view.BlockedBy) != 1 {
		t.Fatalf("unexpected anonymous public view: %+v", view)
	}
	exec("UPDATE users SET suspended=TRUE WHERE id=?", dependencyOwner)
	call(mux, "DELETE", aa+"/blocks/"+b.ID, dependencyOwner, 403)
	exec("UPDATE users SET suspended=FALSE WHERE id=?", dependencyOwner)
	readOnly, err := instanceconfig.Open(filepath.Join(t.TempDir(), "sourcelab.toml"), instanceconfig.Options{
		Getenv: func(key string) (string, bool) { return "true", key == "SOURCELAB_READ_ONLY" },
	})
	if err != nil {
		t.Fatal(err)
	}
	readonlyMux := http.NewServeMux()
	RegisterWithConfiguration(readonlyMux, s.db, resolve, readOnly)
	if view := call(readonlyMux, "GET", aa, dependencyOwner, 200); view.CanEdit || len(view.Blocks) != 1 {
		t.Fatalf("unexpected read-only dependency view: %+v", view)
	}
	call(readonlyMux, "POST", aa+"/blocks/"+c.ID, dependencyOwner, 403)
	call(readonlyMux, "DELETE", bb+"/blocked_by/"+a.ID, dependencyOwner, 403)
	call(mux, "DELETE", bb+"/blocked_by/"+a.ID, dependencyOwner, 204)
	if len(call(mux, "GET", aa, dependencyOwner, 200).Blocks) != 0 || len(call(mux, "GET", bb, dependencyOwner, 200).BlockedBy) != 0 {
		t.Fatal("removing from the reverse direction must update both views")
	}

	call(mux, "POST", aa+"/blocks/"+b.ID, dependencyOwner, 204)
	if err := s.orm.Transaction(func(tx *gorm.DB) error { return DeleteExactIssue(tx, seed.repository, a.ID) }); err != nil {
		t.Fatal(err)
	}
	if len(call(mux, "GET", cc, dependencyOwner, 200).Blocks) != 0 || len(call(mux, "GET", bb, dependencyOwner, 200).BlockedBy) != 0 {
		t.Fatal("admin deletion left incoming or outgoing edges")
	}
	call(mux, "POST", cc+"/blocks/"+b.ID, dependencyOwner, 204)
	if err := s.deleteIssue(t.Context(), b.ID, dependencyOwner); err != nil {
		t.Fatal(err)
	}
	var remaining int64
	if err := s.orm.Model(&sourcestore.IssueDependency{}).Count(&remaining).Error; err != nil || remaining != 0 {
		t.Fatalf("ordinary deletion left %d dependency rows: %v", remaining, err)
	}
}

func TestConcurrentIssueDependencyMutations(t *testing.T) {
	s, seed := newIssueTestStore(t)
	var path string
	if err := s.db.QueryRowContext(t.Context(), "SELECT file FROM pragma_database_list WHERE name='main'").Scan(&path); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec("PRAGMA busy_timeout=5000"); err != nil {
		t.Fatal(err)
	}
	secondDB, err := sourcestore.Open(t.Context(), "sqlite://"+path+"?mode=rwc")
	if err != nil {
		t.Fatal(err)
	}
	defer secondDB.Close()
	second := newSQLStore(secondDB)
	for _, kind := range []string{"same canonical edge", "reciprocal", "transitive cycle"} {
		t.Run(kind, func(t *testing.T) {
			a := dependencyIssue(t, s, seed.repository, "Issue A").ID
			b := dependencyIssue(t, s, seed.repository, "Issue B").ID
			c := dependencyIssue(t, s, seed.repository, "Issue C").ID
			attempt := func(db *sqlStore, issue, other, direction string) func(context.Context) error {
				return func(ctx context.Context) error {
					return db.changeIssueDependency(ctx, seed.repository, issue, other, direction, dependencyOwner, true)
				}
			}
			one := attempt(s, a, b, "blocks")
			two := attempt(second, b, a, "blocked_by")
			switch kind {
			case "reciprocal":
				two = attempt(second, b, a, "blocks")
			case "transitive cycle":
				if err := one(t.Context()); err != nil {
					t.Fatal(err)
				}
				one, two = attempt(s, b, c, "blocks"), attempt(second, c, a, "blocks")
			}
			start := make(chan struct{})
			results := make(chan error, 2)
			for _, operation := range []func(context.Context) error{one, two} {
				go func() { <-start; results <- operation(t.Context()) }()
			}
			close(start)
			first, last := <-results, <-results
			if !((first == nil && errors.Is(last, errConflict)) || (last == nil && errors.Is(first, errConflict))) {
				t.Fatalf("expected one committed edge and one conflict, got %v and %v", first, last)
			}
		})
	}
}

func TestIssueDependencyDirectionLimit(t *testing.T) {
	s, seed := newIssueTestStore(t)
	source := dependencyIssue(t, s, seed.repository, "Source").ID
	target := dependencyIssue(t, s, seed.repository, "Target").ID
	other := dependencyIssue(t, s, seed.repository, "Unrelated").ID
	add := func(a, b string) error {
		return s.changeIssueDependency(t.Context(), seed.repository, a, b, "blocks", dependencyOwner, true)
	}
	edges := make([]sourcestore.IssueDependency, 0, 2*maxIssueDependencies)
	for n := range maxIssueDependencies {
		item := dependencyIssue(t, s, seed.repository, fmt.Sprintf("Bound %d", n)).ID
		edges = append(edges,
			sourcestore.IssueDependency{RepositoryID: seed.repository, BlockerID: source, BlockedID: item},
			sourcestore.IssueDependency{RepositoryID: seed.repository, BlockerID: item, BlockedID: target},
		)
	}
	if err := s.orm.Create(&edges).Error; err != nil {
		t.Fatal(err)
	}
	if err := add(source, other); !errors.Is(err, errConflict) {
		t.Fatalf("expected outgoing size conflict, got %v", err)
	}
	if err := add(other, target); !errors.Is(err, errConflict) {
		t.Fatalf("expected incoming size conflict, got %v", err)
	}
	if err := add(other, source); err != nil {
		t.Fatalf("incoming capacity must remain independent of outgoing: %v", err)
	}
	view, err := s.readIssueDependencies(t.Context(), seed.repository, source, dependencyOwner)
	if err != nil || len(view.Blocks) != maxIssueDependencies || len(view.BlockedBy) != 1 {
		t.Fatalf("invalid bounded relationship view: %+v (%v)", view, err)
	}
}
