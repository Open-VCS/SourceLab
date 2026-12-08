package repoapi

import (
	"bytes"
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/mirrorjob"
	"github.com/Open-VCS/SourceLab/internal/store"
)

func TestManagedMirrorPeerWithoutManifest(t *testing.T) {
	ctx := t.Context()
	db, err := store.Open(ctx, "sqlite::memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := store.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	seed := seedBase(t, db)
	repoID, _ := insertActiveRepository(t, db, seed, "private")
	other, _ := insertActiveRepository(t, db, seed, "private")
	path := "/api/v1/repos/" + repoID + "/mirrors"
	otherPath := "/api/v1/repos/" + other + "/mirrors"
	var worker mirrorjob.Runner
	mux := http.NewServeMux()
	opts := Options{MirrorWorkspace: t.TempDir(), MirrorSecretKey: []byte("fixture key"),
		SetMirrorRunner: func(r mirrorjob.Runner) { worker = r },
	}
	RegisterWithOptions(mux, db, testUserID, nil, opts)
	if worker.DB == nil {
		t.Fatal("managed worker requires a manifest")
	}
	input := map[string]any{"kind": "git", "label": "Approved Git", "url": "https://git.example.test/test/project.git",
		"branch": "main", "username": "mirror", "secret": "only-in-ciphertext",
	}
	if res := request(t, mux, http.MethodPost, path+"/peers", seed.OwnerID, input); res.Code != http.StatusForbidden {
		t.Fatal(res.Code, res.Body)
	}
	if _, err := db.Exec("UPDATE users SET is_admin=TRUE WHERE id=?", seed.OwnerID); err != nil {
		t.Fatal(err)
	}
	if res := request(t, mux, http.MethodGet, path, seed.OwnerID, nil); res.Code != http.StatusOK ||
		!strings.Contains(res.Body.String(), `"can_manage_peers":true`) || !strings.Contains(res.Body.String(), `"available":true`) {
		t.Fatal(res.Code, res.Body)
	}
	for _, bad := range []string{"https://127.0.0.1/a", "https://169.254.169.254/a", "https://[::1]/a", "https://operator:pw@git.example.test/a", "file:///tmp/a"} {
		clean := input["url"]
		input["url"] = bad
		if res := request(t, mux, http.MethodPost, path+"/peers", seed.OwnerID, input); res.Code != http.StatusUnprocessableEntity {
			t.Fatal(bad, res.Code, res.Body)
		}
		input["url"] = clean
	}
	res := request(t, mux, http.MethodPost, path+"/peers", seed.OwnerID, input)
	if res.Code != http.StatusCreated || strings.Contains(res.Body.String(), "only-in-ciphertext") {
		t.Fatal(res.Code, res.Body)
	}
	view := decode[mirrorPeerView](t, res)
	if !view.Managed || view.ID == "" || view.Label != "Approved Git" {
		t.Fatal(view)
	}
	var encrypted []byte
	if err := db.QueryRow("SELECT ciphertext FROM managed_mirror_peers WHERE id=?", view.ID).Scan(&encrypted); err != nil ||
		len(encrypted) == 0 || bytes.Contains(encrypted, []byte("only-in-ciphertext")) {
		t.Fatal("credential not encrypted", err)
	}
	reopened := http.NewServeMux()
	RegisterWithOptions(reopened, db, testUserID, nil, opts)
	if res := request(t, reopened, http.MethodGet, path, seed.OwnerID, nil); res.Code != http.StatusOK ||
		!strings.Contains(res.Body.String(), view.ID) || strings.Contains(res.Body.String(), "only-in-ciphertext") {
		t.Fatal(res.Code, res.Body)
	}
	if res := request(t, reopened, http.MethodGet, otherPath, seed.OwnerID, nil); strings.Contains(res.Body.String(), view.ID) {
		t.Fatal("cross-repository peer exposure")
	}
	s := &Server{orm: worker.DB, mirrorKey: deriveMirrorKey(opts.MirrorSecretKey), mirrorWorkspace: opts.MirrorWorkspace}
	if got, err := s.managedMirrorSecret(context.Background(), repoID, view.ID); err != nil || got != "only-in-ciphertext" {
		t.Fatal("failed to read encrypted credential", err)
	}
	if res := request(t, mux, http.MethodDelete, otherPath+"/peers/"+view.ID, seed.OwnerID, nil); res.Code != http.StatusNotFound {
		t.Fatal(res.Code)
	}
	if res := request(t, mux, http.MethodDelete, path+"/peers/"+view.ID, seed.OwnerID, nil); res.Code != http.StatusNoContent {
		t.Fatal(res.Code)
	}
}
