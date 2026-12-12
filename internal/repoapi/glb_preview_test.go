package repoapi

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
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

func previewModelFixture(t *testing.T, positions []float32, uri string) []byte {
	t.Helper()
	size := len(positions) * 4
	meta := map[string]any{
		"asset": map[string]any{"version": "2.0"},
		"scene": 0, "scenes": []any{map[string]any{"nodes": []int{0}}},
		"nodes":       []any{map[string]any{"mesh": 0}},
		"meshes":      []any{map[string]any{"primitives": []any{map[string]any{"attributes": map[string]int{"POSITION": 0}}}}},
		"buffers":     []any{map[string]any{"byteLength": size}},
		"bufferViews": []any{map[string]any{"buffer": 0, "byteLength": size}},
		"accessors":   []any{map[string]any{"bufferView": 0, "count": len(positions) / 3, "componentType": 5126, "type": "VEC3"}},
	}
	if uri != "" {
		meta["buffers"].([]any)[0].(map[string]any)["uri"] = uri
	}
	metadata, err := json.Marshal(meta)
	if err != nil {
		t.Fatal(err)
	}
	for len(metadata)%4 != 0 {
		metadata = append(metadata, ' ')
	}
	out := make([]byte, 28+len(metadata)+size)
	word := func(at int, value uint32) { binary.LittleEndian.PutUint32(out[at:], value) }
	copy(out, "glTF")
	word(4, 2)
	word(8, uint32(len(out)))
	word(12, uint32(len(metadata)))
	copy(out[16:], "JSON")
	copy(out[20:], metadata)
	payload := len(metadata) + 20
	word(payload, uint32(size))
	copy(out[payload+4:], "BIN\x00")
	for i, v := range positions {
		word(payload+8+i*4, math.Float32bits(v))
	}
	return out
}

