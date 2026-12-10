package repoapi

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOfficialLoreMultiCommitReplayPublication(t *testing.T) {
	f := newNativeMergeTrial(t)
	seed := filepath.Join(f.root, "seed")
	if err := os.Mkdir(seed, 0o700); err != nil {
		t.Fatal(err)
	}
	f.run(seed, "repository", "create", f.remoteURL)
	f.commit(seed, "base.txt", "base")
	root := f.get(seed, "main", false)
	tip := func(dir string) string {
		t.Helper()
		for _, e := range parseLoreEvents(f.run(dir, "--remote", "branch", "info", root.ID)) {
			if e.TagName != "branchInfo" {
				continue
			}
			var row struct{ ID, LatestRemote string }
			if json.Unmarshal(e.Data, &row) == nil && row.ID == root.ID && fullMergeHash(row.LatestRemote, 64) {
				return row.LatestRemote
			}
		}
		t.Fatal("missing exact remote tip")
		return ""
	}
	prep := func(name, tip, file string) (dir, first, second string) {
		dir = filepath.Join(f.root, name)
		f.run(f.root, "--cache", "clone", "--revision", root.ID+"@"+tip, f.remoteURL, dir)
		if got := f.get(dir, "main", false).Latest; got != tip {
			t.Fatalf("bad branch parent: %s vs %s", got, tip)
		}
		for _, step := range []string{"first", "second"} {
			if err := os.WriteFile(filepath.Join(dir, file+".txt"), []byte(step), 0o600); err != nil {
				t.Fatal(err)
			}
			f.run(dir, "--offline", "stage", file+".txt")
			f.run(dir, "--offline", "commit", "--", "--"+step+" replay")
			if step == "first" {
				first = f.get(dir, "main", false).Latest
			} else {
				second = f.get(dir, "main", false).Latest
			}
		}
		if first == second || first == tip || second == tip {
			t.Fatal("expected two distinct local commits")
		}
		return
	}
	uncontested, first, second := prep("ready", root.Latest, "r1")
	if still := tip(uncontested); still != root.Latest {
		t.Fatal("offline replay changed remote tip")
	}
	f.run(uncontested, "push", root.ID)
	rem := tip(uncontested)
	got := f.run(seed, "--remote", "history", "--revision", root.ID+"@"+rem, "3")
	if rem != second || !strings.Contains(got, first) || !strings.Contains(got, "--first replay") || !strings.Contains(got, "--second replay") {
		t.Fatalf("native multi-commit push lost pins or titles: %s", got)
	}
	raced, raceFirst, raceSecond := prep("raced", rem, "r2")
	writer := f.clone("writer", root.ID)
	f.commit(writer, "writer.txt", "writer advanced the tip")
	written := tip(writer)
	if _, err := f.cli(raced, "push", root.ID); err == nil {
		t.Fatal("stock Lore push accepted a stale multi-commit candidate")
	}
	rem = tip(raced)
	got = f.run(seed, "--remote", "history", "--revision", root.ID+"@"+rem, "4")
	if rem != written || strings.Contains(got, raceFirst) || strings.Contains(got, raceSecond) {
		t.Fatalf("stale native multi-commit push partially published: %s", got)
	}
}
