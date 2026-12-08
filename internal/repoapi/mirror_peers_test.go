package repoapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/mirrorconfig"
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
	if res := request(t, mux, http.MethodPost, path+"/peers", seed.OutsiderID, input); res.Code != http.StatusForbidden {
		t.Fatal(res.Code, res.Body)
	}
	if res := request(t, mux, http.MethodGet, path, seed.OwnerID, nil); res.Code != http.StatusOK ||
		!strings.Contains(res.Body.String(), `"can_manage_peers":true`) || !strings.Contains(res.Body.String(), `"available":true`) {
		t.Fatal(res.Code, res.Body)
	}
	for _, bad := range []string{"https://127.0.0.1/a", "https://169.254.169.254/a", "https://192.168.1.2/a", "https://[::1]/a", "https://operator:pw@git.example.test/a", "file:///tmp/a"} {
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
	var restricted bool
	if err := db.QueryRow("SELECT ciphertext, restricted FROM managed_mirror_peers WHERE id=?", view.ID).Scan(&encrypted, &restricted); err != nil ||
		!restricted || len(encrypted) == 0 || bytes.Contains(encrypted, []byte("only-in-ciphertext")) {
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

func TestRepositoryMirrorTrustIsInstanceWideAndLive(t *testing.T) {
	ctx := t.Context()
	db, err := store.Open(ctx, "sqlite::memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := store.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	seed := seedBase(t, db)
	repoID, _ := insertActiveRepository(t, db, seed, "private")
	path := "/api/v1/repos/" + repoID + "/mirrors"
	config, err := instanceconfig.Open(filepath.Join(t.TempDir(), "sourcelab.toml"), instanceconfig.Options{})
	if err != nil {
		t.Fatal(err)
	}
	var worker mirrorjob.Runner
	mux := http.NewServeMux()
	RegisterWithOptions(mux, db, testUserID, nil, Options{
		MirrorWorkspace: t.TempDir(), MirrorSecretKey: []byte("fixture key"), Configuration: config,
		SetMirrorRunner: func(r mirrorjob.Runner) { worker = r },
	})
	saveTrust := func(key, raw string) {
		t.Helper()
		_, err := config.Update(config.Snapshot().Revision, map[string]json.RawMessage{key: json.RawMessage(raw)})
		if err != nil {
			t.Fatal(err)
		}
	}
	privateGit := map[string]any{"kind": "git", "label": "LAN Git", "url": "https://192.168.2.3:8443/project.git",
		"branch": "main", "lfs_allowed_origins": []string{"https://192.168.2.4:8443"},
	}
	saveTrust(mirrorconfig.TrustedGitOriginsKey, `["https://192.168.2.3:8443"]`)
	if res := request(t, mux, http.MethodPost, path+"/peers", seed.OwnerID, privateGit); res.Code != http.StatusUnprocessableEntity {
		t.Fatal("allowed private Git trust to grant unrelated LFS access", res.Code, res.Body)
	}
	saveTrust(mirrorconfig.TrustedGitOriginsKey, `["https://192.168.2.3:8443", "https://192.168.2.4:8443"]`)
	privateCreated := request(t, mux, http.MethodPost, path+"/peers", seed.OwnerID, privateGit)
	if privateCreated.Code != http.StatusCreated {
		t.Fatal("trusted LAN destinations should not require an instance admin caller", privateCreated.Code, privateCreated.Body)
	}
	privateID := decode[mirrorPeerView](t, privateCreated).ID
	saveTrust(mirrorconfig.TrustedGitOriginsKey, `[]`)
	listing := request(t, mux, http.MethodGet, path, seed.OwnerID, nil)
	var unavailable bool
	for _, p := range decode[struct{ Peers []mirrorPeerView }](t, listing).Peers {
		if p.ID == privateID {
			unavailable = p.Unavailable
			break
		}
	}
	if !unavailable {
		t.Fatal("private literal did not show as unavailable after trust withdrawal")
	}
	if res := request(t, mux, http.MethodPost, path+"/peers", seed.OwnerID, privateGit); res.Code != http.StatusUnprocessableEntity {
		t.Fatal("private destination trust was not withdrawn", res.Code, res.Body)
	}

	in := map[string]any{"kind": "lore", "label": "Trusted Native", "url": "lores://forge.example.test:443",
		"branch": strings.Repeat("b", 32), "native_id": strings.Repeat("a", 32), "secret": "test-lore-token",
	}
	saveTrust(mirrorconfig.TrustedLoreOriginsKey, `["lores://forge.example.test:444"]`)
	if res := request(t, mux, http.MethodPost, path+"/peers", seed.OwnerID, in); res.Code != http.StatusUnprocessableEntity {
		t.Fatal(res.Code, res.Body)
	}
	saveTrust(mirrorconfig.TrustedLoreOriginsKey, `["lores://forge.example.test:443"]`)
	res := request(t, mux, http.MethodPost, path+"/peers", seed.OwnerID, in)
	if res.Code != http.StatusCreated {
		t.Fatal(res.Code, res.Body)
	}
	id := decode[mirrorPeerView](t, res).ID
	// Previously stored destinations were configured by a trusted instance
	// administrator and are grandfathered even when no origins are listed.
	var legacy mirrorconfig.ManagedPeer
	if err := worker.DB.Where("id=?", id).Take(&legacy).Error; err != nil {
		t.Fatal(err)
	}
	legacy.ID = "web-00000000-0000-4000-8000-000000000091"
	legacy.Restricted = false
	if err := worker.DB.Create(&legacy).Error; err != nil {
		t.Fatal(err)
	}
	s := &Server{orm: worker.DB, mirrorWorkspace: t.TempDir(), configuration: config}
	saveTrust(mirrorconfig.TrustedLoreOriginsKey, `[]`)
	if _, ok := s.mirrorPeer(ctx, repoID, id); ok {
		t.Fatal("removed Lore trust did not revoke the destination")
	}
	if _, ok := s.mirrorPeer(ctx, repoID, legacy.ID); !ok {
		t.Fatal("legacy admin destination removed unexpectedly")
	}
	if res := request(t, mux, http.MethodGet, path, seed.OwnerID, nil); res.Code != http.StatusOK ||
		!strings.Contains(res.Body.String(), `"unavailable":true`) {
		t.Fatal(res.Code, res.Body)
	}
}
