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

func TestMirrorConflictEditorAcceptsOnlyBoundNativeFilePatch(t *testing.T) {
	const repo = "pinned-repository"
	const path = "conflict.txt"
	pull := mergePullRecord{SourceBranchID: "source", TargetBranchID: "target", HeadRevision: "head", BaseRevision: "tip"}
	event := func(tag string, data map[string]any) loreEvent {
		raw, err := json.Marshal(data)
		if err != nil {
			t.Fatal(err)
		}
		return loreEvent{TagName: tag, Data: raw}
	}
	pin := func(branch, rev string) loreEvent {
		return event("revisionResolve", map[string]any{"repository": repo, "branch": branch, "revision": rev, "target": "signature", "remote": 1})
	}
	patch := func(path string) loreEvent {
		return event("fileDiff", map[string]any{"path": path, "action": "keep", "patch": "patch"})
	}
	done := event("complete", map[string]any{"status": 0})
	src, dst := pin("source", "head"), pin("target", "tip")
	for _, tc := range []struct {
		name   string
		events []loreEvent
		want   bool
	}{
		{"exact", []loreEvent{src, dst, patch(path), done}, true},
		{"reversed", []loreEvent{dst, src, patch(path), done}, false},
		{"stale pin", []loreEvent{src, pin("target", "old"), patch(path), done}, false},
		{"cross-file", []loreEvent{src, dst, patch("elsewhere.txt"), done}, false},
		{"duplicate patch", []loreEvent{src, dst, patch(path), patch(path), done}, false},
		{"incomplete", []loreEvent{src, dst, patch(path)}, false},
		{"error completion", []loreEvent{src, dst, patch(path), event("complete", map[string]any{"status": 3})}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := boundEditorPatch(tc.events, pull, repo, path)
			if ok != tc.want || (ok && got != "patch") {
				t.Fatalf("patch %q ok=%v", got, ok)
			}
		})
	}
}
