package repoapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
)

func TestManualPullNumbersAreUniqueAcrossConcurrentCreatesAndExactRetries(t *testing.T) {
	db := newTestDB(t)
	seed := seedBase(t, db)
	repo, _ := insertActiveRepository(t, db, seed, "private")
	cli := &fakeCLI{run: func(context.Context, string, bool, []string) (string, error) { return pullFixtureEvents(), nil }}
	mux := newTestMux(t, db, cli, t.TempDir())
	path := "/api/v1/repos/" + repo + "/pulls"
	const requests = 8
	start := make(chan struct{})
	responses := make(chan *httptest.ResponseRecorder, requests)
	key := uuid.NewString()
	for i := range requests {
		id := uuid.NewString()
		if i < 2 {
			id = key
		}
		go func() {
			<-start
			responses <- request(t, mux, http.MethodPost, path, seed.OwnerID, map[string]string{
				"title": "Concurrent numbered pull", "source": pullFeature, "target": pullMain, "request_id": id,
			})
		}()
	}
	close(start)
	created := map[string]bool{}
	var retryID string
	for range requests {
		result := <-responses
		switch result.Code {
		case http.StatusOK:
			if retryID != "" {
				t.Fatal("multiple responses claimed to be the single exact retry")
			}
			retryID = decode[map[string]string](t, result)["id"]
		case http.StatusCreated:
			id := decode[map[string]string](t, result)["id"]
			if id == "" || created[id] {
				t.Fatalf("duplicate creation link %q", id)
			}
			created[id] = true
		default:
			t.Fatalf("create returned %d: %s", result.Code, result.Body)
		}
	}
	if len(created) != requests-1 || !created[retryID] {
		t.Fatalf("exact retry did not reuse a created UUID: %v, %q", created, retryID)
	}
	list := request(t, mux, http.MethodGet, path, seed.OwnerID, nil)
	rows := decode[struct{ Items []workbenchPull }](t, list)
	numbers := map[int64]bool{}
	var lastID string
	for _, pull := range rows.Items {
		if !created[pull.ID] || pull.Number == nil || numbers[*pull.Number] {
			t.Fatalf("invalid numbered pull in original repository list: %+v", pull)
		}
		numbers[*pull.Number] = true
		if *pull.Number == requests-1 {
			lastID = pull.ID
		}
	}
	for n := int64(1); n < requests; n++ {
		if !numbers[n] {
			t.Fatalf("gap at %d after successful or idempotent requests: %v", n, numbers)
		}
	}
	if _, err := db.Exec("DELETE FROM pull_requests WHERE id=?", lastID); err != nil {
		t.Fatal(err)
	}
	replacement := request(t, mux, http.MethodPost, path, seed.OwnerID, map[string]string{
		"title": "After highest ordinal deleted", "source": pullFeature, "target": pullMain,
	})
	var number int64
	if replacement.Code != http.StatusCreated {
		t.Fatal(replacement.Code, replacement.Body)
	}
	if err := db.QueryRow("SELECT work_number FROM pull_requests WHERE id=?", decode[map[string]string](t, replacement)["id"]).Scan(&number); err != nil || number != requests {
		t.Fatalf("pull number after hard deletion: %d, %v", number, err)
	}
}
