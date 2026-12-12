package repoapi

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-VCS/VersionLab/internal/lore"
)

func TestResolveLastChangesUsesLatestVerifiedTouch(t *testing.T) {
	tip, middle, root := strings.Repeat("a", 64), strings.Repeat("b", 64), strings.Repeat("c", 64)
	rows := []lastChangeCommit{{tip, middle, "Newest", ""}, {middle, root, "Folder change", ""}, {root, strings.Repeat("0", 64), "Initial", ""}}
	pending := []string{"code/a.txt", "code/docs", "code/older.txt"}
	calls := 0
	scan := (&lastChangeCache{}).start(lastChangeKey{revision: tip, path: "code"}, pending, false)
	scan.advance(rows, func(parent, child string) ([]loreEvent, error) {
		calls++
		output := `{"tagName":"revisionDiffFile","data":{"path":"code/a.txt","action":"keep"}}`
		if child == middle {
			output = `{"tagName":"revisionDiffFile","data":{"path":"other/renamed.txt","fromPath":"code/docs/removed.txt","action":"move"}}`
		}
		return parseLoreEvents(output), nil
	})
	got := scan.result()
	if !got.Complete || calls != 2 || len(got.Changes) != 3 || got.Changes[0].Revision != tip ||
		got.Changes[1].Revision != middle || got.Changes[2].Revision != root {
		t.Fatalf("resolved = %+v (%d calls)", got, calls)
	}
	second := (&lastChangeCache{}).start(lastChangeKey{revision: tip, path: "code"}, pending, false)
	second.advance(rows[:2], func(parent, child string) ([]loreEvent, error) {
		if child == middle {
			return nil, fmt.Errorf("off-line fragment unavailable")
		}
		return parseLoreEvents(`{"tagName":"revisionDiffFile","data":{"path":"code/a.txt","action":"keep"}}`), nil
	})
	bounded := second.result()
	if bounded.Cursor == "" || bounded.Complete || len(bounded.Changes) != 1 || bounded.Changes[0].Revision != tip {
		t.Fatalf("inexact result = %+v", bounded)
	}
}

func TestLastChangeHistoryRejectsSkippedFirstParent(t *testing.T) {
	tip, middle, unrelated, zero := strings.Repeat("a", 64), strings.Repeat("b", 64), strings.Repeat("c", 64), strings.Repeat("0", 64)
	history := fmt.Sprintf(`{"tagName":"revisionHistoryEntry","data":{"revision":%q,"parent":[%q,%q]}}
{"tagName":"revisionHistoryEntry","data":{"revision":%q,"parent":[%q,%q]}}`, tip, middle, unrelated, unrelated, zero, zero)
	if _, err := lastChangeHistory(parseLoreEvents(history), tip); err == nil {
		t.Fatal("accepted merge's second parent as continuation of first-parent walk")
	}
}

