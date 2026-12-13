package repoapi

import (
	"context"
	"errors"
	"net/http"
	"os"
	"testing"
)

func TestRepositoryCreationCredentialFailureReleasesUnattemptedReservation(t *testing.T) {
	db := newTestDB(t)
	seed := seedBase(t, db)
	cli := &remoteCLI{}
	root := t.TempDir()
	newMux := func(tokens TokenProvider) *http.ServeMux {
		mux := http.NewServeMux()
		RegisterWithOptions(mux, db, testUserID, cli, Options{Root: root,
			RemoteBaseURL: "lore://127.0.0.1:41337", Tokens: tokens})
		return mux
	}
	unavailable := newMux(TokenProviderFunc(func(context.Context, string) (string, error) {
		return "", errors.New("credential issuer temporarily unavailable")
	}))
	endpoint := "/api/v1/projects/" + seed.ProjectID + "/repos"
	body := map[string]any{"slug": "credential-retry", "visibility": "private", "initialize_readme": true}
	if r := request(t, unavailable, http.MethodPost, endpoint, seed.OwnerID, body); r.Code != http.StatusServiceUnavailable {
		t.Fatalf("missing credential should return 503: %d %s", r.Code, r.Body)
	}
	var receipts int
	if err := db.QueryRow("SELECT COUNT(*) FROM repository_creations").Scan(&receipts); err != nil || receipts != 0 {
		t.Fatalf("request never entered native provisioning, but retained %d creation receipts: %v", receipts, err)
	}
	if paths, err := os.ReadDir(root); err != nil || len(paths) != 0 || cli.attempts != 0 {
		t.Fatalf("request without a credential touched native storage: %v, %v, %d", paths, err, cli.attempts)
	}

	// With no prior native attempt, a retry may safely change its initial files.
	delete(body, "initialize_readme")
	if r := request(t, newMux(nil), http.MethodPost, endpoint, seed.OwnerID, body); r.Code != http.StatusCreated ||
		cli.attempts != 1 {
		t.Fatalf("retry with different initial files did not create exactly once: %d %s (attempts %d)", r.Code, r.Body, cli.attempts)
	}
}

func TestRepositoryCreationCredentialFailurePreservesEarlierNativeAttempt(t *testing.T) {
	db := newTestDB(t)
	seed := seedBase(t, db)
	cli := &remoteCLI{failFirst: true}
	root := t.TempDir()
	build := func(tokens TokenProvider) *http.ServeMux {
		mux := http.NewServeMux()
		RegisterWithOptions(mux, db, testUserID, cli, Options{Root: root,
			RemoteBaseURL: "lore://127.0.0.1:41337", Tokens: tokens})
		return mux
	}
	endpoint := "/api/v1/projects/" + seed.ProjectID + "/repos"
	body := map[string]string{"slug": "interrupted-before-token-error", "visibility": "private"}
	if r := request(t, build(nil), http.MethodPost, endpoint, seed.OwnerID, body); r.Code != http.StatusInternalServerError ||
		cli.attempts != 1 {
		t.Fatalf("first request did not record an ambiguous native attempt: %d %s", r.Code, r.Body)
	}
	var repoID, loreID, storageID string
	if err := db.QueryRow("SELECT repository_id, lore_id, storage_id FROM repository_creations").Scan(&repoID, &loreID, &storageID); err != nil {
		t.Fatal(err)
	}
	failedIssuer := TokenProviderFunc(func(context.Context, string) (string, error) { return "", context.DeadlineExceeded })
	if r := request(t, build(failedIssuer), http.MethodPost, endpoint, seed.OwnerID, body); r.Code != http.StatusServiceUnavailable ||
		cli.attempts != 1 {
		t.Fatalf("retry without credentials should not start another native attempt: %d %s", r.Code, r.Body)
	}
	var same int
	if err := db.QueryRow("SELECT COUNT(*) FROM repository_creations WHERE repository_id=? AND lore_id=? AND storage_id=?", repoID, loreID, storageID).Scan(&same); err != nil || same != 1 {
		t.Fatalf("credential failure lost the prior native claim: %d %v", same, err)
	}
	if r := request(t, build(nil), http.MethodPost, endpoint, seed.OwnerID, body); r.Code != http.StatusCreated ||
		decode[repositoryResponse](t, r).ID != repoID || argumentAfter(cli.createArgs, "--id") != loreID {
		t.Fatalf("retry did not recover the original identities: %d %s", r.Code, r.Body)
	}
}
