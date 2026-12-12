package repoapi

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-VCS/VersionLab/internal/lore"
	"github.com/Open-VCS/VersionLab/internal/previewplugins"
	"github.com/Open-VCS/VersionLab/internal/store"
	"github.com/Open-VCS/VersionLab/internal/workqueue"
	"github.com/google/uuid"
)

func TestOfficialUnrealPreviewOwnExactRevision(t *testing.T) {
	fixtures := os.Getenv("VERSIONLAB_TEST_UNREAL_FIXTURES")
	if fixtures == "" {
		t.Skip("download Unreal fixtures with scripts/fetch-unreal-metadata-fixtures.sh")
	}
	read := func(name string) []byte {
		t.Helper()
		bytes, err := os.ReadFile(filepath.Join(fixtures, name))
		if err != nil {
			t.Fatal(err)
		}
		return bytes
	}
	before, after, level := read("BP_BrushBaker_Before.uasset"), read("BP_BrushBaker.uasset"), read("NewWorld.umap")
	widget := read("TackPlayer_HUD.uasset")
	blueprint56 := read("BlueprintFireball_UE56.uasset")
	texture56, texture57, texture58 := read("TextureFlame_UE56.uasset"), read("TextureBrush_UE57.uasset"), read("TextureBrush_UE58.uasset")
	f := newNativeMergeTrial(t)
	db, err := store.Open(t.Context(), "sqlite:"+filepath.Join(t.TempDir(), "unreal.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := store.Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	cli, err := lore.Open(f.bin)
	if err != nil {
		t.Fatal(err)
	}
	seed := seedBase(t, db)
	id, storage := uuid.NewString(), uuid.NewString()
	work := filepath.Join(f.root, storage)
	if err := os.Mkdir(work, 0o700); err != nil {
		t.Fatal(err)
	}
	f.run(work, "repository", "create", f.remoteURL)
	identity, err := os.ReadFile(filepath.Join(work, ".lore", "id"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO repositories (id,project_id,storage_id,owner_id,slug,visibility,lore_repository_id,lore_remote_name,provisioning_state,created_at)
		VALUES (?,?,?,?,'native-merge','private',?,'owner/native-merge','active',?)`,
		id, seed.ProjectID, storage, seed.OwnerID, hex.EncodeToString(identity), nowTimestamp()); err != nil {
		t.Fatal(err)
	}
	f.commit(work, "asset.uasset", string(before))
	f.commit(work, "texture.uasset", string(texture57))
	old := f.get(work, "main", false)
	for name, data := range map[string][]byte{"asset.uasset": after, "world.umap": level, "widget.uasset": widget, "texture.uasset": texture58, "texture56.uasset": texture56, "fireball.uasset": blueprint56, "wrong.uasset": []byte("inert file, not an Unreal package")} {
		if err := os.WriteFile(filepath.Join(work, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	large := filepath.Join(work, "large.umap")
	if err := os.WriteFile(large, level, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(large, maxUnrealMetadataBytes+1); err != nil {
		t.Fatal(err)
	}
	f.run(work, "stage", "asset.uasset", "world.umap", "widget.uasset", "texture.uasset", "texture56.uasset", "fireball.uasset", "wrong.uasset", "large.umap")
	f.run(work, "commit", "pinned Unreal fixture revisions")
	f.run(work, "push")
	head, err := (&Server{lore: cli}).actualMergeBranch(t.Context(), work, "", old.ID)
	if err != nil || head == old.Latest {
		t.Fatalf("did not advance fixture branch: %v", err)
	}

	t.Setenv("HOME", f.home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(f.home, ".config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(f.home, ".local", "share"))
	manager := testPreviewManager(t, previewplugins.Unreal)
	mux := http.NewServeMux()
	RegisterWithOptions(mux, db, testUserID, cli, Options{Configuration: manager, Root: f.root, RemoteBaseURL: strings.TrimSuffix(f.remoteURL, "/owner/native-merge")})
	endpoint := func(route, name, revision string) string {
		return "/api/v1/repos/" + id + "/" + route + "?" + url.Values{"path": {name}, "revision": {revision}}.Encode()
	}
	for _, item := range []struct {
		actor, name, pin string
		want             []byte
		status           int
	}{
		{seed.OwnerID, "asset.uasset", old.Latest, before, 200},
		{seed.OwnerID, "asset.uasset", head, after, 200},
		{seed.OwnerID, "world.umap", head, level, 200},
		{seed.OwnerID, "widget.uasset", head, widget, 200},
		{seed.OwnerID, "texture56.uasset", head, texture56, 200},
		{seed.OwnerID, "fireball.uasset", head, blueprint56, 200},
		{seed.OutsiderID, "fireball.uasset", head, nil, 404},
		{seed.OwnerID, "texture.uasset", old.Latest, texture57, 200},
		{seed.OwnerID, "texture.uasset", head, texture58, 200},
		{seed.OutsiderID, "texture.uasset", head, nil, 404},
		{seed.OutsiderID, "widget.uasset", head, nil, 404},
		{seed.OutsiderID, "world.umap", head, nil, 404},
		{seed.OwnerID, "world.umap", "main", nil, 422},
		{seed.OwnerID, "large.umap", head, nil, 413},
		{seed.OwnerID, "wrong.uasset", head, nil, 415},
	} {
		got := request(t, mux, http.MethodGet, endpoint("unreal-metadata-preview", item.name, item.pin), item.actor, nil)
		if got.Code != item.status ||
			(item.want != nil && (!bytes.Equal(item.want, got.Body.Bytes()) || got.Header().Get("Cache-Control") != "private, no-store" ||
				got.Header().Get("Content-Type") != "application/octet-stream" || got.Header().Get("X-Content-Type-Options") != "nosniff")) {
			t.Fatalf("%s preview: %d, want %d (headers %v)", item.name, got.Code, item.status, got.Header())
		}
	}
	extra := os.Getenv("VERSIONLAB_TEST_PULL_UNREAL_BROWSER")
	script := os.Getenv("VERSIONLAB_TEST_UNREAL_BROWSER")
	if script != "" || extra != "" {
		pullID := uuid.NewString()
		if extra != "" {
			workqueue.RegisterManaged(mux, db, testUserID, true)
			if _, err := db.Exec(`INSERT INTO pull_requests
        (id,repository_id,author_id,title,description,state,source_branch,target_branch,created_at,updated_at,base_revision,head_revision)
        VALUES (?,?,?,'Compare pinned editor packages','','open','feature','main',?,?,?,?)`,
				pullID, id, seed.OwnerID, nowTimestamp(), nowTimestamp(), old.Latest, head); err != nil {
				t.Fatal(err)
			}
		}
		root := os.Getenv("VERSIONLAB_TEST_UNREAL_WEB_ROOT")
		mux.HandleFunc("GET /api/v1/auth/me", func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(w, http.StatusOK, map[string]any{"user": map[string]string{"id": seed.OwnerID, "username": "owner", "email": "owner@example.com"}})
		})
		mux.HandleFunc("GET /api/v1/instance", func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(w, http.StatusOK, map[string]any{"name": "VersionLab", "default_repository_visibility": "private"})
		})
		mux.HandleFunc("POST /fixture/unreal", func(w http.ResponseWriter, r *http.Request) {
			enabled := r.URL.Query().Get("enabled")
			if enabled != "true" && enabled != "false" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if _, err := manager.Update(manager.Snapshot().Revision, map[string]json.RawMessage{
				"preview_plugins.unreal": json.RawMessage(enabled),
			}); err != nil {
				http.Error(w, "unable to change fixture Unreal plugin", http.StatusInternalServerError)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		})
		mux.Handle("GET /_app/", http.FileServer(http.Dir(root)))
		mux.Handle("GET /unreal-metadata.wasm", http.FileServer(http.Dir(root)))
		mux.Handle("GET /unreal-metadata-worker.js", http.FileServer(http.Dir(root)))
		mux.HandleFunc("GET /owner/native-merge", func(w http.ResponseWriter, r *http.Request) {
			http.ServeFile(w, r, filepath.Join(root, "index.html"))
		})
		mux.HandleFunc("GET /dashboard/pulls/"+pullID, func(w http.ResponseWriter, r *http.Request) {
			http.ServeFile(w, r, filepath.Join(root, "index.html"))
		})
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			r.Header.Set("X-Test-User", seed.OwnerID)
			mux.ServeHTTP(w, r)
		}))
		defer server.Close()
		run := func(browserScript string, args ...string) {
			t.Helper()
			if browserScript == "" {
				return
			}
			cmd := exec.CommandContext(t.Context(), "node", append([]string{browserScript, server.URL, head, old.Latest}, args...)...)
			cmd.Stderr, cmd.Stdout = os.Stderr, os.Stdout
			if err := cmd.Run(); err != nil {
				t.Fatal(err)
			}
		}
		run(script)
		run(extra, pullID)
	}
	setTestPlugin(t, manager, previewplugins.Unreal, false)
	if got := request(t, mux, http.MethodGet, endpoint("unreal-metadata-preview", "world.umap", head), seed.OwnerID, nil); got.Code != 404 {
		t.Fatalf("disabled preview endpoint: %d", got.Code)
	}
	if got := request(t, mux, http.MethodGet, endpoint("raw", "world.umap", head)+"&download=1", seed.OwnerID, nil); got.Code != 200 || !bytes.Equal(got.Body.Bytes(), level) {
		t.Fatal("disabled viewer altered the original download")
	}
}