func jsonGLTFFixture(t *testing.T, glb []byte, external string) []byte {
	t.Helper()
	jsonSize := int(binary.LittleEndian.Uint32(glb[12:]))
	var model map[string]any
	if err := json.Unmarshal(glb[20:20+jsonSize], &model); err != nil {
		t.Fatal(err)
	}
	if external == "" {
		external = "data:application/octet-stream;base64," + base64.StdEncoding.EncodeToString(glb[28+jsonSize:])
	}
	model["buffers"].([]any)[0].(map[string]any)["uri"] = external
	data, err := json.Marshal(model)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestGLBEnvelopeValidation(t *testing.T) {
	asset := previewModelFixture(t, []float32{0, 0, 0, 1, 0, 0, 0, 1, 0}, "")
	if !glbEnvelope([20]byte(asset[:20]), int64(len(asset))) {
		t.Fatal("valid model envelope refused")
	}
	invalid := [20]byte(asset[:20])
	invalid[4] = 1
	if glbEnvelope(invalid, int64(len(asset))) || glbEnvelope([20]byte(asset[:20]), int64(len(asset)-1)) {
		t.Fatal("wrong version or declared size admitted")
	}
}

func TestOfficialPinnedGLBPreviews(t *testing.T) {
	f := newNativeMergeTrial(t)
	db, err := store.Open(t.Context(), "sqlite:"+filepath.Join(t.TempDir(), "glb.db"))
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
	triangle := []float32{-1, -1, 0, 1, -1, 0, 0, 1, 0}
	square := []float32{-1.5, -1, 0, 1.5, -1, 0, 1.5, 1, 0, -1.5, -1, 0, 1.5, 1, 0, -1.5, 1, 0}
	baseBytes, headBytes := previewModelFixture(t, triangle, ""), previewModelFixture(t, square, "")
	f.commit(workspace, "geometry.glb", string(baseBytes))
	base := f.get(workspace, "main", false)
	f.commit(workspace, "geometry.glb", string(headBytes))
	pair := f.get(workspace, "main", false).Latest
	if err := os.WriteFile(filepath.Join(workspace, "network.glb"), previewModelFixture(t, triangle, "/inert.txt"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workspace, "wrong.glb"), []byte("<html>"), 0o600); err != nil {
		t.Fatal(err)
	}
	inlineJSON := jsonGLTFFixture(t, headBytes, "")
	for name, data := range map[string][]byte{
		"geometry.gltf": inlineJSON, "external.gltf": jsonGLTFFixture(t, headBytes, "/inert.txt"), "wrong.gltf": []byte("<html>not a model</html>"),
	} {
		if err := os.WriteFile(filepath.Join(workspace, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	obj := []byte("# A triangulated geometry fixture\no Square\nv -1 -1 0\nv 1 -1 0\nv 1 1 0\nv -1 1 0\nf 1 2 3\nf -4 -2 -1\n")
	for name, data := range map[string][]byte{
		"geometry.obj": obj, "external.obj": append([]byte("mtllib /inert.txt\n"), obj...),
	} {
		if err := os.WriteFile(filepath.Join(workspace, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	largeOBJ, err := os.Create(filepath.Join(workspace, "oversize.obj"))
	if err != nil {
		t.Fatal(err)
	}
	if err := largeOBJ.Truncate(maxOBJPreviewBytes + 1); err != nil {
		t.Fatal(err)
	}
	if err := largeOBJ.Close(); err != nil {
		t.Fatal(err)
	}
	oversize, err := os.Create(filepath.Join(workspace, "oversize.glb"))
	if err != nil {
		t.Fatal(err)
	}
	if err := oversize.Truncate(maxGLBPreviewBytes + 1); err != nil {
		t.Fatal(err)
	}
	if err := oversize.Close(); err != nil {
		t.Fatal(err)
	}
	f.run(workspace, "stage", "network.glb", "wrong.glb", "oversize.glb", "geometry.gltf", "external.gltf", "wrong.gltf", "geometry.obj", "external.obj", "oversize.obj")
	f.run(workspace, "commit", "test pinned model variants")
	f.run(workspace, "push")
	head, err := (&Server{lore: cli}).actualMergeBranch(t.Context(), workspace, "", base.ID)
	if err != nil || head == base.Latest {
		t.Fatalf("fixture did not advance: %q %v", head, err)
	}

	mux := http.NewServeMux()
	t.Setenv("HOME", f.home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(f.home, ".config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(f.home, ".local", "share"))
	manager := testPreviewManager(t, previewplugins.GLB)
	RegisterWithOptions(mux, db, testUserID, cli, Options{
		Configuration: manager, Root: f.root, RemoteBaseURL: strings.TrimSuffix(f.remoteURL, "/owner/native-merge"),
	})
	previewURL := func(name, rev string) string {
		return "/api/v1/repos/" + repoID + "/glb-preview?" + url.Values{"path": {name}, "revision": {rev}}.Encode()
	}
	for _, c := range []struct {
		actor, pin string
		want       []byte
		status     int
	}{
		{seed.OwnerID, base.Latest, baseBytes, 200}, {seed.OwnerID, pair, headBytes, 200}, {seed.OwnerID, head, headBytes, 200},
		{seed.OutsiderID, head, nil, 404}, {seed.OwnerID, "main", nil, 422},
	} {
		result := request(t, mux, http.MethodGet, previewURL("geometry.glb", c.pin), c.actor, nil)
		if result.Code != c.status {
			t.Fatalf("preview status %d, want %d: %s", result.Code, c.status, result.Body)
		}
		if c.want != nil && (!bytes.Equal(result.Body.Bytes(), c.want) || result.Header().Get("Content-Type") != "model/gltf-binary" ||
			result.Header().Get("Cache-Control") != "private, no-store" || result.Header().Get("X-Content-Type-Options") != "nosniff") {
			t.Fatalf("did not serve expected pinned GLB: %v", result.Header())
		}
	}
	for name, want := range map[string]int{"wrong.glb": 415, "oversize.glb": 413, "wrong.gltf": 415, "geometry.ply": 415, "oversize.obj": 413} {
		got := request(t, mux, http.MethodGet, previewURL(name, head), seed.OwnerID, nil)
		if got.Code != want {
			t.Fatalf("%s: expected %d, got %d", name, want, got.Code)
		}
	}
	response := request(t, mux, http.MethodGet, previewURL("geometry.gltf", head), seed.OwnerID, nil)
	if response.Code != 200 || response.Header().Get("Content-Type") != "model/gltf+json" ||
		response.Header().Get("Content-Length") != fmt.Sprint(len(inlineJSON)) ||
		!bytes.Equal(response.Body.Bytes(), inlineJSON) {
		t.Fatalf("pinned JSON glTF preview: %d %v", response.Code, response.Header())
	}
	metadataPath := "/api/v1/repos/" + repoID + "/file?" + url.Values{
		"path": {"geometry.gltf"}, "revision": {head}, "view": {"asset-metadata"},
	}.Encode()
	meta := request(t, mux, http.MethodGet, metadataPath, seed.OwnerID, nil)
	if meta.Code != 200 || !strings.Contains(meta.Body.String(), `"preview_plugin":"glb"`) ||
		!strings.Contains(meta.Body.String(), `"view":"asset-metadata"`) || strings.Contains(meta.Body.String(), "data:application") {
		t.Fatalf("glTF metadata should not hydrate bytes: %d %s", meta.Code, meta.Body)
	}
	if got := request(t, mux, http.MethodGet, previewURL("geometry.gltf", head), seed.OutsiderID, nil); got.Code != 404 {
		t.Fatalf("unrelated actor could access GLTF: %d", got.Code)
	}
	objResponse := request(t, mux, http.MethodGet, previewURL("geometry.obj", head), seed.OwnerID, nil)
	if objResponse.Code != 200 || objResponse.Header().Get("Content-Type") != "model/obj" ||
		objResponse.Header().Get("Content-Length") != fmt.Sprint(len(obj)) || !bytes.Equal(objResponse.Body.Bytes(), obj) {
		t.Fatalf("pinned OBJ preview: %d %v", objResponse.Code, objResponse.Header())
	}
	objMeta := request(t, mux, http.MethodGet, strings.Replace(metadataPath, "geometry.gltf", "geometry.obj", 1), seed.OwnerID, nil)
	if objMeta.Code != 200 || !strings.Contains(objMeta.Body.String(), `"preview_plugin":"glb"`) ||
		!strings.Contains(objMeta.Body.String(), `"view":"asset-metadata"`) || strings.Contains(objMeta.Body.String(), "triangulated geometry fixture") {
		t.Fatalf("OBJ metadata should not materialize source: %d %s", objMeta.Code, objMeta.Body)
	}
	if got := request(t, mux, http.MethodGet, previewURL("geometry.obj", head), seed.OutsiderID, nil); got.Code != 404 {
		t.Fatalf("unrelated actor could access OBJ: %d", got.Code)
	}
	setTestPlugin(t, manager, previewplugins.GLB, false)
	if got := request(t, mux, http.MethodGet, previewURL("geometry.glb", head), seed.OwnerID, nil); got.Code != 404 {
		t.Fatalf("disabled glb endpoint: %d", got.Code)
	}
	if got := request(t, mux, http.MethodGet, previewURL("geometry.gltf", head), seed.OwnerID, nil); got.Code != 404 {
		t.Fatalf("disabled glTF endpoint: %d", got.Code)
	}
	if got := request(t, mux, http.MethodGet, previewURL("geometry.obj", head), seed.OwnerID, nil); got.Code != 404 {
		t.Fatalf("disabled OBJ endpoint: %d", got.Code)
	}
	for name, content := range map[string][]byte{"geometry.glb": headBytes, "geometry.gltf": inlineJSON, "geometry.obj": obj} {
		original := "/api/v1/repos/" + repoID + "/raw?" + url.Values{"path": {name}, "revision": {head}, "download": {"1"}}.Encode()
		if got := request(t, mux, http.MethodGet, original, seed.OwnerID, nil); got.Code != 200 ||
			!bytes.Equal(got.Body.Bytes(), content) || !strings.HasPrefix(got.Header().Get("Content-Disposition"), "attachment") {
			t.Fatalf("disabled plugin changed the original download for %s: %d %v", name, got.Code, got.Header())
		}
	}
	setTestPlugin(t, manager, previewplugins.GLB, true)
	compareURL := "/api/v1/repos/" + repoID + "/compare?base=" + base.Latest + "&head=" + pair
	diff := request(t, mux, http.MethodGet, compareURL, seed.OwnerID, nil)
	if diff.Code != http.StatusOK {
		t.Fatalf("native GLB diff: %d %s", diff.Code, diff.Body)
	}
	selection := decode[compareResponse](t, diff)
	if selection.RepositoryID != repoID || selection.Base != base.Latest || selection.Head != pair ||
		len(selection.Files) != 1 || selection.Files[0].Path != "geometry.glb" || !selection.Files[0].Binary {
		t.Fatalf("expected a native binary change at the exact pins: %+v", selection)
	}
	if script := os.Getenv("VERSIONLAB_TEST_GLB_BROWSER"); script != "" {
		root := os.Getenv("VERSIONLAB_TEST_GLB_WEB_ROOT")
		mux.HandleFunc("GET /api/v1/auth/me", func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, http.StatusOK, map[string]any{"user": map[string]string{"id": seed.OwnerID, "username": "owner", "email": "owner@example.com"}})
		})
		mux.HandleFunc("GET /api/v1/instance", func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, http.StatusOK, map[string]any{"name": "VersionLab", "allow_public_registration": true, "default_repository_visibility": "private"})
		})
		mux.HandleFunc("GET /_app/", http.FileServer(http.Dir(root)).ServeHTTP)
		mux.HandleFunc("GET /isolated-glb.html", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Security-Policy", "sandbox allow-scripts; frame-ancestors 'self'")
			http.ServeFile(w, r, filepath.Join(root, "isolated-glb.html"))
		})
		mux.HandleFunc("GET /owner/native-merge", func(w http.ResponseWriter, r *http.Request) { http.ServeFile(w, r, filepath.Join(root, "index.html")) })
		mux.HandleFunc("GET /owner/native-merge/compare", func(w http.ResponseWriter, r *http.Request) { http.ServeFile(w, r, filepath.Join(root, "index.html")) })
		mux.HandleFunc("POST /fixture/glb", func(w http.ResponseWriter, r *http.Request) {
			enabled := r.URL.Query().Get("enabled")
			if enabled != "true" && enabled != "false" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if _, err := manager.Update(manager.Snapshot().Revision, map[string]json.RawMessage{
				"preview_plugins.glb": json.RawMessage(enabled),
			}); err != nil {
				http.Error(w, "unable to change fixture plugin", http.StatusInternalServerError)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		})
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			r.Header.Set("X-Test-User", seed.OwnerID)
			mux.ServeHTTP(w, r)
		}))
		defer server.Close()
		cmd := exec.CommandContext(t.Context(), "node", script, server.URL, base.Latest, head, pair)
		cmd.Stderr, cmd.Stdout = os.Stderr, os.Stdout
		if err := cmd.Run(); err != nil {
			t.Fatal(err)
		}
	}
}
