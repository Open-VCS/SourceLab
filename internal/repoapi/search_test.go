package repoapi

import (
	"database/sql"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func insertSearchRepository(t *testing.T, db *sql.DB, seed testSeed, slug, description, visibility, state string) (string, string) {
	t.Helper()
	id := uuid.NewString()
	storageID := uuid.NewString()
	if _, err := db.Exec(`
		INSERT INTO repositories
			(id, project_id, storage_id, owner_id, slug, description, visibility,
			 issues_enabled, pulls_enabled, lore_repository_id, lore_remote_name,
			 provisioning_state, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, 1, 1, ?, ?, ?, ?)`,
		id, seed.ProjectID, storageID, seed.OwnerID, slug, description, visibility,
		"lore-"+id, "owner/"+slug, state, nowTimestamp()); err != nil {
		t.Fatal(err)
	}
	return id, storageID
}

func TestSearchRepositoriesFiltersByVisibility(t *testing.T) {
	db := newTestDB(t)
	seed := seedBase(t, db)
	mux := newTestMux(t, db, &fakeCLI{}, t.TempDir())

	publicID, publicStorageID := insertSearchRepository(t, db, seed, "Public-API", "Payments service", "public", "active")
	privateID, _ := insertSearchRepository(t, db, seed, "secret-api", "Internal API", "private", "active")
	insertSearchRepository(t, db, seed, "unrelated", "Documentation", "public", "active")
	insertSearchRepository(t, db, seed, "failed-api", "Broken API", "public", "failed")

	// Anonymous callers only see active public repositories.
	rec := request(t, mux, http.MethodGet, "/api/v1/search/repositories?q=api", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("anonymous search status = %d, body = %s", rec.Code, rec.Body)
	}
	anonymous := decode[[]repositoryResponse](t, rec)
	if len(anonymous) != 1 || anonymous[0].ID != publicID {
		t.Fatalf("anonymous search = %+v", anonymous)
	}
	if anonymous[0].Owner != "owner" || anonymous[0].LoreRemoteURL != nil {
		t.Fatalf("unexpected anonymous result: %+v", anonymous[0])
	}
	if strings.Contains(rec.Body.String(), publicStorageID) {
		t.Fatalf("search response leaked a storage ID: %s", rec.Body)
	}

	// An outsider cannot see the private repository.
	outsider := decode[[]repositoryResponse](t, request(t, mux, http.MethodGet,
		"/api/v1/search/repositories?q=api", seed.OutsiderID, nil))
	if len(outsider) != 1 || outsider[0].ID != publicID {
		t.Fatalf("outsider search = %+v", outsider)
	}

	// The owner sees both active repositories but never the failed one.
	owner := decode[[]repositoryResponse](t, request(t, mux, http.MethodGet,
		"/api/v1/search/repositories?q=api", seed.OwnerID, nil))
	if len(owner) != 2 {
		t.Fatalf("owner search = %+v", owner)
	}
	seen := map[string]bool{}
	for _, repo := range owner {
		seen[repo.ID] = true
	}
	if !seen[publicID] || !seen[privateID] {
		t.Fatalf("owner search missing repositories: %+v", owner)
	}

	// A read collaborator gains access to the private repository.
	if _, err := db.Exec(`
		INSERT INTO repository_collaborators (id, repository_id, user_id, role, created_at)
		VALUES (?, ?, ?, 'read', ?)`,
		uuid.NewString(), privateID, seed.OutsiderID, nowTimestamp()); err != nil {
		t.Fatal(err)
	}
	collaborator := decode[[]repositoryResponse](t, request(t, mux, http.MethodGet,
		"/api/v1/search/repositories?q=api", seed.OutsiderID, nil))
	if len(collaborator) != 2 {
		t.Fatalf("collaborator search = %+v", collaborator)
	}
}

func TestSearchRepositoriesIsCaseInsensitiveAcrossFields(t *testing.T) {
	db := newTestDB(t)
	seed := seedBase(t, db)
	mux := newTestMux(t, db, &fakeCLI{}, t.TempDir())

	publicID, _ := insertSearchRepository(t, db, seed, "Payments-Service", "Billing API", "public", "active")

	// Uppercase query matches a mixed-case slug.
	for _, query := range []string{"PAYMENTS", "payments", "PaYmEnTs"} {
		results := decode[[]repositoryResponse](t, request(t, mux, http.MethodGet,
			"/api/v1/search/repositories?q="+query, "", nil))
		if len(results) != 1 || results[0].ID != publicID {
			t.Fatalf("query %q = %+v", query, results)
		}
	}

	// Case-insensitive description matching.
	results := decode[[]repositoryResponse](t, request(t, mux, http.MethodGet,
		"/api/v1/search/repositories?q=BILLING", "", nil))
	if len(results) != 1 || results[0].ID != publicID {
		t.Fatalf("description search = %+v", results)
	}

	// Case-insensitive owner username matching.
	results = decode[[]repositoryResponse](t, request(t, mux, http.MethodGet,
		"/api/v1/search/repositories?q=OWNER", "", nil))
	if len(results) != 1 || results[0].ID != publicID {
		t.Fatalf("owner search = %+v", results)
	}

	// No match yields an empty array, not null.
	rec := request(t, mux, http.MethodGet, "/api/v1/search/repositories?q=absent", "", nil)
	if strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Fatalf("empty search body = %s", rec.Body)
	}
}

