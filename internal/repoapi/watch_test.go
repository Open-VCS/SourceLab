package repoapi

import (
	"net/http"
	"testing"

	"github.com/Open-VCS/VersionLab/internal/workfeed"
)

func TestRepositoryWatchAuthenticatesAndMaintainsAggregate(t *testing.T) {
	db := newTestDB(t)
	seed := seedBase(t, db)
	id, _ := insertRepositoryWithSlug(t, db, seed, "watch-fixture", "public")
	mux := http.NewServeMux()
	RegisterWithOptions(mux, db, testUserID, nil, Options{Root: t.TempDir()})
	path := "/api/v1/repos/" + id + "/watch"
	on := func(method, user string, code int, expected workfeed.WatchStatus) {
		t.Helper()
		rec := request(t, mux, method, path, user, nil)
		if rec.Code != code || rec.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatalf("%s as %q: %d, header %s, body %s", method, user, rec.Code, rec.Header(), rec.Body)
		}
		if code == http.StatusOK && decode[workfeed.WatchStatus](t, rec) != expected {
			t.Fatalf("%s as %q: got %s, want %+v", method, user, rec.Body, expected)
		}
	}
	on(http.MethodPut, "", http.StatusUnauthorized, workfeed.WatchStatus{})
	on(http.MethodDelete, "", http.StatusUnauthorized, workfeed.WatchStatus{})
	on(http.MethodGet, "", http.StatusOK, workfeed.WatchStatus{})
	on(http.MethodPut, seed.OwnerID, http.StatusOK, workfeed.WatchStatus{Watching: true, Count: 1})
	on(http.MethodPut, seed.OwnerID, http.StatusOK, workfeed.WatchStatus{Watching: true, Count: 1})
	on(http.MethodPut, seed.OutsiderID, http.StatusOK, workfeed.WatchStatus{Watching: true, Count: 2})
	on(http.MethodGet, "", http.StatusOK, workfeed.WatchStatus{Count: 2})
	if _, err := db.Exec("UPDATE repositories SET visibility = 'private' WHERE id = ?", id); err != nil {
		t.Fatal(err)
	}
	on(http.MethodGet, seed.OutsiderID, http.StatusNotFound, workfeed.WatchStatus{})
	on(http.MethodPut, seed.OutsiderID, http.StatusNotFound, workfeed.WatchStatus{})
	on(http.MethodGet, seed.OwnerID, http.StatusOK, workfeed.WatchStatus{Watching: true, Count: 1})
	on(http.MethodDelete, seed.OwnerID, http.StatusOK, workfeed.WatchStatus{})
	on(http.MethodDelete, seed.OwnerID, http.StatusOK, workfeed.WatchStatus{})
}
