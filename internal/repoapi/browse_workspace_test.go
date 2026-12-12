package repoapi

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBrowseWorkspacePreservesRouteChecks(t *testing.T) {
	db := newTestDB(t)
	seed := seedBase(t, db)
	public, publicStorage := insertActiveRepository(t, db, seed, "public")
	private, privateStorage := insertActiveRepository(t, db, seed, "private")
	badStorage, _ := insertActiveRepository(t, db, seed, "private")
	if _, err := db.Exec("UPDATE repositories SET storage_id = ? WHERE id = ?", "invalid-storage-id", badStorage); err != nil {
		t.Fatal(err)
	}

	root := t.TempDir()
	for _, storage := range []string{publicStorage, privateStorage} {
		if err := os.Mkdir(filepath.Join(root, storage), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	cli := &revisionFake{
		byPath: map[string]map[string][]byte{"README.md": {latestRevision: []byte("Sample readme\n")}},
		latest: latestRevision,
	}
	ready := newTestMux(t, db, cli, root)
	unavailable := newTestMux(t, db, nil, root)
	revision := strings.Repeat("a", 64)
	const missing = "11111111-2222-4333-8444-555555555555"

	for _, route := range []struct {
		name, query, badQuery, invalidMessage, cacheControl string
	}{
		{name: "tree", badQuery: "?revision=bad-revision", invalidMessage: "invalid revision"},
		{name: "history", badQuery: "?limit=0", invalidMessage: "invalid history limit"},
		{name: "readme", badQuery: "?revision=bad-revision", invalidMessage: "invalid revision"},
		{name: "compare", query: "?base=" + revision + "&head=" + revision, badQuery: "?base=bad-revision", invalidMessage: "invalid base revision", cacheControl: "private, no-store"},
	} {
		t.Run(route.name, func(t *testing.T) {
			for _, c := range []struct {
				name, repo, user, message string
				unavailable, invalidQuery bool
				status                    int
			}{
				{name: "invalid ID before readiness and query", repo: "not-a-uuid", unavailable: true, invalidQuery: true, status: 422, message: "invalid repository ID"},
				{name: "readiness before repository lookup", repo: missing, unavailable: true, status: 503, message: "lore integration is not available"},
				{name: "missing repository", repo: missing, status: 404, message: "repository not found"},
				{name: "anonymous private repository before query", repo: private, invalidQuery: true, status: 404, message: "repository not found"},
				{name: "signed-in outsider cannot read private repository", repo: private, user: seed.OutsiderID, status: 404, message: "repository not found"},
				{name: "invalid workspace before query", repo: badStorage, user: seed.OwnerID, invalidQuery: true, status: 500, message: "invalid repository storage path"},
				{name: "visible repository checks query", repo: public, invalidQuery: true, status: 422, message: route.invalidMessage},
				{name: "public repository allows anonymous reads", repo: public, status: 200},
				{name: "private repository allows owner reads", repo: private, user: seed.OwnerID, status: 200},
			} {
				t.Run(c.name, func(t *testing.T) {
					mux := ready
					if c.unavailable {
						mux = unavailable
					}
					query := route.query
					if c.invalidQuery {
						query = route.badQuery
					}
					res := request(t, mux, http.MethodGet, "/api/v1/repos/"+c.repo+"/"+route.name+query, c.user, nil)
					if res.Code != c.status {
						t.Fatalf("response = %d (%s); want %d", res.Code, res.Body, c.status)
					}
					if got := res.Header().Get("Cache-Control"); got != route.cacheControl {
						t.Fatalf("Cache-Control = %q; want %q", got, route.cacheControl)
					}
					if c.message != "" {
						err := decode[map[string]string](t, res)
						if got := err["error"]; got != c.message {
							t.Fatalf("error = %q; want %q", got, c.message)
						}
					}
				})
			}
		})
	}
}
