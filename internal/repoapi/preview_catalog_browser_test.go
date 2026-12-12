package repoapi

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Open-VCS/VersionLab/internal/adminapi"
	"github.com/Open-VCS/VersionLab/internal/authapi"
	"github.com/Open-VCS/VersionLab/internal/lore"
	"github.com/Open-VCS/VersionLab/internal/plugincatalog"
	"github.com/Open-VCS/VersionLab/internal/previewplugins"
	"github.com/Open-VCS/VersionLab/internal/store"
	"github.com/Open-VCS/VersionLab/internal/websession"
	"github.com/google/uuid"
)

func TestOfficialInstalledPreviewPackageBrowser(t *testing.T) {
	script := os.Getenv("VERSIONLAB_TEST_PLUGIN_BROWSER")
	if script == "" {
		t.Skip("set VERSIONLAB_TEST_PLUGIN_BROWSER to the VersionLab preview catalog browser fixture")
	}
	webRoot := os.Getenv("VERSIONLAB_TEST_PLUGIN_WEB_ROOT")
	if _, err := os.Stat(filepath.Join(webRoot, "index.html")); err != nil {
		t.Fatal("build VersionLab web first and set VERSIONLAB_TEST_PLUGIN_WEB_ROOT")
	}
	f := newNativeMergeTrial(t)
	db, err := store.Open(t.Context(), "sqlite:"+filepath.Join(t.TempDir(), "catalog.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := store.Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	seed := seedBase(t, db)
	if _, err := db.Exec("UPDATE users SET is_admin=TRUE WHERE id=?", seed.OwnerID); err != nil {
		t.Fatal(err)
	}
	sessionBytes, csrfBytes := make([]byte, 32), make([]byte, 32)
	if _, err := rand.Read(sessionBytes); err != nil {
		t.Fatal(err)
	}
	if _, err := rand.Read(csrfBytes); err != nil {
		t.Fatal(err)
	}
	session, csrf := base64.RawURLEncoding.EncodeToString(sessionBytes), base64.RawURLEncoding.EncodeToString(csrfBytes)
	now := time.Now().UTC()
	if _, err := db.Exec(`INSERT INTO sessions (id,user_id,session_token,csrf_token,created_at,expires_at,last_rotated_at)
		VALUES (?,?,?,?,?,?,?)`, uuid.NewString(), seed.OwnerID, websession.IDDigest(session), websession.CSRFDigest(csrf),
		now.Format(time.RFC3339Nano), now.Add(time.Hour).Format(time.RFC3339Nano), now.Format(time.RFC3339Nano)); err != nil {
		t.Fatal(err)
	}
	cli, err := lore.Open(f.bin)
	if err != nil {
		t.Fatal(err)
	}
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
	f.commit(workspace, "world.wikinote", "# Studio scene notes\n\n**Late lighting pass.**\n\n<script>window.unsafeProfileScript = true</script>\n")
	pin := f.get(workspace, "main", false).Latest
	t.Setenv("HOME", f.home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(f.home, ".config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(f.home, ".local", "share"))
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key := hex.EncodeToString(pub)
	manifest, err := json.Marshal(plugincatalog.Manifest{
		SchemaVersion: 1, ID: "studio-notes", Version: "1.0.0", Name: "Studio notes", Description: "Preview a studio wiki note as Markdown.",
		Hook: "markdown-extension", Extensions: []string{"wikinote"},
	})
	if err != nil {
		t.Fatal(err)
	}
	envelope, err := json.Marshal(plugincatalog.Envelope{
		PublicKey: key, Manifest: base64.StdEncoding.EncodeToString(manifest),
		Signature: hex.EncodeToString(ed25519.Sign(priv, append([]byte("VersionLab preview-plugin v1\x00"), manifest...))),
	})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	server := httptest.NewUnstartedServer(mux)
	defer server.Close()
	t.Setenv("VERSIONLAB_PUBLIC_URL", "http://"+server.Listener.Addr().String())
	chooser := testPreviewManager(t, previewplugins.Raster)
	userID := func(r *http.Request) (string, error) { return authapi.UserID(r, db) }
	authapi.Register(mux, db)
	adminapi.Register(mux, db, userID, adminapi.Options{Configuration: chooser})
	RegisterWithOptions(mux, db, userID, cli, Options{
		Configuration: chooser, Root: f.root, RemoteBaseURL: strings.TrimSuffix(f.remoteURL, "/owner/native-merge"),
	})
	shell := func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, filepath.Join(webRoot, "index.html"))
	}
	mux.HandleFunc("GET /_app/", http.FileServer(http.Dir(webRoot)).ServeHTTP)
	mux.HandleFunc("GET /owner/native-merge", shell)
	mux.HandleFunc("GET /admin/settings", shell)
	mux.HandleFunc("GET /admin/plugins", shell)
	server.Start()
	cmd := exec.CommandContext(t.Context(), "node", script, server.URL, pin, key, string(envelope))
	cmd.Env = append(os.Environ(), "SL_FIXTURE_SESSION="+session, "SL_FIXTURE_CSRF="+csrf)
	cmd.Stderr, cmd.Stdout = os.Stderr, os.Stdout
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
}
