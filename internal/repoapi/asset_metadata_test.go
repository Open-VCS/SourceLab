package repoapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/Open-VCS/VersionLab/internal/lore"
	"github.com/Open-VCS/VersionLab/internal/previewplugins"
	"github.com/Open-VCS/VersionLab/internal/store"
	"github.com/google/uuid"
)

type assetMetadataNativeCommands struct {
	lore.CLI
	mu                  sync.Mutex
	calls, dumps, syncs int
	writes              map[string]int
}

func (c *assetMetadataNativeCommands) record(args []string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls++
	s := " " + strings.Join(args, " ") + " "
	if strings.Contains(s, " repository dump ") {
		c.dumps++
	}
	if strings.Contains(s, " sync ") {
		c.syncs++
	}
	if strings.Contains(s, " file write ") {
		if c.writes == nil {
			c.writes = make(map[string]int)
		}
		c.writes[argValue(args, "--path")]++
	}
}
func (c *assetMetadataNativeCommands) Run(ctx context.Context, dir string, offline bool, args ...string) (string, error) {
	c.record(args)
	return c.CLI.Run(ctx, dir, offline, args...)
}
func (c *assetMetadataNativeCommands) RunLimited(ctx context.Context, dir string, offline bool, limit int, args ...string) (string, error) {
	c.record(args)
	return c.CLI.RunLimited(ctx, dir, offline, limit, args...)
}
func (c *assetMetadataNativeCommands) count(path string) (calls, dump, syncs, writes int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.calls, c.dumps, c.syncs, c.writes[path]
}

