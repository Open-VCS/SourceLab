package repoapi

import (
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/lore"
	"github.com/Open-VCS/SourceLab/internal/store"
	"github.com/google/uuid"
)

func TestOfficialPullCommitPolicyCountsSecondParentsAndExcludesSharedCommits(t *testing.T) {
	f := newNativeMergeTrial(t)
	db, err := store.Open(t.Context(), "sqlite:"+filepath.Join(t.TempDir(), "commit-policies.db"))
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
	config, err := instanceconfig.Open(filepath.Join(t.TempDir(), "sourcelab.toml"), instanceconfig.Options{})
	if err != nil {
		t.Fatal(err)
	}
	set := func(value string) {
		t.Helper()
		if _, err := config.Update(config.Snapshot().Revision, map[string]json.RawMessage{instanceconfig.PullMaxCommitsKey: json.RawMessage(value)}); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", f.home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(f.home, ".config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(f.home, ".local", "share"))
	seed := seedBase(t, db)
	mux := http.NewServeMux()
	RegisterWithOptions(mux, db, testUserID, cli, Options{
		Configuration: config, Root: f.root, RemoteBaseURL: strings.TrimSuffix(f.remoteURL, "/owner/native-merge"),
	})
	id, storage := uuid.NewString(), uuid.NewString()
	work := filepath.Join(f.root, storage)
	if err := os.Mkdir(work, 0o700); err != nil {
		t.Fatal(err)
	}
	f.run(work, "repository", "create", f.remoteURL)
	native, err := os.ReadFile(filepath.Join(work, ".lore", "id"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO repositories (id,project_id,storage_id,owner_id,slug,visibility,lore_repository_id,
		lore_remote_name,provisioning_state,created_at) VALUES (?,?,?,?,'native-merge','private',?,'owner/native-merge','active',?)`,
		id, seed.ProjectID, storage, seed.OwnerID, hex.EncodeToString(native), nowTimestamp()); err != nil {
		t.Fatal(err)
	}
	f.commit(work, "base.txt", "Common base")
	f.run(work, "branch", "create", "feature", "--scope", "default")
	f.run(work, "branch", "create", "side", "--scope", "default")
	f.commit(work, "target.txt", "Target-only commit")
	target := f.get(work, "main", false)
	authoritativeTip := func(branch pullBranch) string {
		t.Helper()
		events := parseLoreEvents(f.run(work, "--remote", "branch", "info", branch.ID))
		row, ok := branchFromInfo(events, branch.ID)
		if !ok {
			t.Fatalf("could not confirm remote tip of %s", branch.Name)
		}
		return row.Revision
	}
	target.Latest = authoritativeTip(target)

	f.run(work, "branch", "switch", "side")
	f.commit(work, "side.txt", "Second-parent commit")
	side := f.get(work, "side", false)
	f.run(work, "branch", "switch", "feature")
	f.commit(work, "feature.txt", "First-parent commit")
	mergeSide := func() {
		t.Helper()
		f.run(work, "--cache", "branch", "merge", "start", "--ignore-links", side.ID, "--message", "Merge side branch")
		f.run(work, "push")
	}
	mergeSide()
	feature := f.get(work, "feature", false)
	feature.Latest = authoritativeTip(feature)
	path := "/api/v1/repos/" + id + "/pulls"
	create := func(title string, status int) string {
		t.Helper()
		res := request(t, mux, http.MethodPost, path, seed.OwnerID, map[string]string{"title": title, "source": feature.ID, "target": target.ID})
		if res.Code != status || (status == http.StatusConflict && !strings.Contains(res.Body.String(), "source-only commits")) {
			t.Fatalf("create %q: %d %s", title, res.Code, res.Body)
		}
		if status == http.StatusCreated {
			id := decode[map[string]string](t, res)["id"]
			var base string
			if err := db.QueryRow("SELECT base_revision FROM pull_requests WHERE id=?", id).Scan(&base); err != nil || base != target.Latest {
				t.Fatalf("pull request admitted target %q, want %q: %v", base, target.Latest, err)
			}
			return id
		}
		return ""
	}
	// Read the independent ground-truth ancestor sets from stock Lore.
	// Creating a branch can itself introduce a revision; don't assume the
	// graph contains only the commits deliberately authored by this test.
	ancestry := func(pin string, firstParent bool) map[string]bool {
		t.Helper()
		seen := map[string]bool{}
		queue := []string{pin}
		for len(queue) != 0 {
			at := queue[len(queue)-1]
			queue = queue[:len(queue)-1]
			if seen[at] {
				continue
			}
			seen[at] = true
			events := parseLoreEvents(f.run(work, "--remote", "revision", "info", at))
			info, ok := parseCommitDetail(events, hex.EncodeToString(native), at)
			if !ok {
				t.Fatalf("incomplete authoritative test graph at %s", at)
			}
			if firstParent && len(info.Parents) > 1 {
				info.Parents = info.Parents[:1]
			}
			queue = append(queue, info.Parents...)
		}
		return seen
	}
	difference := func(head, base string, firstParent bool) int {
		t.Helper()
		baseSet, headSet := ancestry(base, false), ancestry(head, firstParent)
		count := 0
		for pin := range headSet {
			if !baseSet[pin] {
				count++
			}
		}
		return count
	}

	initial := difference(feature.Latest, target.Latest, false)
	if oneParent := difference(feature.Latest, target.Latest, true); initial <= oneParent {
		t.Fatalf("second-parent DAG fixture is not discriminating: full=%d first-parent=%d", initial, oneParent)
	}
	setTeam := func(limit int) {
		t.Helper()
		if _, err := db.Exec("UPDATE teams SET pull_max_commits=? WHERE id=?", limit, seed.TeamNamespaceID); err != nil {
			t.Fatal(err)
		}
	}
	setRepo := func(limit int) {
		t.Helper()
		if _, err := db.Exec("UPDATE repositories SET pull_max_commits=? WHERE id=?", limit, id); err != nil {
			t.Fatal(err)
		}
	}
	setTeam(initial - 1)
	setRepo(initial + 1)
	create("second parent must count even when the repository ceiling is higher", http.StatusConflict)
	if root, script := os.Getenv("SOURCELAB_TEST_PULL_COMMIT_WEB"), os.Getenv("SOURCELAB_TEST_PULL_COMMIT_BROWSER"); root != "" && script != "" {
		mux.Handle("GET /_app/", http.FileServer(http.Dir(root)))
		mux.HandleFunc("GET /api/v1/auth/me", func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(w, http.StatusOK, map[string]any{"user": map[string]string{
				"id": seed.OwnerID, "username": "owner", "email": "owner@example.test",
			}})
		})
		mux.HandleFunc("GET /api/v1/instance", func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(w, http.StatusOK, map[string]any{"name": "SourceLab", "allow_public_registration": true, "default_repository_visibility": "private"})
		})
		mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
			http.ServeFile(w, r, filepath.Join(root, "index.html"))
		})
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			r.Header.Set("X-Test-User", seed.OwnerID)
			mux.ServeHTTP(w, r)
		}))
		defer server.Close()
		child := exec.CommandContext(t.Context(), "node", script, server.URL, strconv.Itoa(initial-1))
		output, err := child.CombinedOutput()
		if err != nil {
			t.Fatalf("Chromium: %v\n%s", err, output)
		}
		t.Log(string(output))
	}
	setTeam(0)
	setRepo(initial)
	pull := create("at the independently verified count", http.StatusCreated)
	f.commit(work, "followup.txt", "Fourth source-only commit")
	updated := f.get(work, "feature", false)
	updated.Latest = authoritativeTip(updated)
	advanced := difference(updated.Latest, target.Latest, false)
	if advanced <= initial {
		t.Fatalf("expected more commits after the native push: before=%d after=%d", initial, advanced)
	}
	refresh := func(expected string, want int) {
		t.Helper()
		res := request(t, mux, http.MethodPost, path+"/"+pull+"/refresh-source", seed.OwnerID, map[string]string{"head_revision": expected})
		if res.Code != want || (want == http.StatusConflict && !strings.Contains(res.Body.String(), "source-only commits")) {
			t.Fatalf("refresh: %d %s", res.Code, res.Body)
		}
	}
	refresh(feature.Latest, http.StatusConflict)
	set(strconv.Itoa(advanced))
	setRepo(0)
	refresh(feature.Latest, http.StatusOK)
	f.run(work, "branch", "switch", "main")
	mergeSide()
	target.Latest = authoritativeTip(target)
	shared := difference(updated.Latest, target.Latest, false)
	if shared >= advanced {
		t.Fatalf("new target should contain shared second-parent commits: before=%d after=%d", advanced, shared)
	}
	set(strconv.Itoa(shared))
	create("shared second parent excluded", http.StatusCreated)

}
