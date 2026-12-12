package repoapi

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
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

func texturePNG(t *testing.T, width, height int, shade uint8) []byte {
	t.Helper()
	pixels := image.NewNRGBA(image.Rect(0, 0, width, height))
	pixels.Set(0, 0, color.NRGBA{R: shade, B: 230, A: 255})
	var out bytes.Buffer
	if err := png.Encode(&out, pixels); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func TestBoundedRasterPreviewDecodesOnlyMatchingPNGOrJPEG(t *testing.T) {
	for _, c := range []struct {
		name string
		data []byte
		size int64
		want int
	}{
		{"texture.png", texturePNG(t, 37, 11, 200), 10000, 200},
		{"texture.png", texturePNG(t, maxRasterPreviewAxis+1, 3, 200), 100000, 413},
		{"texture.svg", []byte("<svg/>"), 6, 415},
		{"texture.png", []byte("<svg/>"), 6, 415},
		{"texture.jpg", texturePNG(t, 37, 11, 200), 10000, 415},
		{"texture.png", nil, maxRasterPreviewBytes + 1, 413},
	} {
		if got := rasterPreviewStatus(bytes.NewReader(c.data), comparisonRasterMIME(c.name), c.size); got != c.want {
			t.Fatalf("%s returned %d, want %d", c.name, got, c.want)
		}
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, image.NewRGBA(image.Rect(0, 0, 3, 2)), nil); err != nil {
		t.Fatal(err)
	}
	if got := rasterPreviewStatus(&out, comparisonRasterMIME("texture.JPEG"), int64(out.Len())); got != 200 {
		t.Fatalf("JPEG status %d", got)
	}
}

func TestOfficialRemotePinnedRasterComparison(t *testing.T) {
	f := newNativeMergeTrial(t)
	db, err := store.Open(t.Context(), "sqlite:"+filepath.Join(t.TempDir(), "image-compare.db"))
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
	oldImage := texturePNG(t, 3, 2, 24)
	newImage := texturePNG(t, 4, 3, 200)
	f.commit(workspace, "texture.PNG", string(oldImage))
	base := f.get(workspace, "main", false)
	contributor := f.clone("raster-contributor", base.ID)
	f.commit(contributor, "texture.PNG", string(newImage))
	head := f.get(contributor, "main", false)
	prefix := "/api/v1/repos/" + repoID
	rasterURL := func(path, rev string) string {
		return prefix + "/raw?" + (url.Values{"path": {path}, "revision": {rev}, "preview": {"raster"}}).Encode()
	}
	for _, c := range []struct {
		rev      string
		expected []byte
	}{{base.Latest, oldImage}, {head.Latest, newImage}} {
		view := request(t, mux, http.MethodGet, rasterURL("texture.PNG", c.rev), seed.OwnerID, nil)
		if view.Code != 200 || view.Header().Get("Content-Type") != "image/png" ||
			view.Header().Get("Cache-Control") != "private, no-store" || !bytes.Equal(view.Body.Bytes(), c.expected) {
			t.Fatalf("incorrect preview for %s: %d %s", c.rev, view.Code, view.Header())
		}
	}
	fileView := strings.Replace(rasterURL("texture.PNG", head.Latest), "preview=raster", "preview=image", 1)
	if got := request(t, mux, http.MethodGet, fileView, seed.OwnerID, nil); got.Code != 200 || !bytes.Equal(got.Body.Bytes(), newImage) {
		t.Fatalf("file viewer raster could not read the pinned image: %d", got.Code)
	}
	setTestPlugin(t, manager, previewplugins.Raster, false)
	for _, endpoint := range []string{fileView, rasterURL("texture.PNG", head.Latest)} {
		if got := request(t, mux, http.MethodGet, endpoint, seed.OwnerID, nil); got.Code != 404 {
			t.Fatalf("disabled raster endpoint: %d", got.Code)
		}
	}
	original := strings.Replace(fileView, "preview=image", "download=1", 1)
	if got := request(t, mux, http.MethodGet, original, seed.OwnerID, nil); got.Code != 200 ||
		!bytes.Equal(got.Body.Bytes(), newImage) || !strings.HasPrefix(got.Header().Get("Content-Disposition"), "attachment") {
		t.Fatalf("disabled plugin changed the original download: %d %v", got.Code, got.Header())
	}
	setTestPlugin(t, manager, previewplugins.Raster, true)
	diffURL := prefix + "/compare?base=" + base.Latest + "&head=" + head.Latest
	res := request(t, mux, http.MethodGet, diffURL, seed.OwnerID, nil)
	if res.Code != 200 {
		t.Fatalf("native image diff %d: %s", res.Code, res.Body)
	}
	comparison := decode[compareResponse](t, res)
	if comparison.RepositoryID != repoID || comparison.Base != base.Latest || comparison.Head != head.Latest ||
		len(comparison.Files) != 1 || comparison.Files[0].Path != "texture.PNG" || !comparison.Files[0].Binary {
		t.Fatalf("native image diff missing exact pins or binary metadata: %+v", comparison)
	}
	if script := os.Getenv("VERSIONLAB_TEST_RASTER_BROWSER"); script != "" {
		root := os.Getenv("VERSIONLAB_TEST_RASTER_WEB_ROOT")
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
		mux.HandleFunc("POST /fixture/raster", func(w http.ResponseWriter, r *http.Request) {
			on := r.URL.Query().Get("enabled")
			if on != "true" && on != "false" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if _, err := manager.Update(manager.Snapshot().Revision, map[string]json.RawMessage{
				"preview_plugins.raster": json.RawMessage(on),
			}); err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		})
		mux.HandleFunc("GET /_app/", http.FileServer(http.Dir(root)).ServeHTTP)
		mux.HandleFunc("GET /owner/native-merge", func(w http.ResponseWriter, r *http.Request) {
			http.ServeFile(w, r, filepath.Join(root, "index.html"))
		})
		mux.HandleFunc("GET /owner/native-merge/compare", func(w http.ResponseWriter, r *http.Request) {
			http.ServeFile(w, r, filepath.Join(root, "index.html"))
		})
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			r.Header.Set("X-Test-User", seed.OwnerID)
			mux.ServeHTTP(w, r)
		}))
		defer server.Close()
		cmd := exec.CommandContext(t.Context(), "node", script, server.URL, base.Latest, head.Latest)
		cmd.Stderr, cmd.Stdout = os.Stderr, os.Stdout
		if err := cmd.Run(); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		path, rev, actor string
		want             int
	}{
		{"texture.PNG", base.Latest, seed.OutsiderID, 404},
		{"texture.PNG", base.Latest[:12], seed.OwnerID, 422},
		{"texture.svg", base.Latest, seed.OwnerID, 415},
	} {
		got := request(t, mux, http.MethodGet, rasterURL(c.path, c.rev), c.actor, nil)
		if got.Code != c.want {
			t.Fatalf("preview guard %s: %d %s", c.path, got.Code, got.Body)
		}
	}

	if err := os.Rename(filepath.Join(contributor, "texture.PNG"), filepath.Join(contributor, "renamed.png")); err != nil {
		t.Fatal(err)
	}
	f.run(contributor, "stage", "move", "texture.PNG", "renamed.png")
	f.run(contributor, "commit", "rename texture")
	f.run(contributor, "push")
	moved := f.get(contributor, "main", false)
	res = request(t, mux, http.MethodGet, prefix+"/compare?base="+head.Latest+"&head="+moved.Latest, seed.OwnerID, nil)
	if res.Code != 200 {
		t.Fatalf("moved image comparison: %d %s", res.Code, res.Body)
	}
	comparison = decode[compareResponse](t, res)
	if len(comparison.Files) != 1 || comparison.Files[0].PreviousPath != "texture.PNG" ||
		comparison.Files[0].Path != "renamed.png" || comparison.Files[0].Action != "move" {
		t.Fatalf("stock Lore rename metadata: %+v", comparison.Files)
	}
	got := request(t, mux, http.MethodGet, rasterURL("renamed.png", moved.Latest), seed.OwnerID, nil)
	if got.Code != 200 || !bytes.Equal(got.Body.Bytes(), newImage) {
		t.Fatalf("renamed texture preview: %d %s", got.Code, got.Header())
	}

	linked := t.TempDir()
	linkedURL := strings.TrimSuffix(f.remoteURL, "native-merge") + "linked-raster"
	f.run(linked, "repository", "create", linkedURL)
	f.commit(linked, "texture.PNG", string(oldImage))
	f.run(contributor, "link", "add", "mount", linkedURL, "/")
	if err := os.MkdirAll(filepath.Join(contributor, "nested", "textures"), 0700); err != nil {
		t.Fatal(err)
	}
	f.commit(contributor, "nested/textures/texture.PNG", string(newImage))
	linkedPin, err := (&Server{lore: cli}).actualMergeBranch(t.Context(), workspace, "", base.ID)
	if err != nil || linkedPin == moved.Latest {
		t.Fatalf("native fixture did not advance: %s %v", linkedPin, err)
	}
	got = request(t, mux, http.MethodGet, rasterURL("nested/textures/texture.PNG", linkedPin), seed.OwnerID, nil)
	if got.Code != 200 || !bytes.Equal(got.Body.Bytes(), newImage) {
		t.Fatalf("ordinary nested texture: %d %s", got.Code, got.Header())
	}
	got = request(t, mux, http.MethodGet, rasterURL("mount/texture.PNG", linkedPin), seed.OwnerID, nil)
	if got.Code != 404 {
		t.Fatalf("linked texture preview was not refused: %d", got.Code)
	}
	linkedFile := prefix + "/file?" + url.Values{"path": {"mount/texture.PNG"}, "revision": {linkedPin}}.Encode()
	legacy := request(t, mux, http.MethodGet, linkedFile, seed.OwnerID, nil)
	opted := request(t, mux, http.MethodGet, linkedFile+"&view=asset-metadata", seed.OwnerID, nil)
	if opted.Code != legacy.Code || bytes.Contains(opted.Body.Bytes(), []byte(`"view":"asset-metadata"`)) ||
		(legacy.Code == http.StatusOK && !bytes.Equal(legacy.Body.Bytes(), opted.Body.Bytes())) {
		t.Fatalf("metadata widened linked access or changed legacy file fallback: legacy=%d opted=%d %s", legacy.Code, opted.Code, opted.Body)
	}
}

