package repoapi

import (
	"bytes"
	"encoding/binary"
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

func TestMediaPreviewHeaders(t *testing.T) {
	validWebM := []byte("\x1a\x45\xdf\xa3\x87\x42\x82\x84webm")
	if !mediaHeaderMatches(validWebM, mediaPreviewMIME("asset.WEBM")) ||
		!mediaHeaderMatches(mediaTrialWave(), mediaPreviewMIME("clip.wav")) {
		t.Fatal("valid pinned media headers were refused")
	}
	for _, data := range [][]byte{[]byte("<html>"), validWebM[:4], validWebM[:len(validWebM)-1],
		append(append([]byte{}, validWebM[:8]...), []byte("mkv!")...)} {
		if mediaHeaderMatches(data, "video/webm") {
			t.Fatalf("unverified WebM header was accepted: %q", data)
		}
	}
	if mediaPreviewMIME("asset.svg") != "" || mediaHeaderMatches(mediaTrialWave(), "video/webm") {
		t.Fatal("unexpected supported MIME")
	}
}

func mediaTrialWave() []byte { return mediaTrialWaveSeconds(30) }

func mediaTrialWaveSeconds(seconds int) []byte {
	const sampleRate = 48000
	dataSize := sampleRate * 2 * seconds
	out := make([]byte, 44+dataSize)
	put32 := func(i int, v uint32) { binary.LittleEndian.PutUint32(out[i:], v) }
	put16 := func(i int, v uint16) { binary.LittleEndian.PutUint16(out[i:], v) }
	copy(out, "RIFF")
	put32(4, uint32(len(out)-8))
	copy(out[8:], "WAVEfmt ")
	put32(16, 16)
	put16(20, 1)
	put16(22, 1)
	put32(24, sampleRate)
	put32(28, sampleRate*2)
	put16(32, 2)
	put16(34, 16)
	copy(out[36:], "data")
	put32(40, uint32(dataSize))
	for i := 44; i < len(out); i += 2 {
		put16(i, uint16((i%201)*100))
	}
	return out
}

func TestOfficialPinnedMediaPreviewRanges(t *testing.T) {
	f := newNativeMergeTrial(t)
	db, err := store.Open(t.Context(), "sqlite:"+filepath.Join(t.TempDir(), "media.db"))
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
	repoIdentity, err := os.ReadFile(filepath.Join(workspace, ".lore", "id"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`INSERT INTO repositories (id,project_id,storage_id,owner_id,slug,visibility,lore_repository_id,
		lore_remote_name,provisioning_state,created_at) VALUES (?,?,?,?,'native-merge','private',?,'owner/native-merge','active',?)`,
		repoID, seed.ProjectID, storageID, seed.OwnerID, hex.EncodeToString(repoIdentity), nowTimestamp())
	if err != nil {
		t.Fatal(err)
	}
	wave := mediaTrialWave()
	files := map[string][]byte{"asset.wav": wave, "wrong.wav": []byte("<html>"), "nested/asset.wav": wave, "nested/deeper/asset.wav": wave}
	if samplePath := os.Getenv("VERSIONLAB_TEST_WEBM"); samplePath != "" {
		data, err := os.ReadFile(samplePath)
		if err != nil {
			t.Fatal(err)
		}
		files["asset.webm"] = data
	}
	stage := []string{"stage", "--"}
	for name, data := range files {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(workspace, name)), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(workspace, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
		stage = append(stage, name)
	}
	oversize := filepath.Join(workspace, "oversize.wav")
	large, err := os.Create(oversize)
	if err != nil {
		t.Fatal(err)
	}
	if err := large.Truncate(maxMediaPreviewBytes + 1); err != nil {
		t.Fatal(err)
	}
	if err := large.Close(); err != nil {
		t.Fatal(err)
	}
	f.run(workspace, append(stage, "oversize.wav")...)
	f.run(workspace, "commit", "original media assets")
	f.run(workspace, "push")
	pin := f.get(workspace, "main", true)
	newWave := mediaTrialWaveSeconds(12)
	f.commit(workspace, "asset.wav", string(newWave))
	var newWebM []byte
	if secondSample := os.Getenv("VERSIONLAB_TEST_WEBM_AFTER"); secondSample != "" {
		if files["asset.webm"] == nil {
			t.Fatal("VERSIONLAB_TEST_WEBM_AFTER requires VERSIONLAB_TEST_WEBM")
		}
		newWebM, err = os.ReadFile(secondSample)
		if err != nil {
			t.Fatal(err)
		}
		f.commit(workspace, "asset.webm", string(newWebM))
	}
	head := f.get(workspace, "main", false)
	f.commit(workspace, "asset.wav", "not an audio clip anymore")
	linked := t.TempDir()
	linkedURL := strings.TrimSuffix(f.remoteURL, "native-merge") + "linked-media"
	f.run(linked, "repository", "create", linkedURL)
	f.commit(linked, "asset.wav", string(wave))
	f.run(workspace, "link", "add", "dependency", linkedURL, "/")
	f.commit(workspace, "link-commit.txt", "publish a tracked file alongside the link")
	linkPin, err := (&Server{lore: cli}).actualMergeBranch(t.Context(), workspace, "", pin.ID)
	if err != nil || linkPin == pin.Latest {
		t.Fatalf("native link test did not advance the advertised revision: %s %v", linkPin, err)
	}

	mux := http.NewServeMux()
	t.Setenv("HOME", f.home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(f.home, ".config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(f.home, ".local", "share"))
	manager := testPreviewManager(t, previewplugins.Media)
	RegisterWithOptions(mux, db, testUserID, cli, Options{
		Configuration: manager, Root: f.root, MirrorWorkspace: t.TempDir(), RemoteBaseURL: strings.TrimSuffix(f.remoteURL, "/owner/native-merge"),
	})
	endpoint := "/api/v1/repos/" + repoID + "/media-preview?"
	mediaURL := func(name, revision string) string {
		return endpoint + url.Values{"path": {name}, "revision": {revision}}.Encode()
	}
	for _, tc := range []struct {
		name, rangeHeader, user, revision string
		status                            int
		body                              []byte
	}{
		{"asset.wav", "bytes=0-43", seed.OwnerID, pin.Latest, 206, wave[:44]},
		{"asset.wav", "bytes=0-43", seed.OwnerID, head.Latest, 206, newWave[:44]},
		{"asset.wav", "bytes=120000-120511", seed.OwnerID, pin.Latest, 206, wave[120000:120512]},
		{"asset.wav", "bytes=0-5,8-10", seed.OwnerID, pin.Latest, 416, nil},
		{"asset.wav", "bytes=99999999-", seed.OwnerID, pin.Latest, 416, nil},
		{"asset.wav", "", seed.OwnerID, "main", 422, nil},
		{"asset.wav", "", "", pin.Latest, 404, nil},
		{"wrong.wav", "", seed.OwnerID, pin.Latest, 415, nil},
		{"nested/asset.wav", "bytes=120000-120511", seed.OwnerID, pin.Latest, 206, wave[120000:120512]},
		{"dependency/asset.wav", "", seed.OwnerID, linkPin, 404, nil},
		{"nested/deeper/asset.wav", "bytes=120000-120511", seed.OwnerID, pin.Latest, 206, wave[120000:120512]},
		{"oversize.wav", "", seed.OwnerID, pin.Latest, 413, nil},
	} {
		req := httptest.NewRequest(http.MethodGet, mediaURL(tc.name, tc.revision), nil)
		req.Header.Set("X-Test-User", tc.user)
		if tc.rangeHeader != "" {
			req.Header.Set("Range", tc.rangeHeader)
		}
		got := httptest.NewRecorder()
		mux.ServeHTTP(got, req)
		if got.Code != tc.status || (tc.body != nil && !bytes.Equal(tc.body, got.Body.Bytes())) {
			t.Fatalf("%s range %q: want %d, got %d (%s)", tc.name, tc.rangeHeader, tc.status, got.Code, got.Body.String()[:min(got.Body.Len(), 500)])
		}
		if tc.body != nil && (got.Header().Get("Content-Type") != "audio/wave" ||
			got.Header().Get("Accept-Ranges") != "bytes" || got.Header().Get("Content-Range") == "" ||
			got.Header().Get("Cache-Control") != "private, no-store" ||
			got.Header().Get("X-Content-Type-Options") != "nosniff") {
			t.Fatalf("missing media headers: %v", got.Header())
		}
	}
	if webM := files["asset.webm"]; webM != nil {
		req := httptest.NewRequest(http.MethodGet, mediaURL("asset.webm", pin.Latest), nil)
		req.Header.Set("X-Test-User", seed.OwnerID)
		req.Header.Set("Range", "bytes=4096-8191")
		got := httptest.NewRecorder()
		mux.ServeHTTP(got, req)
		if got.Code != 206 || !bytes.Equal(got.Body.Bytes(), webM[4096:8192]) {
			t.Fatalf("pinned WebM range failed: %d", got.Code)
		}
	}
	setTestPlugin(t, manager, previewplugins.Media, false)
	if got := request(t, mux, http.MethodGet, mediaURL("asset.wav", pin.Latest), seed.OwnerID, nil); got.Code != 404 {
		t.Fatalf("disabled media endpoint: %d", got.Code)
	}
	original := "/api/v1/repos/" + repoID + "/raw?" + url.Values{"path": {"asset.wav"}, "revision": {pin.Latest}, "download": {"1"}}.Encode()
	if got := request(t, mux, http.MethodGet, original, seed.OwnerID, nil); got.Code != 200 ||
		!bytes.Equal(got.Body.Bytes(), wave) || !strings.HasPrefix(got.Header().Get("Content-Disposition"), "attachment") {
		t.Fatalf("disabled plugin changed the original download: %d %v", got.Code, got.Header())
	}
	setTestPlugin(t, manager, previewplugins.Media, true)
	diffURL := "/api/v1/repos/" + repoID + "/compare?base=" + pin.Latest + "&head=" + head.Latest
	res := request(t, mux, http.MethodGet, diffURL, seed.OwnerID, nil)
	if res.Code != http.StatusOK {
		t.Fatalf("native media comparison: %d %s", res.Code, res.Body)
	}
	comparison := decode[compareResponse](t, res)
	expected := map[string]bool{"asset.wav": true}
	if newWebM != nil {
		expected["asset.webm"] = true
	}
	for _, file := range comparison.Files {
		if !file.Binary || !expected[file.Path] {
			t.Fatalf("unexpected native media diff: %+v", file)
		}
		delete(expected, file.Path)
	}
	if comparison.RepositoryID != repoID || comparison.Base != pin.Latest || comparison.Head != head.Latest ||
		len(expected) != 0 {
		t.Fatalf("native media comparison did not expose exact pins and binary metadata: %+v", comparison)
	}
	if browserScript := os.Getenv("VERSIONLAB_TEST_MEDIA_BROWSER"); browserScript != "" {
		webRoot := os.Getenv("VERSIONLAB_TEST_MEDIA_WEB_ROOT")
		mux.HandleFunc("GET /api/v1/auth/me", func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, http.StatusOK, map[string]any{"user": map[string]string{
				"id": seed.OwnerID, "username": "owner", "email": "owner@example.com",
			}})
		})
		mux.HandleFunc("GET /api/v1/instance", func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, http.StatusOK, map[string]any{
				"name": "VersionLab", "allow_public_registration": true, "default_repository_visibility": "private",
			})
		})
		mux.HandleFunc("POST /fixture/media", func(w http.ResponseWriter, r *http.Request) {
			enabled := r.URL.Query().Get("enabled")
			if enabled != "true" && enabled != "false" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if _, err := manager.Update(manager.Snapshot().Revision, map[string]json.RawMessage{
				"preview_plugins.media": json.RawMessage(enabled),
			}); err != nil {
				http.Error(w, "unable to change fixture media", http.StatusInternalServerError)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		})
		mux.HandleFunc("GET /_app/", http.FileServer(http.Dir(webRoot)).ServeHTTP)
		mux.HandleFunc("GET /owner/native-merge", func(w http.ResponseWriter, r *http.Request) {
			http.ServeFile(w, r, filepath.Join(webRoot, "index.html"))
		})
		mux.HandleFunc("GET /owner/native-merge/compare", func(w http.ResponseWriter, r *http.Request) {
			http.ServeFile(w, r, filepath.Join(webRoot, "index.html"))
		})
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			r.Header.Set("X-Test-User", seed.OwnerID)
			mux.ServeHTTP(w, r)
		}))
		defer server.Close()
		args := []string{browserScript, server.URL, repoID, pin.Latest, head.Latest}
		if newWebM != nil {
			args = append(args, "webm")
		}
		cmd := exec.CommandContext(t.Context(), "node", args...)
		cmd.Stderr, cmd.Stdout = os.Stderr, os.Stdout
		if err := cmd.Run(); err != nil {
			t.Fatal(err)
		}
		// Chromium may cancel an in-flight range when its page closes. Wait
		// for the handlers to finish before checking their staging cleanup.
		server.Close()
	}
	if files, err := filepath.Glob(filepath.Join(workspace, ".versionlab-file-*")); err != nil || len(files) != 0 {
		t.Fatalf("media preview left scratch files: %q %v", files, err)
	}
}
