package repoapi

import (
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/lore"
	"github.com/Open-VCS/SourceLab/internal/mirrorjob"
	"github.com/Open-VCS/SourceLab/internal/mirrorpolicy"
	"github.com/Open-VCS/SourceLab/internal/projectapi"
	"github.com/Open-VCS/SourceLab/internal/store"
	"github.com/google/uuid"
)

func TestOfficialRepositoryMirrorPolicyBrowser(t *testing.T) {
	script, web := os.Getenv("SOURCELAB_TEST_MIRROR_POLICY_BROWSER"), os.Getenv("SOURCELAB_TEST_MIRROR_POLICY_WEB")
	if script == "" || web == "" {
		t.Skip("set compiled web directory and browser script to run the repository mirror policy workflow")
	}
	f := newNativeMergeTrial(t)
	t.Setenv("HOME", f.home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(f.home, ".config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(f.home, ".local", "share"))
	db, err := store.Open(t.Context(), "sqlite:"+filepath.Join(t.TempDir(), "mirror-policy.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := store.Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	seed := seedBase(t, db)
	cfg, err := instanceconfig.Open(filepath.Join(t.TempDir(), "sourcelab.toml"), instanceconfig.Options{})
	if err != nil {
		t.Fatal(err)
	}
	cli, err := lore.Open(f.bin)
	if err != nil {
		t.Fatal(err)
	}
	repositoryID, storage := uuid.NewString(), uuid.NewString()
	directory := filepath.Join(f.root, storage)
	if err := os.Mkdir(directory, 0o700); err != nil {
		t.Fatal(err)
	}
	f.run(directory, "repository", "create", f.remoteURL)
	f.commit(directory, "test.txt", "managed mirror test repository")
	branch := f.get(directory, "main", true)
	native, err := os.ReadFile(filepath.Join(directory, ".lore", "id"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO repositories
		(id,project_id,storage_id,owner_id,slug,visibility,lore_repository_id,lore_remote_name,provisioning_state,created_at)
		VALUES (?,?,?,?,'native-merge','private',?,'owner/native-merge','active',?)`,
		repositoryID, seed.ProjectID, storage, seed.OwnerID, hex.EncodeToString(native), nowTimestamp()); err != nil {
		t.Fatal(err)
	}

	mux := http.NewServeMux()
	var worker mirrorjob.Runner
	server := RegisterWithOptions(mux, db, testUserID, cli, Options{
		Root: f.root, RemoteBaseURL: strings.TrimSuffix(f.remoteURL, "/owner/native-merge"), MirrorWorkspace: t.TempDir(),
		MirrorSecretKey: []byte("local synthetic test fixture"), Configuration: cfg,
		SetMirrorRunner: func(r mirrorjob.Runner) { worker = r },
	})
	projectapi.Register(mux, db, testUserID, cfg)
	base := "/api/v1/repos/" + repositoryID + "/mirrors"
	created := request(t, mux, http.MethodPost, base+"/peers", seed.OwnerID,
		map[string]string{"kind": "git", "label": "Fixture Git destination", "url": "https://git.example.test/test/mirror.git", "branch": "main"})
	if created.Code != http.StatusCreated {
		t.Fatalf("create fixture destination: %d %s", created.Code, created.Body)
	}
	peerView := decode[mirrorPeerView](t, created)
	peer, ok := server.mirrorPeer(t.Context(), repositoryID, peerView.ID)
	if !ok {
		t.Fatal("resolve fixture destination")
	}
	job, err := mirrorjob.Create(t.Context(), worker.DB, mirrorjob.Job{
		RepositoryID: repositoryID, Actor: seed.OwnerID, LocalBranch: branch.ID, PeerRef: peer.ID, PeerBranch: "main",
		PeerKey: mirrorPeerKey(peer), Direction: mirrorpolicy.Push, IntervalSeconds: 3600, Enabled: true,
	}, time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	mux.Handle("GET /_app/", http.FileServer(http.Dir(web)))
	mux.HandleFunc("GET /api/v1/auth/me", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"user": map[string]string{
			"id": seed.OwnerID, "username": "owner", "email": "owner@example.test",
		}})
	})
	mux.HandleFunc("GET /api/v1/instance", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"name": "SourceLab", "default_repository_visibility": "private"})
	})
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			http.NotFound(w, r)
			return
		}
		http.ServeFile(w, r, filepath.Join(web, "index.html"))
	})
	local := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Header.Set("X-Test-User", seed.OwnerID)
		mux.ServeHTTP(w, r)
	}))
	defer local.Close()
	// Exercise actual authenticated repository & Team settings and the real
	// schedule endpoint. The test never starts a worker or contacts the peer.
	cmd := exec.CommandContext(t.Context(), "node", script, local.URL, repositoryID, seed.TeamNamespaceID, job.ID)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	var after mirrorjob.Job
	if err := worker.DB.First(&after, "id = ?", job.ID).Error; err != nil {
		t.Fatal(err)
	}
	if after != job {
		t.Fatalf("policy workflow changed a mapping or recovery state: before=%+v after=%+v", job, after)
	}
}
