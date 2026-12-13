package mirrorbridge

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestLocalStockGitLoreRoundTrip(t *testing.T) {
	exe := os.Getenv("SOURCELAB_TEST_LORE")
	if exe == "" {
		t.Skip("set SOURCELAB_TEST_LORE to official Lore v0.15.0")
	}
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git unavailable")
	}
	ctx := context.Background()
	root := t.TempDir()
	home := filepath.Join(root, "home")
	sourceGit := filepath.Join(root, "source-git")
	loreDir := filepath.Join(root, "lore")
	destinationGit := filepath.Join(root, "destination-git")
	for _, dir := range []string{home, sourceGit, loreDir, destinationGit} {
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, "data"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))
	localgit := func(dir string, args ...string) string {
		t.Helper()
		out, err := git(ctx, dir, "", maxMetadata, nil, args...)
		if err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
		return strings.TrimSpace(string(out))
	}
	localgit(sourceGit, "init", "-q")
	localgit(destinationGit, "init", "-q")
	if _, err := lore(ctx, exe, loreDir, "repository", "create", "bridge-test"); err != nil {
		t.Fatal(err)
	}
	write := func(file string, data []byte, mode os.FileMode) {
		t.Helper()
		p := filepath.Join(sourceGit, file)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, data, mode); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(p, mode); err != nil {
			t.Fatal(err)
		}
	}
	write("the-bin", []byte{0, 255, 12, 13, 10, 128}, 0o644)
	write("tools/run.sh", []byte("echo stock\n"), 0o755)
	write("obsolete/path", []byte("delete me\n"), 0o644)
	write("-dash", []byte("literal name\n"), 0o644)
	write("empty", nil, 0o644)
	write("CaseFolder/ReadMe.md", []byte("same body\n"), 0o644)
	write(".loreignore", []byte("excluded/\n"), 0o644)
	write("excluded/already-tracked-in-git.txt", []byte("Git deliberately tracks this file\n"), 0o644)
	localgit(sourceGit, "add", "--all")
	localgit(sourceGit, "commit", "-qm", "First source")
	first := localgit(sourceGit, "rev-parse", "HEAD")
	assertEqual := func(s Snapshot, digest string) {
		t.Helper()
		actual, err := s.Digest()
		if err != nil || actual != digest {
			t.Fatalf("digest mismatch %s %s %v", actual, digest, err)
		}
	}
	var priorLore, priorGit string
	for i := range 2 {
		if i == 1 {
			if err := os.RemoveAll(filepath.Join(sourceGit, "CaseFolder")); err != nil {
				t.Fatal(err)
			}
			write("casefolder/readme.md", []byte("same body\n"), 0o644)
			if err := os.Remove(filepath.Join(sourceGit, "excluded/already-tracked-in-git.txt")); err != nil {
				t.Fatal(err)
			}
			write("excluded/still-tracked-in-git.txt", []byte("A new tracked replacement\n"), 0o644)
			write("the-bin", []byte{0, 255, 92, 13, 10, 128}, 0o644)
			write("tools/run.sh", []byte("echo stock\n"), 0o644)
			if err := os.RemoveAll(filepath.Join(sourceGit, "obsolete")); err != nil {
				t.Fatal(err)
			}
			write("obsolete", []byte("directory became file throughout both directions"), 0o644)
			localgit(sourceGit, "add", "--all")
			localgit(sourceGit, "commit", "-qm", "Second source")
		}
		rev := localgit(sourceGit, "rev-parse", "HEAD")
		s, err := GitSnapshot(ctx, sourceGit, rev)
		if err != nil {
			t.Fatal(err)
		}
		lc, err := LoreCandidate(ctx, exe, loreDir, priorLore, s)
		if err != nil || !lc.Changed {
			t.Fatalf("lore candidate %d: %+v %v", i, lc, err)
		}
		loreEvents, err := lore(ctx, exe, loreDir, "history", "1")
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, e := range loreEvents {
			if strings.Contains(string(e.Data), "SourceLab-Mirror-Source: git:"+rev) {
				found = true
			}
		}
		if !found {
			t.Fatal("source mapping absent from Lore commit metadata")
		}
		ls, err := LoreSnapshot(ctx, exe, loreDir, lc.Revision)
		if err != nil {
			t.Fatal(err)
		}
		assertEqual(s, lc.Digest)
		assertEqual(ls, lc.Digest)
		gc, err := GitCandidate(ctx, destinationGit, priorGit, ls)
		if err != nil || !gc.Changed {
			t.Fatalf("git candidate %d: %+v %v", i, gc, err)
		}
		if text := localgit(destinationGit, "show", "-s", "--format=%B", gc.Revision); !strings.Contains(text, "SourceLab-Mirror-Source: lore:"+lc.Revision) {
			t.Fatalf("Git source mapping missing: %q", text)
		}
		if i == 1 && localgit(destinationGit, "rev-parse", gc.Revision+"^") != priorGit {
			t.Fatal("Git candidate did not preserve parent")
		}
		got, err := GitSnapshot(ctx, destinationGit, gc.Revision)
		if err != nil {
			t.Fatal(err)
		}
		assertEqual(got, lc.Digest)
		same, err := LoreCandidate(ctx, exe, loreDir, lc.Revision, s)
		if err != nil || same.Changed || same.Revision != lc.Revision {
			t.Fatalf("Lore repeat: %+v %v", same, err)
		}
		same, err = GitCandidate(ctx, destinationGit, gc.Revision, ls)
		if err != nil || same.Changed || same.Revision != gc.Revision {
			t.Fatalf("Git repeat: %+v %v", same, err)
		}
		priorLore, priorGit = lc.Revision, gc.Revision
	}
	stale, err := GitSnapshot(ctx, sourceGit, first)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := LoreCandidate(ctx, exe, loreDir, "", stale); err == nil {
		t.Fatal("allowed wrong expected parent")
	}
	if err := os.WriteFile(filepath.Join(loreDir, "untracked"), []byte("not ours"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoreCandidate(ctx, exe, loreDir, priorLore, stale); !errors.Is(err, ErrLoreCandidatePinned) {
		t.Fatalf("expected pinned checkout failure for dirty destination, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(loreDir, "untracked")); err != nil {
		t.Fatal("dirty target file was removed")
	}
	if out := localgit(destinationGit, "for-each-ref", "--format=%(refname)"); out != "" {
		t.Fatalf("Git object preparation moved a ref: %q", out)
	}
}

func TestMirrorRejectsNonportableOrReservedPaths(t *testing.T) {
	for _, paths := range [][]string{{".git/config"}, {"nested/.LoRe/data"}, {"../escape"}, {"dir/file", "DIR/other"}, {"dir/a", "dir/A"}, {"file", "file/child"}, {"c:/file"}, {"prefix/GIT~1"}, {"nul.txt"}, {"trim."}, {"unicode/e\u0301", "unicode/é"}} {
		var s Snapshot
		for _, p := range paths {
			s.Files = append(s.Files, File{Path: p})
		}
		if _, err := s.Digest(); err == nil {
			t.Fatalf("accepted unsafe or unrepresentable paths %q", paths)
		}
	}
}

func TestMirrorGitObjectsRejectLinksAndLFS(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git unavailable")
	}
	ctx := context.Background()
	for _, kind := range []string{"link", "lfs"} {
		t.Run(kind, func(t *testing.T) {
			dir := t.TempDir()
			g := func(args ...string) string {
				t.Helper()
				b, err := git(ctx, dir, "", maxMetadata, nil, args...)
				if err != nil {
					t.Fatalf("%v: %v", args, err)
				}
				return strings.TrimSpace(string(b))
			}
			g("init", "-q")
			if kind == "link" {
				if err := os.Symlink("nonexistent", filepath.Join(dir, "file")); err != nil {
					t.Fatal(err)
				}
			} else {
				data := "version https://git-lfs.github.com/spec/v1\noid sha256:" + strings.Repeat("a", 64) + "\nsize 1234\n"
				if err := os.WriteFile(filepath.Join(dir, "file"), []byte(data), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			g("add", "--all")
			g("commit", "-qm", "Fixture")
			if _, err := GitSnapshot(ctx, dir, g("rev-parse", "HEAD")); err == nil {
				t.Fatal("unsupported object was accepted")
			}
		})
	}
}
