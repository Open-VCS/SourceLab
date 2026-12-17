package issueapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/listpage"
	sourcestore "github.com/Open-VCS/SourceLab/internal/store"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func TestIssueDuplicateRoutesAndLifecycle(t *testing.T) {
	s, seed := newIssueTestStore(t)
	exec := func(query string, args ...any) {
		t.Helper()
		if err := s.orm.WithContext(t.Context()).Exec(query, args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	const reader = "duplicate-reader"
	const writer = "duplicate-writer"
	for _, actor := range []string{reader, writer} {
		exec("INSERT INTO users(id,username,email,created_at) VALUES (?,?,?,'2026-12-17')", actor, actor, actor+"@example.test")
	}
	insertIssueCollaborator(t, s, seed.repository, reader, "read")
	insertIssueCollaborator(t, s, seed.repository, writer, "write")
	otherRepo := uuid.NewString()
	insertIssueRepository(t, s, seed, otherRepo, "private")
	a := dependencyIssue(t, s, seed.repository, "A duplicate fixture")
	b := dependencyIssue(t, s, seed.repository, "Canonical fixture")
	c := dependencyIssue(t, s, seed.repository, "Newest duplicate fixture")
	d := dependencyIssue(t, s, seed.repository, "Other canonical fixture")
	foreign := dependencyIssue(t, s, otherRepo, "Sensitive foreign duplicate")
	if _, err := s.createComment(t.Context(), a.ID, dependencyOwner, "Historical discussion remains"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.closeIssue(t.Context(), b.ID, dependencyOwner); err != nil {
		t.Fatal(err)
	}

	resolve := func(r *http.Request) (string, error) { return r.Header.Get("X-Test-Actor"), nil }
	mux := http.NewServeMux()
	Register(mux, s.db, resolve)
	repoPath := "/api/v1/repos/" + seed.repository + "/issues"
	at := func(id string) string { return repoPath + "/" + id + "/duplicates" }
	call := func(h http.Handler, method, url, actor string, want int) *httptest.ResponseRecorder {
		t.Helper()
		request := httptest.NewRequest(method, url, nil)
		request.Header.Set("X-Test-Actor", actor)
		result := httptest.NewRecorder()
		h.ServeHTTP(result, request)
		if result.Code != want || strings.Contains(result.Body.String(), foreign.Title) {
			t.Fatalf("%s %s with %q: status=%d want=%d: %s", method, url, actor, result.Code, want, result.Body)
		}
		return result
	}
	view := func(h http.Handler, url, actor string) issueDuplicates {
		t.Helper()
		response := call(h, "GET", url, actor, 200)
		var result issueDuplicates
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil || result.Duplicates.Items == nil ||
			response.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatalf("invalid viewer-specific response: %s, %v", response.Body, err)
		}
		return result
	}
	if empty := view(mux, at(a.ID), dependencyOwner); !empty.CanEdit || empty.Canonical != nil || empty.Duplicates.Total != 0 {
		t.Fatalf("invalid empty view: %+v", empty)
	}
	call(mux, "GET", at(a.ID), "", 404)
	call(mux, "GET", "/api/v1/repos/"+otherRepo+"/issues/"+a.ID+"/duplicates", dependencyOwner, 404)
	call(mux, "PUT", at(a.ID)+"/"+b.ID, "", 401)
	call(mux, "PUT", at(a.ID)+"/"+b.ID, reader, 403)
	call(mux, "PUT", at(a.ID)+"/"+foreign.ID, dependencyOwner, 404)
	call(mux, "PUT", at(a.ID)+"/"+strings.ToUpper(a.ID), dependencyOwner, 409)
	call(mux, "PUT", at(a.ID)+"/invalid", dependencyOwner, 422)

	call(mux, "PUT", at(a.ID)+"/"+b.ID, writer, 204)
	call(mux, "PUT", at(a.ID)+"/"+b.ID, writer, 204)
	call(mux, "PUT", at(c.ID)+"/"+b.ID, writer, 204)
	call(mux, "PUT", at(a.ID)+"/"+d.ID, writer, 409)
	call(mux, "PUT", at(b.ID)+"/"+a.ID, writer, 409)
	call(mux, "PUT", at(d.ID)+"/"+a.ID, writer, 409)
	call(mux, "PUT", at(b.ID)+"/"+d.ID, writer, 409)
	if got := view(mux, at(a.ID), reader); got.CanEdit || got.Canonical == nil || got.Canonical.ID != b.ID ||
		got.Canonical.State != "closed" || got.Canonical.Number == nil || *got.Canonical.Number != 2 {
		t.Fatalf("invalid read-only duplicate view: %+v", got)
	}
	if got := view(mux, at(b.ID)+"?per_page=1&page=20", dependencyOwner); got.Canonical != nil ||
		got.Duplicates.Page != 2 || got.Duplicates.Total != 2 || len(got.Duplicates.Items) != 1 || got.Duplicates.Items[0].ID != c.ID ||
		got.Duplicates.Items[0].State != "open" {
		t.Fatalf("inverse paging, stale page clamp or source status: %+v", got)
	}
	var numberPage listpage.Result[issueDTO]
	numberResponse := call(mux, "GET", repoPath+"?number=2", reader, 200)
	if err := json.Unmarshal(numberResponse.Body.Bytes(), &numberPage); err != nil || len(numberPage.Items) != 1 || numberPage.Items[0].ID != b.ID {
		t.Fatalf("invalid exact number filter: %s: %v", numberResponse.Body, err)
	}
	call(mux, "GET", repoPath+"?number=0", reader, 400)

	// Authorization may change after the picker has loaded.
	exec("UPDATE repository_collaborators SET role='read' WHERE repository_id=? AND user_id=?", seed.repository, writer)
	call(mux, "DELETE", at(a.ID)+"/"+b.ID, writer, 403)
	exec("UPDATE users SET suspended=TRUE WHERE id=?", dependencyOwner)
	call(mux, "DELETE", at(a.ID)+"/"+b.ID, dependencyOwner, 403)
	exec("UPDATE users SET suspended=FALSE WHERE id=?", dependencyOwner)
	exec("UPDATE repositories SET archived=TRUE WHERE id=?", seed.repository)
	if got := view(mux, at(b.ID), dependencyOwner); got.CanEdit || got.Duplicates.Total != 2 {
		t.Fatalf("archived links should remain readable: %+v", got)
	}
	call(mux, "DELETE", at(a.ID)+"/"+b.ID, dependencyOwner, 403)
	exec("UPDATE repositories SET archived=FALSE,issues_enabled=FALSE WHERE id=?", seed.repository)
	call(mux, "GET", at(b.ID), dependencyOwner, 409)
	call(mux, "DELETE", at(a.ID)+"/"+b.ID, dependencyOwner, 409)
	exec("UPDATE repositories SET issues_enabled=TRUE,visibility='public' WHERE id=?", seed.repository)
	if got := view(mux, at(b.ID), ""); got.CanEdit || got.Duplicates.Total != 2 {
		t.Fatalf("invalid anonymous public view: %+v", got)
	}
	config, err := instanceconfig.Open(filepath.Join(t.TempDir(), "sourcelab.toml"), instanceconfig.Options{
		Getenv: func(key string) (string, bool) { return "true", key == "SOURCELAB_READ_ONLY" },
	})
	if err != nil {
		t.Fatal(err)
	}
	readOnly := http.NewServeMux()
	RegisterWithConfiguration(readOnly, s.db, resolve, config)
	if got := view(readOnly, at(b.ID), dependencyOwner); got.CanEdit || got.Duplicates.Total != 2 {
		t.Fatalf("link editing exposed in read-only mode: %+v", got)
	}
	call(readOnly, "DELETE", at(a.ID)+"/"+b.ID, dependencyOwner, 403)

	if err := s.orm.Transaction(func(tx *gorm.DB) error { return DeleteExactIssue(tx, seed.repository, b.ID) }); !errors.Is(err, ErrIssueHasDuplicates) {
		t.Fatalf("exact admin deletion must require removing links: %v", err)
	}
	call(mux, "DELETE", repoPath+"/"+b.ID, dependencyOwner, 409)
	call(mux, "DELETE", at(a.ID)+"/"+b.ID, dependencyOwner, 204)
	call(mux, "DELETE", at(a.ID)+"/"+b.ID, dependencyOwner, 204)
	call(mux, "PUT", at(a.ID)+"/"+d.ID, dependencyOwner, 204)
	call(mux, "DELETE", at(a.ID)+"/"+b.ID, dependencyOwner, 204)
	if got := view(mux, at(a.ID), dependencyOwner); got.Canonical == nil || got.Canonical.ID != d.ID {
		t.Fatalf("stale removal affected a different link: %+v", got)
	}
	if comments, total, err := s.listIssueComments(t.Context(), a.ID, 20, 0); err != nil || total != 1 || comments[0].Body != "Historical discussion remains" {
		t.Fatalf("duplicate link altered discussion: %+v %v", comments, err)
	}
	call(mux, "DELETE", repoPath+"/"+c.ID, dependencyOwner, 204)
	if got := view(mux, at(b.ID), dependencyOwner); got.Duplicates.Total != 0 {
		t.Fatalf("deleting a duplicate left a dangling edge: %+v", got)
	}
	call(mux, "DELETE", repoPath+"/"+b.ID, dependencyOwner, 204)
	if got := view(mux, at(a.ID), dependencyOwner); got.Canonical == nil || got.Canonical.ID != d.ID {
		t.Fatalf("unrelated canonical deletion changed the relationship: %+v", got)
	}
}

func TestConcurrentIssueDuplicateGraphMutations(t *testing.T) {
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
	for _, kind := range []string{"two targets", "reciprocal", "chain", "identical", "canonical deletion"} {
		t.Run(kind, func(t *testing.T) {
			ctx := t.Context()
			makeIssue := func(title string) string { return dependencyIssue(t, s, seed.repository, title).ID }
			a, b, c := makeIssue("source "+kind), makeIssue("target "+kind), makeIssue("other "+kind)
			start, results := make(chan struct{}), make(chan error, 2)
			link := func(db *sqlStore, source, canonical string) error {
				return db.changeIssueDuplicate(ctx, sourcestore.IssueDuplicate{
					RepositoryID: seed.repository, DuplicateID: source, CanonicalID: canonical,
				}, dependencyOwner, true)
			}
			go func() { <-start; results <- link(s, a, b) }()
			go func() {
				<-start
				switch kind {
				case "reciprocal":
					results <- link(second, b, a)
				case "chain":
					results <- link(second, b, c)
				case "identical":
					results <- link(second, a, b)
				case "canonical deletion":
					results <- second.deleteIssue(ctx, b, dependencyOwner)
				default:
					results <- link(second, a, c)
				}
			}()
			close(start)
			succeeded := 0
			for i := 0; i < 2; i++ {
				if err := <-results; err == nil {
					succeeded++
				} else if !errors.Is(err, errConflict) && !(kind == "canonical deletion" && errors.Is(err, errNotFound)) {
					t.Fatal(err)
				}
			}
			want := 1
			if kind == "identical" {
				want = 2
			}
			if succeeded != want {
				t.Fatalf("committed %d changes; want %d", succeeded, want)
			}
		})
	}
}
