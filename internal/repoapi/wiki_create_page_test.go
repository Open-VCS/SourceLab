package repoapi

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWikiPagePathConflict(t *testing.T) {
	page := "Guides/Build/Windows.md"
	for _, tc := range []struct {
		name, path, kind string
		flags            uint32
		conflict         bool
	}{
		{"other page", "Guides/Setup.md", "addr 1", 0, false},
		{"existing directory", "Guides/", "child 1", 0, false},
		{"existing older directory", "Guides/Build/", "child 2", 4, false},
		{"different ancestor case", "guides/Readme.md", "addr 1", 0, true},
		{"different page case", "Guides/Build/WINDOWS.md", "addr 1", 0, true},
		{"same file", page, "addr 1", 0, true},
		{"same path as directory", page + "/", "child 1", 0, true},
		{"descendant belongs to directory", page + "/Nested", "addr 1", 0, true},
		{"file in place of ancestor", "Guides/Build", "addr 1", 0, true},
		{"not a real ancestor directory", "Guides/Build/", "child 2", 1, true},
		{"similar name", "Guides/Built", "addr 1", 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			node := loreDumpNode{Name: tc.path, TypeData: tc.kind, Flags: tc.flags}
			if got := wikiPagePathConflict(node, page); got != tc.conflict {
				t.Fatalf("conflict = %t; want %t for %q", got, tc.conflict, tc.path)
			}
		})
	}
}

func TestWikiDraftCreationIsExclusive(t *testing.T) {
	root := t.TempDir()
	page := "Guides/Build/Windows.md"
	const markdown = "# SourceLab build"
	changed, err := writeWikiDraft(root, page, markdown, true)
	if err != nil || !changed {
		t.Fatalf("cannot create new nested draft: changed=%t, error=%v", changed, err)
	}
	if changed, err := writeWikiDraft(root, page, "# Should not replace the page", true); err == nil || changed {
		t.Fatalf("create replaced existing page: changed=%t, error=%v", changed, err)
	}
	if data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(page))); err != nil || string(data) != markdown {
		t.Fatalf("existing draft changed: %q, %v", data, err)
	}
}
