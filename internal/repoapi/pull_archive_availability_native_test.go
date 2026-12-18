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

	"github.com/Open-VCS/SourceLab/internal/lore"
	"github.com/Open-VCS/SourceLab/internal/store"
	"github.com/Open-VCS/SourceLab/internal/workqueue"
	"github.com/google/uuid"
)

func TestOfficialMergedPullSourceArchiveAvailability(t *testing.T) {
	f := newNativeMergeTrial(t)
	t.Setenv("HOME", f.home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(f.home, ".config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(f.home, ".local", "share"))
	db, err := store.Open(t.Context(), "sqlite:"+filepath.Join(t.TempDir(), "source-availability.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := store.Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	seed := seedBase(t, db)
	cli, err := lore.Open(f.bin)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	server := RegisterWithOptions(mux, db, testUserID, cli, Options{Root: f.root, RemoteBaseURL: strings.TrimSuffix(f.remoteURL, "/owner/native-merge")})
	workqueue.RegisterManagedWithMergeActions(mux, db, testUserID, true, nil, server.VerifyMergedSourceArchive, nil)
	repo, storage := uuid.NewString(), uuid.NewString()
	work := filepath.Join(f.root, storage)
	if err := os.Mkdir(work, 0o700); err != nil {
		t.Fatal(err)
	}
	f.run(work, "repository", "create", f.remoteURL)
	native, err := os.ReadFile(filepath.Join(work, ".lore", "id"))
	if err != nil {
		t.Fatal(err)
	}
	execSQL := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	execSQL(`INSERT INTO repositories (id,project_id,storage_id,owner_id,slug,visibility,lore_repository_id,lore_remote_name,provisioning_state,created_at)
	  VALUES (?,?,?,?,'native-merge','private',?,'owner/native-merge','active',?)`,
		repo, seed.ProjectID, storage, seed.OwnerID, hex.EncodeToString(native), nowTimestamp())
	f.commit(work, "base.txt", "base")
	target := f.get(work, "main", true)
	ordinary := "feature"
	synthetic := "mirror-sync-0f80e90f299b"
	makeBranch := func(name string) pullBranch {
		t.Helper()
		f.run(work, "branch", "create", name, "--scope", "default")
		f.run(work, "branch", "switch", name)
		f.commit(work, name+".txt", name)
		branch := f.get(work, name, false)
		f.run(work, "branch", "switch", "main")
		return branch
	}
	makeMergedPull := func(label, id, head string, mirror bool) string {
		t.Helper()
		pull := uuid.NewString()
		execSQL(`INSERT INTO pull_requests (id,repository_id,author_id,title,description,state,source_branch,target_branch,created_at,updated_at,
		  source_branch_id,target_branch_id,base_revision,head_revision,merged_revision)
		  VALUES (?,?,?,'Reviewed changes','','merged',?,'main',?,?,?,?,?,?,?)`,
			pull, repo, seed.OwnerID, label, nowTimestamp(), nowTimestamp(), id, target.ID, target.Latest, head, target.Latest)
		if mirror {
			execSQL("INSERT INTO mirror_resolution_reviews (pull_id,peer_revision) VALUES (?,?)", pull, head)
		}
		return "/api/v1/user/work/pulls/" + pull
	}
	check := func(path, actor, id, head string, want bool) {
		t.Helper()
		resp := request(t, mux, http.MethodGet, path, actor, nil)
		if resp.Code != 200 {
			t.Fatalf("pull detail %d: %s", resp.Code, resp.Body)
		}
		data := decode[struct {
			SourceID   string `json:"source_branch_id"`
			Head       string `json:"head_revision"`
			CanArchive bool   `json:"can_delete_source_branch"`
		}](t, resp)
		if data.SourceID != id || data.Head != head || data.CanArchive != want {
			t.Errorf("source details / archive eligibility = %+v, want ID %s head %s archive %t", data, id, head, want)
		}
	}
	unknown := strings.Repeat("b", 32)
	check(makeMergedPull(ordinary, unknown, target.Latest, false), seed.OwnerID, unknown, target.Latest, false)
	check(makeMergedPull("main", target.ID, target.Latest, false), seed.OwnerID, target.ID, target.Latest, false)
	var archivedPulls []string
	for _, name := range []string{ordinary, synthetic} {
		source := makeBranch(name)
		path := makeMergedPull(name, source.ID, source.Latest, name == synthetic)
		if name == ordinary {
			check(makeMergedPull(name, source.ID, target.Latest, false), seed.OwnerID, source.ID, target.Latest, false)
			f.run(work, "--remote", "branch", "protect", source.ID)
			check(path, seed.OwnerID, source.ID, source.Latest, false)
			f.run(work, "--remote", "branch", "unprotect", source.ID)
		}
		check(path, seed.OwnerID, source.ID, source.Latest, true)
		f.run(work, "--remote", "branch", "archive", source.ID)
		if output := f.run(work, "--remote", "branch", "info", source.ID); !strings.Contains(output, `"archived":true`) {
			t.Fatalf("stock Lore did not archive source: %s", output)
		}
		check(path, seed.OwnerID, source.ID, source.Latest, false)
		archivedPulls = append(archivedPulls, path)
	}
	t.Run("browser", func(t *testing.T) {
		script, root := os.Getenv("SOURCELAB_TEST_SOURCE_ARCHIVE_BROWSER"), os.Getenv("SOURCELAB_TEST_SOURCE_ARCHIVE_WEB")
		if script == "" || root == "" {
			t.Skip("set native browser script and compiled web root to test the merged source archive workflow")
		}
		live := makeBranch("delete-eligible")
		livePull := makeMergedPull("delete-eligible", live.ID, live.Latest, false)
		mux.Handle("GET /_app/", http.FileServer(http.Dir(root)))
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
			http.ServeFile(w, r, filepath.Join(root, "index.html"))
		})
		httpServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			r.Header.Set("X-Test-User", seed.OwnerID)
			mux.ServeHTTP(w, r)
		}))
		defer httpServer.Close()
		cmd := exec.CommandContext(t.Context(), "node", script, httpServer.URL,
			livePull, archivedPulls[0], archivedPulls[1], repo, live.ID, live.Latest)
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		if err := cmd.Run(); err != nil {
			t.Fatal(err)
		}
	})
}
