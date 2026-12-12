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
	"github.com/Open-VCS/VersionLab/internal/workqueue"
	"github.com/google/uuid"
)

func TestNativeConflictEvidenceRequiresSuccessfulExactlyPinnedComparison(t *testing.T) {
	branch, head, target, base := strings.Repeat("1", 32), strings.Repeat("a", 64), strings.Repeat("2", 32), strings.Repeat("b", 64)
	pull := mergePullRecord{SourceBranchID: branch, HeadRevision: head, TargetBranchID: target, BaseRevision: base}
	begin := `{"tagName":"branchDiffBegin","data":{"sourceBranch":"` + branch + `","sourceRevision":"` + head +
		`","targetBranch":"` + target + `","targetRevision":"` + base + `"}}`
	conflict := `{"tagName":"branchDiffConflictBegin","data":{"conflictsCount":1}}`
	path := `{"tagName":"branchDiffConflict","data":{"sourceChange":{"path":"Content/Game.uasset"},"targetChange":{"path":"Content/Game.uasset"}}}`
	conflictEnd := `{"tagName":"branchDiffConflictEnd","data":{}}`
	end := `{"tagName":"branchDiffEnd","data":{}}`
	done := `{"tagName":"complete","data":{"status":0}}`
	parse := func(rows ...string) (int, []string, bool) {
		return nativeConflictEvidence(parseLoreEvents(strings.Join(rows, "\n")), pull)
	}
	count, paths, ok := parse(begin, conflict, path, conflictEnd, end, done)
	if !ok || count != 1 || strings.Join(paths, "") != "Content/Game.uasset" {
		t.Fatalf("wrong evidence: %d %v %v", count, paths, ok)
	}
	for _, events := range [][]string{
		{begin, conflict, path, conflictEnd, end},
		{begin, conflict, path, conflictEnd, end, `{"tagName":"revisionCommitRevision","data":{}}`, done},
		{strings.ReplaceAll(begin, base, strings.Repeat("c", 64)), conflict, path, conflictEnd, end, done},
		{begin, conflict, conflictEnd, end, done},
	} {
		if _, _, ok := parse(events...); ok {
			t.Fatal("accepted incomplete, inconsistent, different revision or writing preflight")
		}
	}
}

func TestNativeConflictGraphEvidenceDoesNotGuessPaths(t *testing.T) {
	ancestor := strings.Repeat("c", 64)
	raw := `{"tagName":"branchDiffBegin","data":{"baseRevision":"` + ancestor + `"}}
{"tagName":"branchDiffConflict","data":{"sourceChange":{"action":"keep","path":"good.uasset"},"targetChange":{"action":"keep","path":"good.uasset"}}}
{"tagName":"branchDiffConflict","data":{"sourceChange":{"action":"move","path":"renamed.uasset","fromPath":"old.uasset"},"targetChange":{"action":"keep","path":"old.uasset"}}}
{"tagName":"branchDiffConflict","data":{"sourceChange":{"action":"keep","path":"not-listed.uasset"},"targetChange":{"action":"keep","path":"not-listed.uasset"}}}`
	paths := []string{"good.uasset", "renamed.uasset"}
	revision, found := nativeConflictGraphEvidence(parseLoreEvents(raw), paths)
	if revision != ancestor || strings.Join(found, ",") != "good.uasset" {
		t.Fatalf("incorrect candidate paths or ancestor: %q %v", revision, found)
	}
	revision, found = nativeConflictGraphEvidence(parseLoreEvents(strings.Replace(raw, ancestor, "invalid", 1)), paths)
	if revision != "" || len(found) != 0 {
		t.Fatalf("invalid ancestor yielded graph candidates: %q %v", revision, found)
	}
}

