package repoapi

import (
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-VCS/VersionLab/internal/lore"
	"github.com/Open-VCS/VersionLab/internal/store"
	"github.com/Open-VCS/VersionLab/internal/workqueue"
)

func TestReviewAnchorInPinnedPatch(t *testing.T) {
	const patch = "--- a.txt@1\n+++ a.txt@2\n@@ -3,3 +5,4 @@\n before\n-old\n+new\n+another\n after\n@@ -20 +23 @@\n-old end\n+new end\n"
	for _, tc := range []struct {
		name, side string
		start, end int
		want       bool
	}{
		{"base range with deletion and context", "base", 3, 5, true},
		{"head range includes insertion", "head", 5, 8, true},
		{"single line at later hunk", "head", 23, 23, true},
		{"offscreen line", "head", 11, 11, false},
		{"gap between hunks", "head", 8, 23, false},
		{"wrong side for line", "base", 8, 8, false},
		{"invalid side", "other", 5, 5, false},
		{"reversed range", "head", 7, 5, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := reviewAnchor{Path: "a.txt", Side: tc.side, Start: tc.start, End: tc.end}
			if got := a.inPatch(patch); got != tc.want {
				t.Fatalf("anchor valid = %v, want %v", got, tc.want)
			}
		})
	}
	for _, patch := range []string{"Binary files differ", "@@ -1,2 +1,2 @@\n old\n", "@@ -0,0 +1 @@\n+new\n"} {
		if (reviewAnchor{Side: "base", Start: 1, End: 1}).inPatch(patch) {
			t.Fatalf("accepted absent line in %q", patch)
		}
	}
	if !(reviewAnchor{Side: "head", Start: 1, End: 1}).inPatch("@@ -0,0 +1 @@\n+new\n") {
		t.Fatal("did not accept an added file's first line")
	}
}

func TestOfficialLoreReviewAnchorMatchesActualDiff(t *testing.T) {
	f := newNativeMergeTrial(t)
	t.Setenv("HOME", f.home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(f.home, ".config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(f.home, ".local", "share"))
	db := newTestDB(t)
	seed := seedBase(t, db)
	repoID, storage := insertActiveRepository(t, db, seed, "private")
	workspace := filepath.Join(f.root, storage)
	if err := os.Mkdir(workspace, 0700); err != nil {
		t.Fatal(err)
	}
	f.run(workspace, "repository", "create", f.remoteURL)
	f.commit(workspace, "game.txt", "start\nold\nend\n")
	base := f.get(workspace, "main", false).Latest
	f.commit(workspace, "game.txt", "start\nnew\nextra\nend\n")
	head := f.get(workspace, "main", false).Latest
	id, err := os.ReadFile(filepath.Join(workspace, ".lore", "id"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE repositories SET lore_repository_id=?,lore_remote_name='owner/native-merge' WHERE id=?", hex.EncodeToString(id), repoID); err != nil {
		t.Fatal(err)
	}
	cli, err := lore.Open(f.bin)
	if err != nil {
		t.Fatal(err)
	}
	orm, err := store.OpenGORMFromDB(db)
	if err != nil {
		t.Fatal(err)
	}
	server := &Server{orm: orm, lore: &cli, root: f.root, remote: strings.TrimSuffix(f.remoteURL, "/owner/native-merge")}
	if found, err := server.VerifyReviewFile(t.Context(), seed.OwnerID, repoID, base, head, "game.txt"); err != nil || !found {
		t.Fatalf("could not verify a reviewed file against the stock Lore comparison: %v %v", found, err)
	}
	for _, tc := range []struct {
		a     workqueue.ReviewAnchor
		valid bool
	}{
		{workqueue.ReviewAnchor{Path: "game.txt", Side: "head", Start: 2, End: 3}, true},
		{workqueue.ReviewAnchor{Path: "game.txt", Side: "base", Start: 2, End: 2}, true},
		{workqueue.ReviewAnchor{Path: "game.txt", Side: "head", Start: 7, End: 7}, false},
		{workqueue.ReviewAnchor{Path: "missing.txt", Side: "head", Start: 2, End: 2}, false},
	} {
		got, err := server.VerifyReviewAnchor(t.Context(), seed.OwnerID, repoID, base, head, tc.a)
		if err != nil || got != tc.valid {
			t.Fatalf("official Lore anchor %+v: %v (%v), want %v", tc.a, got, err, tc.valid)
		}
	}
}