func TestSearchRepositoriesBoundsAndPagination(t *testing.T) {
	db := newTestDB(t)
	seed := seedBase(t, db)
	mux := newTestMux(t, db, &fakeCLI{}, t.TempDir())

	insertSearchRepository(t, db, seed, "alpha-api", "", "public", "active")
	insertSearchRepository(t, db, seed, "beta-api", "", "public", "active")
	insertSearchRepository(t, db, seed, "gamma-api", "", "public", "active")

	limited := decode[[]repositoryResponse](t, request(t, mux, http.MethodGet,
		"/api/v1/search/repositories?q=api&limit=1", "", nil))
	if len(limited) != 1 || limited[0].Slug != "alpha-api" {
		t.Fatalf("limited search = %+v", limited)
	}

	page := decode[[]repositoryResponse](t, request(t, mux, http.MethodGet,
		"/api/v1/search/repositories?q=api&limit=1&offset=1", "", nil))
	if len(page) != 1 || page[0].Slug != "beta-api" {
		t.Fatalf("offset search = %+v", page)
	}

	clamped := decode[[]repositoryResponse](t, request(t, mux, http.MethodGet,
		"/api/v1/search/repositories?q=api&limit=500", "", nil))
	if len(clamped) != 3 {
		t.Fatalf("clamped search = %+v", clamped)
	}

	if rec := request(t, mux, http.MethodGet,
		"/api/v1/search/repositories?q=api&limit=abc", "", nil); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("invalid limit status = %d", rec.Code)
	}
	if rec := request(t, mux, http.MethodGet,
		"/api/v1/search/repositories?q=api&offset=-1", "", nil); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("invalid offset status = %d", rec.Code)
	}

	// Blank queries return an empty array without scanning.
	if rec := request(t, mux, http.MethodGet, "/api/v1/search/repositories?q=", "", nil); strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Fatalf("blank search body = %s", rec.Body)
	}

	// LIKE wildcards are treated as literal text rather than wildcards.
	if rec := request(t, mux, http.MethodGet, "/api/v1/search/repositories?q=%25", "", nil); strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Fatalf("wildcard search body = %s", rec.Body)
	}
}

func TestPublicDirectoryScope(t *testing.T) {
	db := newTestDB(t)
	seed := seedBase(t, db)
	mux := newTestMux(t, db, &fakeCLI{}, t.TempDir())
	insertSearchRepository(t, db, seed, "aaa", "hidden", "private", "active")
	insertSearchRepository(t, db, seed, "bbb", "failed", "public", "failed")
	id, _ := insertSearchRepository(t, db, seed, "ccc", "published", "public", "active")
	for _, user := range []string{"", seed.OwnerID} {
		rows := decode[[]repositoryResponse](t, request(t, mux, http.MethodGet, "/api/v1/search/repositories?scope=public&limit=1", user, nil))
		if len(rows) != 1 || rows[0].ID != id {
			t.Fatalf("public scope: %+v", rows)
		}
	}
}
