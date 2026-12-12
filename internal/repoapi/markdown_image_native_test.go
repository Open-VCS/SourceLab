package repoapi

import (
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
	"github.com/google/uuid"
)

func TestOfficialPinnedMarkdownImages(t *testing.T) {
	f := newNativeMergeTrial(t)
	db, err := store.Open(t.Context(), "sqlite:"+filepath.Join(t.TempDir(), "markdown-preview.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := store.Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	cli, err := lore.Open(f.bin)
	if err != nil {
		t.Fatal(err)
	}
	seed := seedBase(t, db)
	mux := http.NewServeMux()
	manager := testPreviewManager(t, previewplugins.Raster)
	RegisterWithOptions(mux, db, testUserID, cli, Options{
		Configuration: manager, Root: f.root, RemoteBaseURL: strings.TrimSuffix(f.remoteURL, "/owner/native-merge"),
	})
	t.Setenv("HOME", f.home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(f.home, ".config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(f.home, ".local", "share"))
	repoID, storageID := uuid.NewString(), uuid.NewString()
	workspace := filepath.Join(f.root, storageID)
	if err := os.Mkdir(workspace, 0o700); err != nil {
		t.Fatal(err)
	}
	f.run(workspace, "repository", "create", f.remoteURL)
	identity, err := os.ReadFile(filepath.Join(workspace, ".lore", "id"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO repositories (id,project_id,storage_id,owner_id,slug,visibility,lore_repository_id,
		lore_remote_name,provisioning_state,created_at) VALUES (?,?,?,?,'native-merge','private',?,'owner/native-merge','active',?)`,
		repoID, seed.ProjectID, storageID, seed.OwnerID, hex.EncodeToString(identity), nowTimestamp()); err != nil {
		t.Fatal(err)
	}
	const diagram = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 48 24"><title>Example</title><rect width="48" height="24" fill="#314760"/></svg>`
	f.commit(workspace, "diagram.svg", diagram)
	f.commit(workspace, "logo.png", string(texturePNG(t, 24, 12, 90)))
	f.commit(workspace, "README.md", "# Pinned illustrations\n\n![Architecture](./diagram.svg)\n\n![Brand](./logo.png)\n\n![External image](https://example.invalid/pixel.png)\n\n<b>Literal HTML example</b>\n")
	branch := f.get(workspace, "main", false)
	rawURL := func(name, revision, preview string) string {
		return "/api/v1/repos/" + repoID + "/raw?" + url.Values{"path": {name}, "revision": {revision}, "preview": {preview}}.Encode()
	}
	for _, test := range []struct {
		path, mime string
	}{
		{"diagram.svg", "image/svg+xml"},
		{"logo.png", "image/png"},
	} {
		path := rawURL(test.path, branch.Latest, "markdown")
		res := request(t, mux, http.MethodGet, path, seed.OwnerID, nil)
		if res.Code != 200 || res.Header().Get("Content-Type") != test.mime ||
			res.Header().Get("Content-Security-Policy") != "sandbox; default-src 'none'" ||
			res.Header().Get("X-Content-Type-Options") != "nosniff" ||
			res.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatalf("unsafe Markdown image response for %s: %d %v", test.path, res.Code, res.Header())
		}
		if test.path == "diagram.svg" && res.Body.String() != diagram {
			t.Fatal("did not serve the exact pinned diagram")
		}
		if got := request(t, mux, http.MethodGet, path, seed.OutsiderID, nil); got.Code != http.StatusNotFound {
			t.Fatalf("private Markdown image escaped repository checks: %d", got.Code)
		}
	}
	res := request(t, mux, http.MethodGet, rawURL("diagram.svg", branch.Latest, ""), seed.OwnerID, nil)
	if res.Code != 200 || strings.HasPrefix(res.Header().Get("Content-Type"), "image/svg") {
		t.Fatalf("regular raw file became an active image document: %d %v", res.Code, res.Header())
	}
	if res := request(t, mux, http.MethodGet, rawURL("diagram.svg", branch.Latest[:12], "markdown"), seed.OwnerID, nil); res.Code != 422 {
		t.Fatalf("unpinned image request: HTTP %d", res.Code)
	}

	if script := os.Getenv("VERSIONLAB_TEST_MARKDOWN_IMAGE_BROWSER"); script != "" {
		root := os.Getenv("VERSIONLAB_TEST_MARKDOWN_IMAGE_WEB_ROOT")
		mux.HandleFunc("GET /api/v1/auth/me", func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(w, http.StatusOK, map[string]any{"user": map[string]string{
				"id": seed.OwnerID, "username": "owner", "email": "owner@example.com",
			}})
		})
		mux.HandleFunc("GET /api/v1/instance", func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(w, http.StatusOK, map[string]any{
				"name": "VersionLab", "allow_public_registration": true, "default_repository_visibility": "private",
			})
		})
		mux.HandleFunc("POST /fixture/disable-raster", func(w http.ResponseWriter, _ *http.Request) {
			_, err := manager.Update(manager.Snapshot().Revision, map[string]json.RawMessage{"preview_plugins.raster": json.RawMessage("false")})
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		})
		mux.HandleFunc("GET /_app/", http.FileServer(http.Dir(root)).ServeHTTP)
		mux.HandleFunc("GET /owner/native-merge", func(w http.ResponseWriter, r *http.Request) {
			http.ServeFile(w, r, filepath.Join(root, "index.html"))
		})
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			r.Header.Set("X-Test-User", seed.OwnerID)
			mux.ServeHTTP(w, r)
		}))
		defer server.Close()
		cmd := exec.CommandContext(t.Context(), "node", script, server.URL, branch.Latest)
		cmd.Stderr, cmd.Stdout = os.Stderr, os.Stdout
		if err := cmd.Run(); err != nil {
			t.Fatal(err)
		}
	}
	setTestPlugin(t, manager, previewplugins.Raster, false)
	if res := request(t, mux, http.MethodGet, rawURL("diagram.svg", branch.Latest, "markdown"), seed.OwnerID, nil); res.Code != 404 {
		t.Fatalf("disabled plugin permitted Markdown preview: %d", res.Code)
	}
}
