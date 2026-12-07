package repoapi

import (
	"net/http"
	"testing"

	"github.com/google/uuid"
)

func TestRepositoryNavigationCountsRespectFeatureAndViewerAccess(t *testing.T) {
	db := newTestDB(t)
	seed := seedBase(t, db)
	pub, _ := insertActiveRepository(t, db, seed, "public")
	private, _ := insertActiveRepository(t, db, seed, "private")
	for _, id := range []string{pub, private} {
		if _, err := db.Exec(`UPDATE repositories SET issues_enabled = ?, pulls_enabled = ? WHERE id = ?`, true, true, id); err != nil {
			t.Fatal(err)
		}
		for _, state := range []string{"open", "open", "closed"} {
			if _, err := db.Exec(`INSERT INTO issues (id, repository_id, author_id, title, body, state, created_at, updated_at)
				VALUES (?, ?, ?, 'fixture', '', ?, ?, ?)`, uuid.NewString(), id, seed.OwnerID, state, nowTimestamp(), nowTimestamp()); err != nil {
				t.Fatal(err)
			}
		}
		for _, state := range []string{"open", "closed", "merged"} {
			if _, err := db.Exec(`INSERT INTO pull_requests (id, repository_id, author_id, title, description, state, source_branch, target_branch, created_at, updated_at)
				VALUES (?, ?, ?, 'fixture', '', ?, 'feature', 'main', ?, ?)`, uuid.NewString(), id, seed.OwnerID, state, nowTimestamp(), nowTimestamp()); err != nil {
				t.Fatal(err)
			}
		}
	}
	mux := newTestMux(t, db, nil, t.TempDir())
	path := func(id string) string { return "/api/v1/repos/" + id + "/open-counts" }
	for _, who := range []string{"", seed.OutsiderID} {
		response := request(t, mux, http.MethodGet, path(private), who, nil)
		if response.Code != http.StatusNotFound {
			t.Fatalf("private counts exposed: %d %s", response.Code, response.Body)
		}
	}
	guestResponse := request(t, mux, http.MethodGet, path(pub), "", nil)
	if guestResponse.Code != http.StatusOK || guestResponse.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatalf("public response: %d %s", guestResponse.Code, guestResponse.Body)
	}
	guest := decode[repositoryOpenCounts](t, guestResponse)
	if guest.Issues == nil || *guest.Issues != 2 || guest.PullRequests != nil {
		t.Fatalf("invalid guest counts: %+v", guest)
	}
	ownerResponse := request(t, mux, http.MethodGet, path(private), seed.OwnerID, nil)
	owner := decode[repositoryOpenCounts](t, ownerResponse)
	if ownerResponse.Code != http.StatusOK || owner.Issues == nil || *owner.Issues != 2 || owner.PullRequests == nil || *owner.PullRequests != 1 {
		t.Fatalf("invalid owner counts: %d %s", ownerResponse.Code, ownerResponse.Body)
	}
	if _, err := db.Exec(`UPDATE repositories SET issues_enabled = ?, pulls_enabled = ? WHERE id = ?`, false, false, pub); err != nil {
		t.Fatal(err)
	}
	disabled := decode[repositoryOpenCounts](t, request(t, mux, http.MethodGet, path(pub), seed.OwnerID, nil))
	if disabled.Issues != nil || disabled.PullRequests != nil {
		t.Fatalf("disabled features exposed counts: %+v", disabled)
	}
}