func TestOfficialRemoteLastChangesUsesNativePinnedHistory(t *testing.T) {
	f := newNativeMergeTrial(t)
	t.Setenv("HOME", f.home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(f.home, ".config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(f.home, ".local", "share"))
	db := newTestDB(t)
	seed := seedBase(t, db)
	cli, err := lore.Open(f.bin)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	RegisterWithOptions(mux, db, testUserID, cli, Options{
		Root: f.root, RemoteBaseURL: strings.TrimSuffix(f.remoteURL, "/owner/native-merge"),
	})
	created := request(t, mux, http.MethodPost, "/api/v1/projects/"+seed.ProjectID+"/repos", seed.OwnerID,
		map[string]string{"slug": "native-merge", "visibility": "private"})
	if created.Code != http.StatusCreated {
		t.Fatalf("create = %d: %s", created.Code, created.Body)
	}
	repo := decode[repositoryResponse](t, created)
	var storage string
	if err := db.QueryRow("SELECT storage_id FROM repositories WHERE id = ?", repo.ID).Scan(&storage); err != nil {
		t.Fatal(err)
	}
	work := filepath.Join(f.root, storage)
	f.commit(work, "untouched.txt", "original")
	initial := f.get(work, "main", false).Latest
	if err := os.Mkdir(filepath.Join(work, "docs"), 0o700); err != nil {
		t.Fatal(err)
	}
	f.commit(work, "docs/nested.txt", "first nested")
	folder := f.get(work, "main", false).Latest
	f.run(work, "branch", "create", "feature", "--scope", "default")
	f.run(work, "branch", "switch", "feature")
	f.commit(work, "docs/nested.txt", "feature changed nested")
	feature := f.get(work, "feature", false)
	f.run(work, "branch", "switch", "main")
	f.commit(work, "latest.txt", "main unrelated file")
	main := f.get(work, "main", false)
	f.run(work, "--cache", "branch", "merge", "start", "--ignore-links", feature.ID, "--message", "Merge feature into main")
	f.run(work, "push")
	merged := f.get(work, "main", false).Latest
	if merged == main.Latest || merged == feature.Latest {
		t.Fatalf("fixture has no first-parent merge: %q", merged)
	}

	// The same pinned root row must still resolve across multiple batches,
	// even after many unrelated commits on the selected branch.
	for i := 0; i < 34; i++ {
		f.commit(work, "frequently-edited.txt", fmt.Sprintf("edit %d", i))
	}
	deep := f.get(work, "main", false).Latest

	base := "/api/v1/repos/" + repo.ID
	read := func(ref, path string) (map[string]lastChangeEntry, int) {
		t.Helper()
		out := make(map[string]lastChangeEntry)
		cursor := ""
		for scans := 1; scans <= 10; scans++ {
			rec := request(t, mux, http.MethodGet, base+"/last-changes?revision="+ref+"&path="+path+
				"&cursor="+cursor+fmt.Sprintf("&offset=%d", len(out)), seed.OwnerID, nil)
			if rec.Code != http.StatusOK {
				t.Fatalf("last changes %s: %d %s", ref, rec.Code, rec.Body)
			}
			result := decode[lastChanges](t, rec)
			if result.Revision != ref {
				t.Fatalf("wrong revision: %+v", result)
			}
			for _, entry := range result.Changes {
				if entry.CommittedAt == "" || entry.Summary == "" {
					t.Fatalf("missing native metadata: %+v", entry)
				}
				if _, seen := out[entry.Path]; seen {
					t.Fatalf("duplicate result across batches: %+v", entry)
				}
				out[entry.Path] = entry
			}
			if result.Complete {
				return out, scans
			}
			if result.Cursor == "" {
				t.Fatalf("incomplete: %+v", result)
			}
			cursor = result.Cursor
		}
		t.Fatalf("scan did not complete")
		return nil, 0
	}
	// Ensure checkout/workspace cache has been refreshed the same way Code loads.
	if tree := request(t, mux, http.MethodGet, base+"/tree", seed.OwnerID, nil); tree.Code != http.StatusOK {
		t.Fatalf("tree: %d %s", tree.Code, tree.Body)
	}
	current, _ := read(merged, "")
	if current["untouched.txt"].Revision != initial || current["docs"].Revision != merged ||
		current["docs"].Summary != "Merge feature into main" || current["latest.txt"].Revision != main.Latest {
		t.Fatalf("merge branch labels: %+v", current)
	}
	pinned, _ := read(main.Latest, "")
	if pinned["docs"].Revision != folder || pinned["untouched.txt"].Revision != initial {
		t.Fatalf("pinned main branch labels: %+v", pinned)
	}
	subtree, _ := read(feature.Latest, "docs")
	if subtree["docs/nested.txt"].Revision != feature.Latest || len(subtree) != 1 {
		t.Fatalf("nested feature view: %+v", subtree)
	}
	older, pages := read(deep, "")
	if older["untouched.txt"].Revision != initial || older["docs"].Revision != merged || pages < 3 {
		t.Fatalf("deep branch scan: %+v after %d pages", older, pages)
	}

	if rec := request(t, mux, http.MethodGet, base+"/last-changes?revision="+merged, seed.OutsiderID, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("cached private last changes leaked: %d %s", rec.Code, rec.Body)
	}
}

func TestLastChangesSupportsMoreThan256Rows(t *testing.T) {
	var nodes []string
	for i := range 300 {
		nodes = append(nodes, fmt.Sprintf(`{"name":"row-%03d","typeData":"addr content","size":1}`, i))
	}
	initial := strings.Repeat("1", 64)
	rows, overflow, err := lastChangeTargets(parseLoreEvents(usageDump(initial, nodes...)), initial, "")
	if err != nil || overflow || len(rows) != 300 {
		t.Fatalf("rows=%d overflow=%v err=%v", len(rows), overflow, err)
	}
	scan := (&lastChangeCache{}).start(lastChangeKey{revision: initial}, rows, overflow)
	scan.advance([]lastChangeCommit{{revision: initial, parent: strings.Repeat("0", 64), summary: "Initial"}}, nil)
	if got := scan.result(); !got.Complete || len(got.Changes) != 300 {
		t.Fatalf("changes=%d complete=%v", len(got.Changes), got.Complete)
	}
}
