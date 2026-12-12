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

	"github.com/Open-VCS/VersionLab/internal/lore"
	"github.com/Open-VCS/VersionLab/internal/previewplugins"
	"github.com/Open-VCS/VersionLab/internal/store"
	"github.com/Open-VCS/VersionLab/internal/workaccess"
	"github.com/Open-VCS/VersionLab/internal/workqueue"
	"github.com/google/uuid"
)

func TestOfficialBrowserRepositoryPullCreation(t *testing.T) {
	script, root := os.Getenv("VERSIONLAB_TEST_PULL_LIST_BROWSER"), os.Getenv("VERSIONLAB_TEST_PULL_LIST_WEB_ROOT")
	if script == "" || root == "" {
		t.Skip("set native browser script and compiled web root to run the pull-list browser integration")
	}
	f := newNativeMergeTrial(t)
	db, err := store.Open(t.Context(), "sqlite:"+filepath.Join(t.TempDir(), "pulls.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := store.Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	orm, err := store.OpenGORMFromDB(db)
	if err != nil {
		t.Fatal(err)
	}
	cli, err := lore.Open(f.bin)
	if err != nil {
		t.Fatal(err)
	}

	t.Setenv("HOME", f.home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(f.home, ".config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(f.home, ".local", "share"))
	seed := seedBase(t, db)
	base := strings.TrimSuffix(f.remoteURL, "/owner/native-merge")
	var mainDir, headPin, basePin, sourceID, targetID string
	fixtures := os.Getenv("VERSIONLAB_TEST_UNREAL_FIXTURES")
	readAsset := func(name string) string {
		data, err := os.ReadFile(filepath.Join(fixtures, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	setup := func(slug string, feature, archived, pullsEnabled bool) string {
		t.Helper()
		id, storage := uuid.NewString(), uuid.NewString()
		dir := filepath.Join(f.root, storage)
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		name := "owner/" + slug
		f.run(dir, "repository", "create", base+"/"+name)
		identity, err := os.ReadFile(filepath.Join(dir, ".lore", "id"))
		if err != nil {
			t.Fatal(err)
		}
		f.commit(dir, "base.txt", "base")
		if feature {
			if fixtures != "" {
				mainDir = dir
				f.commit(dir, "map.uasset", readAsset("DT_MyTable1.uasset"))
			}
			f.run(dir, "branch", "create", "feature", "--scope", "default")
			f.run(dir, "branch", "switch", "feature")
			f.commit(dir, "feature.txt", "a real branch change")
			if fixtures != "" {
				f.commit(dir, "map.uasset", readAsset("BP_BrushBaker.uasset"))
				featureState := f.get(dir, "feature", false)
				headPin, sourceID = featureState.Latest, featureState.ID
				f.run(dir, "push", featureState.ID)
			}
			f.run(dir, "branch", "switch", "main")
			if fixtures != "" {
				f.commit(dir, "map.uasset", readAsset("BP_BrushBaker_Before.uasset"))
				targetState := f.get(dir, "main", false)
				basePin, targetID = targetState.Latest, targetState.ID
			}
		}
		if _, err := db.Exec(`INSERT INTO repositories
			(id, project_id, storage_id, owner_id, slug, visibility, lore_repository_id, lore_remote_name, provisioning_state, archived, pulls_enabled, created_at)
			VALUES (?,?,?,?,?,'private',?,?,'active',?,?,?)`, id, seed.ProjectID, storage, seed.OwnerID, slug, hex.EncodeToString(identity), name, archived, pullsEnabled, nowTimestamp()); err != nil {
			t.Fatal(err)
		}
		return id
	}
	repo := setup("native-merge", true, false, true)
	setup("starter", false, false, true)
	setup("archived", false, true, true)
	setup("disabled", false, false, false)
	if _, err := db.Exec(`INSERT INTO repository_collaborators (id,repository_id,user_id,role,created_at)
		VALUES (?,?,?,'read',?)`, uuid.NewString(), repo, seed.OutsiderID, nowTimestamp()); err != nil {
		t.Fatal(err)
	}

	mux := http.NewServeMux()
	RegisterWithOptions(mux, db, testUserID, cli, Options{Configuration: testPreviewManager(t, previewplugins.Unreal), Root: f.root, RemoteBaseURL: base})
	workqueue.RegisterManaged(mux, db, testUserID, true)
	workaccess.Register(mux, orm, testUserID)
	mux.Handle("GET /_app/", http.FileServer(http.Dir(root)))
	mux.HandleFunc("GET /api/v1/auth/me", func(w http.ResponseWriter, r *http.Request) {
		username := "owner"
		if r.Header.Get("X-Test-User") == seed.OutsiderID {
			username = "outsider"
		}
		writeJSON(w, http.StatusOK, map[string]any{"user": map[string]string{
			"id": r.Header.Get("X-Test-User"), "username": username, "email": username + "@example.com",
		}})
	})
	mux.HandleFunc("GET /api/v1/instance", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"name": "VersionLab", "default_repository_visibility": "private"})
	})
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, filepath.Join(root, "index.html"))
	})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		actor := seed.OwnerID
		if r.Header.Get("X-Fixture-Actor") == "reader" {
			actor = seed.OutsiderID
		}
		r.Header.Set("X-Test-User", actor)
		mux.ServeHTTP(w, r)
	}))
	defer srv.Close()
	mux.Handle("GET /unreal-metadata.wasm", http.FileServer(http.Dir(root)))
	mux.Handle("GET /unreal-metadata-worker.js", http.FileServer(http.Dir(root)))
	getRemote := func(id string) (string, error) {
		return (&Server{lore: cli}).actualMergeBranch(t.Context(), mainDir, "", id)
	}
	if fixtures != "" {
		mux.HandleFunc("POST /fixture/advance-target", func(w http.ResponseWriter, _ *http.Request) {
			source, sourceErr := getRemote(sourceID)
			target, targetErr := getRemote(targetID)
			if sourceErr != nil || targetErr != nil || source != headPin || target != basePin {
				http.Error(w, "conflict check altered a branch", http.StatusConflict)
				return
			}
			f.commit(mainDir, "another.txt", "advance target independently")
			w.WriteHeader(http.StatusNoContent)
		})
	}
	cmd := exec.CommandContext(t.Context(), "node", script, srv.URL, repo, basePin, headPin)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	if fixtures != "" {
		if actual, err := getRemote(sourceID); err != nil || actual != headPin {
			t.Fatal("source tip moved")
		}
		if actual, err := getRemote(targetID); err != nil || actual == basePin {
			t.Fatal("fixture did not move target")
		}
	}
}