func TestOfficialPinnedAssetMetadataDoesNotMaterializeFiles(t *testing.T) {
	f := newNativeMergeTrial(t)
	db, err := store.Open(t.Context(), "sqlite:"+filepath.Join(t.TempDir(), "asset.db"))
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
	tracked := &assetMetadataNativeCommands{CLI: cli}
	seed := seedBase(t, db)
	repoID, storageID := uuid.NewString(), uuid.NewString()
	workspace := filepath.Join(f.root, storageID)
	if err := os.Mkdir(workspace, 0o700); err != nil {
		t.Fatal(err)
	}
	f.run(workspace, "repository", "create", f.remoteURL)
	nativeID, err := os.ReadFile(filepath.Join(workspace, ".lore", "id"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO repositories (id,project_id,storage_id,owner_id,slug,visibility,lore_repository_id,
		lore_remote_name,provisioning_state,created_at) VALUES (?,?,?,?,'native-merge','private',?,'owner/native-merge','active',?)`,
		repoID, seed.ProjectID, storageID, seed.OwnerID, hex.EncodeToString(nativeID), nowTimestamp()); err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{
		"nested/texture.PNG": texturePNG(t, 5, 4, 140),
		"geometry.glb":       previewModelFixture(t, []float32{-1, -1, 0, 1, -1, 0, 0, 1, 0}, ""),
		"clip.wav":           mediaTrialWave(),
		"fake.wav":           []byte("ordinary text under a media filename\n"),
		"notes.txt":          []byte("ordinary text stays ordinary\n"),
	}
	if name := os.Getenv("VERSIONLAB_TEST_WEBM"); name != "" {
		files["clip.webm"], err = os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
	} else {
		// Stock Lore stores this as an ordinary file; metadata intentionally
		// makes no claim about the format of its contents.
		files["clip.webm"] = []byte("WebM-named metadata fixture")
	}
	stage := []string{"stage", "--"}
	for name, data := range files {
		file := filepath.Join(workspace, name)
		if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, data, 0o600); err != nil {
			t.Fatal(err)
		}
		stage = append(stage, name)
	}
	f.run(workspace, stage...)
	f.run(workspace, "commit", "pin mixed assets")
	f.run(workspace, "push")
	first := f.get(workspace, "main", false)
	f.commit(workspace, "fake.wav", "different size on the current branch")
	next := f.get(workspace, "main", false)
	if first.Latest == next.Latest {
		t.Fatal("native history did not move")
	}

	t.Setenv("HOME", f.home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(f.home, ".config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(f.home, ".local", "share"))
	manager := testPreviewManager(t)
	mux := http.NewServeMux()
	RegisterWithOptions(mux, db, testUserID, tracked, Options{Configuration: manager,
		Root: f.root, RemoteBaseURL: strings.TrimSuffix(f.remoteURL, "/owner/native-merge")})
	endpoint := func(route, name, pin string, args ...string) string {
		q := url.Values{"path": {name}}
		if pin != "" {
			q.Set("revision", pin)
		}
		for i := 0; i < len(args); i += 2 {
			q.Set(args[i], args[i+1])
		}
		return "/api/v1/repos/" + repoID + "/" + route + "?" + q.Encode()
	}
	for name, plugin := range map[string]previewplugins.ID{
		"nested/texture.PNG": previewplugins.Raster,
		"geometry.glb":       previewplugins.GLB,
		"clip.wav":           previewplugins.Media,
		"clip.webm":          previewplugins.Media,
		"fake.wav":           previewplugins.Media,
	} {
		c0, d0, s0, w0 := tracked.count(name)
		res := request(t, mux, http.MethodGet, endpoint("file", name, first.Latest, "view", "asset-metadata"), seed.OwnerID, nil)
		if res.Code != 200 {
			t.Fatalf("%s: %d %s", name, res.Code, res.Body)
		}
		got := decode[assetMetadataResponse](t, res)
		if got.View != "asset-metadata" || got.Path != name || got.Revision != first.Latest || got.Size != int64(len(files[name])) || got.PreviewPlugin != plugin ||
			bytes.Contains(res.Body.Bytes(), []byte(`"mime"`)) || bytes.Contains(res.Body.Bytes(), []byte(`"is_binary"`)) ||
			bytes.Contains(res.Body.Bytes(), []byte(`"content"`)) {
			t.Fatalf("%s exposed incorrect or inspected metadata: %+v", name, got)
		}
		c1, d1, s1, w1 := tracked.count(name)
		if c1-c0 != d1-d0 || d1 == d0 || s0 != s1 || w0 != w1 {
			t.Fatalf("%s expected only native metadata calls, got calls=%d dumps=%d syncs=%d writes=%d", name, c1-c0, d1-d0, s1-s0, w1-w0)
		}
		t.Logf("%s: %d scoped metadata commands, %d syncs, %d writes", name, d1-d0, s1-s0, w1-w0)
		res = request(t, mux, http.MethodGet, endpoint("raw", name, first.Latest, "download", "1"), seed.OwnerID, nil)
		if res.Code != 200 || !bytes.Equal(res.Body.Bytes(), files[name]) || !strings.HasPrefix(res.Header().Get("Content-Disposition"), "attachment") {
			t.Fatalf("%s original download changed: %d %v", name, res.Code, res.Header())
		}
	}
	before, _, _, _ := tracked.count("")
	bad := request(t, mux, http.MethodGet, endpoint("file", "geometry.glb", first.Latest, "view", "asset-metadata"), seed.OutsiderID, nil)
	after, _, _, _ := tracked.count("")
	if bad.Code != 404 || before != after {
		t.Fatalf("private metadata attempted native access: %d %d calls", bad.Code, after-before)
	}
	for _, tuple := range [][3]string{
		{"fake.wav", first.Latest, ""},                // intentional full inspection of a misnamed text asset
		{"fake.wav", "", "asset-metadata"},            // no verified pin: preserve the legacy read
		{"notes.txt", first.Latest, "asset-metadata"}, // general text opts in but retains old response
	} {
		res := request(t, mux, http.MethodGet, endpoint("file", tuple[0], tuple[1], "view", tuple[2]), seed.OwnerID, nil)
		if res.Code != 200 || decode[fileResponse](t, res).Content == "" || bytes.Contains(res.Body.Bytes(), []byte(`"view"`)) {
			t.Fatalf("file content fallback changed: %d %s", res.Code, res.Body)
		}
	}
	if script := os.Getenv("VERSIONLAB_TEST_ASSET_METADATA_BROWSER"); script != "" {
		// The default-off catalog verifies that file selection never hydrates bytes while previews are disabled.
		root := os.Getenv("VERSIONLAB_TEST_ASSET_METADATA_WEB_ROOT")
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
		mux.HandleFunc("GET /fixture/writes", func(w http.ResponseWriter, r *http.Request) {
			_, _, _, writes := tracked.count(r.URL.Query().Get("path"))
			w.Header().Set("Cache-Control", "no-store")
			writeJSON(w, http.StatusOK, map[string]int{"writes": writes})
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
		expected := make(map[string]map[string]any)
		for _, name := range []string{"geometry.glb", "clip.wav", "clip.webm", "nested/texture.PNG"} {
			digest := sha256.Sum256(files[name])
			expected[name] = map[string]any{"size": len(files[name]), "sha": hex.EncodeToString(digest[:])}
		}
		data, err := json.Marshal(expected)
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.CommandContext(t.Context(), "node", script, server.URL, first.Latest, string(data))
		cmd.Stderr, cmd.Stdout = os.Stderr, os.Stdout
		if err := cmd.Run(); err != nil {
			t.Fatal(err)
		}
		server.Close()
	}
	if found, err := filepath.Glob(filepath.Join(workspace, ".versionlab-file-*")); err != nil || len(found) != 0 {
		t.Fatalf("file reads left stages: %v %v", found, err)
	}
}
