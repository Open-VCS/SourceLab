package mirrorbridge

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoreCheckoutMatchesManifestAndRejectsSubstitutions(t *testing.T) {
	for _, tc := range []string{"exact", "missing", "wrong size", "wrong mode", "symlink", "extra"} {
		t.Run(tc, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "file.sh")
			for _, d := range []string{".lore", "docs"} {
				if err := os.Mkdir(filepath.Join(dir, d), 0o700); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(filepath.Join(dir, "docs", "README"), []byte("docs"), 0o600); err != nil {
				t.Fatal(err)
			}
			if tc != "missing" && tc != "symlink" {
				data, mode := "abc", os.FileMode(0o700)
				if tc == "wrong size" {
					data = "too long"
				}
				if tc == "wrong mode" {
					mode = 0o600
				}
				if err := os.WriteFile(path, []byte(data), mode); err != nil {
					t.Fatal(err)
				}
			}
			if tc == "symlink" {
				if err := os.Symlink("docs/README", path); err != nil {
					t.Fatal(err)
				}
			}
			if tc == "extra" {
				if err := os.WriteFile(filepath.Join(dir, "extra"), nil, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			plan := LoreCheckoutPlan{pin: strings.Repeat("a", 64), tree: loreTree{dirs: []string{"docs"}, nodes: []loreNode{
				{Name: "docs/README", Size: 4, TypeData: "addr docs"},
				{Name: "file.sh", Size: 3, Mode: 1, TypeData: "addr script"},
			}}}
			snapshot, err := plan.readFiles(t.Context(), dir)
			if tc != "exact" {
				if err == nil {
					t.Fatal("accepted a checkout that did not match its manifest")
				}
				return
			}
			if err != nil || len(snapshot.Files) != 2 || !snapshot.Files[1].Executable || snapshot.Files[1].DiskPath != path {
				t.Fatalf("unexpected verified checkout: %v", err)
			}
		})
	}
}
