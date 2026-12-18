package repoapi

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMirrorConflictEditorTextRoundTrip(t *testing.T) {
	root := t.TempDir()
	const file = "notes.md"
	if err := os.WriteFile(filepath.Join(root, file), []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	handle, err := os.OpenRoot(root)
	if err != nil {
		t.Fatal(err)
	}
	defer handle.Close()
	for _, good := range []string{"", "résolution\r\n", strings.Repeat("a", maxEditorBytes)} {
		if err := writeResolvedText(handle, file, good); err != nil {
			t.Fatal(err)
		}
		content, err := os.ReadFile(filepath.Join(root, file))
		if err != nil || string(content) != good {
			t.Fatal("resolution changed")
		}
	}
	for _, bad := range []string{string([]byte{0xff}), "raw\x00content", "terminal\x1b", strings.Repeat("a", maxEditorBytes+1)} {
		if err := writeResolvedText(handle, file, bad); err == nil {
			t.Fatal("accepted unsupported file")
		}
	}
	stat, err := handle.Stat(file)
	if err != nil || stat.Mode().Perm() != 0600 {
		t.Fatal("changed private file mode")
	}
}
func TestMirrorConflictEditorRequiresOriginalSourceAsFirstParent(t *testing.T) {
	source, target, candidate := strings.Repeat("a", 64), strings.Repeat("b", 64), strings.Repeat("c", 64)
	p := mergePullRecord{SourceBranchID: strings.Repeat("d", 32), BaseRevision: target, HeadRevision: source}
	const repo = "fixture"
	for _, c := range []struct{ first, second, branch, want string }{
		{source, target, p.SourceBranchID, candidate},
		{target, source, p.SourceBranchID, ""},
		{source, "", p.SourceBranchID, ""},
		{source, target, "wrong-branch", ""},
	} {
		data, err := json.Marshal(map[string]string{"repository": repo, "branch": c.branch, "revision": candidate, "parent": c.first, "parentOther": c.second})
		if err != nil {
			t.Fatal(err)
		}
		row := loreEvent{TagName: "revisionCommitRevision", Data: data}
		if got := editorCandidate([]loreEvent{row}, repo, p); got != c.want {
			t.Fatalf("candidate = %q, want %q", got, c.want)
		}
		if editorCandidate([]loreEvent{row, row}, repo, p) != "" {
			t.Fatal("accepted ambiguous commit result")
		}
	}
}