func TestOfficialPullConflictCheckBinaryIdenticalCleanTextAndStale(t *testing.T) {
	f := newNativeMergeTrial(t)
	db, err := store.Open(t.Context(), "sqlite:"+filepath.Join(t.TempDir(), "conflicts.db"))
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
	repoID, storage := uuid.NewString(), uuid.NewString()
	work := filepath.Join(f.root, storage)
	if err := os.Mkdir(work, 0o700); err != nil {
		t.Fatal(err)
	}
	f.run(work, "repository", "create", f.remoteURL)
	identity, err := os.ReadFile(filepath.Join(work, ".lore", "id"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO repositories (id,project_id,storage_id,owner_id,slug,visibility,lore_repository_id,lore_remote_name,provisioning_state,created_at)
		VALUES (?,?,?,?,'native-merge','private',?,'owner/native-merge','active',?)`,
		repoID, seed.ProjectID, storage, seed.OwnerID, hex.EncodeToString(identity), nowTimestamp()); err != nil {
		t.Fatal(err)
	}
	fixtures := os.Getenv("VERSIONLAB_TEST_UNREAL_FIXTURES")
	binary := func(name string, substitute byte) string {
		t.Helper()
		if fixtures == "" {
			return "\xc1\x83\x2a\x9e\x00" + strings.Repeat(string(substitute), 4096)
		}
		data, err := os.ReadFile(filepath.Join(fixtures, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	baseline, sourceAsset, targetAsset := binary("DT_MyTable1.uasset", 'A'), binary("DT_UE57.uasset", 'B'), binary("BP_BrushBaker.uasset", 'C')
	browser, web := os.Getenv("VERSIONLAB_TEST_NODE_CONFLICT_BROWSER"), os.Getenv("VERSIONLAB_TEST_NODE_CONFLICT_WEB")
	if root := os.Getenv("VERSIONLAB_TEST_NODE_CONFLICT_ASSETS"); root != "" {
		fixtures = root
		baseline, sourceAsset, targetAsset = binary("ancestor.uasset", 'A'), binary("source.uasset", 'B'), binary("target.uasset", 'C')
	}
	text := "first\n\nsecond\n\nthird\n\nfourth\n\nfifth\n\nlast\n"
	f.commit(work, "map.uasset", baseline)
	f.commit(work, "notes.txt", text)
	ancestor := f.get(work, "main", false).Latest
	f.run(work, "branch", "create", "feature", "--scope", "default")
	f.run(work, "branch", "switch", "feature")
	f.commit(work, "map.uasset", sourceAsset)
	f.commit(work, "notes.txt", "changed first\n"+strings.TrimPrefix(text, "first\n"))
	source := f.get(work, "feature", false)
	f.run(work, "push", source.ID)
	f.run(work, "branch", "switch", "main")
	f.commit(work, "map.uasset", targetAsset)
	f.commit(work, "notes.txt", strings.TrimSuffix(text, "last\n")+"changed last\n")
	target := f.get(work, "main", false)
	id := uuid.NewString()
	if _, err := db.Exec(`INSERT INTO pull_requests
		(id,repository_id,author_id,title,description,state,source_branch,target_branch,created_at,updated_at,
		  source_branch_id,target_branch_id,base_revision,head_revision)
		VALUES (?,?,?,'Conflict check','','open','feature','main',?,?,?,?,?,?)`,
		id, repoID, seed.OwnerID, nowTimestamp(), nowTimestamp(), source.ID, target.ID, target.Latest, source.Latest); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", f.home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(f.home, ".config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(f.home, ".local", "share"))
	mux := http.NewServeMux()
	RegisterWithOptions(mux, db, testUserID, cli, Options{Configuration: testPreviewManager(t, previewplugins.Unreal), Root: f.root, RemoteBaseURL: strings.TrimSuffix(f.remoteURL, "/owner/native-merge")})
	url := "/api/v1/repos/" + repoID + "/pulls/" + id + "/conflicts"
	get := func(want string) pullConflictResult {
		t.Helper()
		rec := request(t, mux, http.MethodGet, url, seed.OwnerID, nil)
		value := decode[pullConflictResult](t, rec)
		if rec.Code != 200 || value.State != want || rec.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatalf("wanted %s from Lore conflict check: %d %s", want, rec.Code, rec.Body)
		}
		return value
	}
	if rec := request(t, mux, http.MethodGet, url, seed.OutsiderID, nil); rec.Code != 404 {
		t.Fatalf("private repository content exposed to outsider: %d %s", rec.Code, rec.Body)
	}
	got := get("conflicting")
	if got.Count != 1 || strings.Join(got.Paths, ",") != "map.uasset" || got.HeadRevision != source.Latest || got.BaseRevision != target.Latest {
		t.Fatalf("expected only the binary conflict, not the unrelated auto-mergeable text: %+v", got)
	}
	if got.AncestorRevision != ancestor || strings.Join(got.GraphPaths, ",") != "map.uasset" {
		t.Fatalf("native conflict does not carry the exact common ancestor and unchanged paths: %+v", got)
	}
	if browser != "" && web != "" {
		workqueue.RegisterManaged(mux, db, testUserID, true)
		mux.Handle("GET /_app/", http.FileServer(http.Dir(web)))
		mux.Handle("GET /unreal-metadata.wasm", http.FileServer(http.Dir(web)))
		mux.Handle("GET /unreal-metadata-worker.js", http.FileServer(http.Dir(web)))
		mux.HandleFunc("GET /api/v1/auth/me", func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(w, 200, map[string]any{"user": map[string]string{"id": seed.OwnerID, "username": "owner", "email": "owner@example.com"}})
		})
		mux.HandleFunc("GET /api/v1/instance", func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(w, 200, map[string]any{"name": "VersionLab", "default_repository_visibility": "private"})
		})
		mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
			http.ServeFile(w, r, filepath.Join(web, "index.html"))
		})
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			r.Header.Set("X-Test-User", seed.OwnerID)
			mux.ServeHTTP(w, r)
		}))
		defer srv.Close()
		cmd := exec.CommandContext(t.Context(), "node", browser, srv.URL, id, ancestor, target.Latest, source.Latest)
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		if err := cmd.Run(); err != nil {
			t.Fatal(err)
		}
	}
	if tip := f.get(work, "main", true); tip.Latest != target.Latest {
		t.Fatalf("conflict preflight moved target: %+v", tip)
	}
	asset, err := os.ReadFile(filepath.Join(work, "map.uasset"))
	if err != nil || string(asset) != targetAsset {
		t.Fatal("conflict preflight modified the working file")
	}
	f.commit(work, "map.uasset", sourceAsset)
	newTarget := f.get(work, "main", false)
	if outdated := get("stale"); outdated.Count != 0 || len(outdated.Paths) != 0 || outdated.AncestorRevision != "" || len(outdated.GraphPaths) != 0 {
		t.Fatalf("old conflict leaked into stale state: %+v", outdated)
	}
	if _, err := db.Exec("UPDATE pull_requests SET base_revision=? WHERE id=?", newTarget.Latest, id); err != nil {
		t.Fatal(err)
	}
	if clean := get("clean"); clean.Count != 0 || len(clean.Paths) != 0 || clean.BaseRevision != newTarget.Latest {
		t.Fatalf("identical binary bytes or clean text reported as conflicting: %+v", clean)
	}
}