func TestOversizedRasterIsNotHydrated(t *testing.T) {
	db := newTestDB(t)
	seed := seedBase(t, db)
	repoID, storageID := insertRepositoryWithSlug(t, db, seed, "asset-preview", "private")
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, storageID), 0700); err != nil {
		t.Fatal(err)
	}
	nativeID, revision := strings.Repeat("1", 32), strings.Repeat("a", 64)
	if _, err := db.Exec(`UPDATE repositories SET lore_repository_id = ? WHERE id = ?`, nativeID, repoID); err != nil {
		t.Fatal(err)
	}
	cli := &fakeCLI{run: func(_ context.Context, _ string, _ bool, args []string) (string, error) {
		if !strings.Contains(strings.Join(args, " "), "repository dump --revision ") {
			t.Fatalf("oversized preview continued to a native read: %v", args)
		}
		return `{"tagName":"repositoryDumpBegin","data":{"repository":"` + nativeID + `","revision":"` + revision + `"}}
{"tagName":"repositoryStateDumpNode","data":{"name":"huge.png","typeData":"addr exact","flags":1,"size":8388609}}
{"tagName":"repositoryDumpEnd","data":{}}
{"tagName":"complete","data":{"status":0}}`, nil
	}}
	mux := http.NewServeMux()
	RegisterWithOptions(mux, db, testUserID, cli, Options{Root: root, Configuration: testPreviewManager(t, previewplugins.Raster)})
	path := "/api/v1/repos/" + repoID + "/raw?preview=raster&path=huge.png&revision=" + revision
	r := request(t, mux, http.MethodGet, path, seed.OwnerID, nil)
	if r.Code != 413 {
		t.Fatalf("oversized image status %d: %s", r.Code, r.Body)
	}
}
