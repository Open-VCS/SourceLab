package repoapi

import (
	"encoding/hex"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-VCS/VersionLab/internal/lore"
	"github.com/Open-VCS/VersionLab/internal/store"
	"github.com/google/uuid"
)

func TestCommitDetailsRejectForeignOrUnverifiedParents(t *testing.T) {
	repo, pin, first, second := strings.Repeat("1", 32), strings.Repeat("a", 64), strings.Repeat("b", 64), strings.Repeat("c", 64)
	verify := func(id, revision, parents, terminal string) bool {
		events := parseLoreEvents(`{"tagName":"revisionInfo","data":{"repository":"` + id + `","revision":"` + revision + `","parent":` + parents + `}}` + "\n" + terminal)
		_, ok := parseCommitDetail(events, repo, pin)
		return ok
	}
	parents := `["` + first + `","` + second + `"]`
	complete := `{"tagName":"complete","data":{"status":0}}`
	if !verify(repo, pin, parents, complete) || verify(second[:32], pin, parents, complete) ||
		verify(repo, first, parents, complete) || verify(repo, pin, parents, "") ||
		verify(repo, pin, `["`+emptyCommitParent+`","`+second+`"]`, complete) ||
		verify(repo, pin, `["`+pin+`","`+second+`"]`, complete) {
		t.Fatal("commit pinned metadata admission accepted wrong data or rejected valid parents")
	}
}

func TestOfficialCommitDetailsRootOrdinaryAndMerge(t *testing.T) {
	f := newNativeMergeTrial(t)
	db, err := store.Open(t.Context(), "sqlite:"+filepath.Join(t.TempDir(), "commit.db"))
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
	id, storage := uuid.NewString(), uuid.NewString()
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
		id, seed.ProjectID, storage, seed.OwnerID, hex.EncodeToString(identity), nowTimestamp()); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(work, "folder"), 0o700); err != nil {
		t.Fatal(err)
	}
	f.commit(work, "folder/root.txt", "root content\n")
	main := f.get(work, "main", false)
	f.run(work, "branch", "create", "feature", "--scope", "default")
	f.run(work, "branch", "switch", "feature")
	f.commit(work, "feature.txt", "feature content\n")
	feature := f.get(work, "feature", false)
	f.run(work, "branch", "switch", "main")
	f.commit(work, "main.txt", "main content\n")
	first := f.get(work, "main", false)
	f.run(work, "--cache", "branch", "merge", "start", "--ignore-links", feature.ID, "--message", "merge feature")
	f.run(work, "push")
	merged := f.get(work, "main", false)
	f.commit(work, "later.txt", "do not include this later commit\n")

	t.Setenv("HOME", f.home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(f.home, ".config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(f.home, ".local", "share"))
	mux := http.NewServeMux()
	RegisterWithOptions(mux, db, testUserID, cli, Options{Root: f.root, RemoteBaseURL: strings.TrimSuffix(f.remoteURL, "/owner/native-merge")})
	path := "/api/v1/repos/" + id + "/commit-details?revision="
	get := func(pin, extra string) commitChanges {
		t.Helper()
		rec := request(t, mux, http.MethodGet, path+pin+extra, seed.OwnerID, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("%s %d: %s", pin, rec.Code, rec.Body.String())
		}
		result := decode[commitChanges](t, rec)
		if result.Revision != pin || result.ChangeError != "" || rec.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatalf("wrong revision or unavailable change: %+v (%s)", result, rec.Body.String())
		}
		return result
	}
	root := get(main.Latest, "")
	if root.SelectedParent != 0 || len(root.Parents) != 0 || root.InitialFiles == nil || strings.Join(*root.InitialFiles, ",") != "folder/root.txt" {
		t.Fatalf("wrong root: %+v", root)
	}
	ordinary := get(first.Latest, "")
	defaultMerge := get(merged.Latest, "")
	otherMerge := get(merged.Latest, "&parent=2")
	for _, item := range []struct {
		result           commitChanges
		parent           int
		base, path, line string
	}{
		{ordinary, 1, main.Latest, "main.txt", "+main content"},
		{defaultMerge, 1, first.Latest, "feature.txt", "+feature content"},
		{otherMerge, 2, feature.Latest, "main.txt", "+main content"},
	} {
		diff := item.result.Comparison
		if item.result.SelectedParent != item.parent || diff == nil || diff.Base != item.base || len(diff.Files) != 1 ||
			diff.Files[0].Path != item.path || !strings.Contains(diff.Files[0].Patch, item.line) ||
			diff.Additions != 1 || diff.Deletions != 0 {
			t.Fatalf("wrong pinned comparison for %s: %+v %+v", item.path, item.result, diff)
		}
	}
	for _, check := range []struct {
		actor, pin, extra string
		status            int
	}{
		{"", merged.Latest, "", 404},
		{seed.OwnerID, merged.Latest[:12], "", 422},
		{seed.OwnerID, strings.Repeat("d", 64), "", 404},
		{seed.OwnerID, main.Latest, "&parent=2", 422},
	} {
		rec := request(t, mux, http.MethodGet, path+check.pin+check.extra, check.actor, "")
		if rec.Code != check.status {
			t.Fatalf("commit detail should return %d, got %d: %s", check.status, rec.Code, rec.Body.String())
		}
	}
}
