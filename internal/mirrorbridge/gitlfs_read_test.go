package mirrorbridge

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const pointerVersion = "version https://git-lfs.github.com/spec/v1\n"

func fixturePointer(payload []byte) (LFSPointer, string) {
	p := LFSPointer{OID: fmt.Sprintf("%x", sha256.Sum256(payload)), Size: int64(len(payload))}
	return p, fmt.Sprintf("%soid sha256:%s\nsize %d\n", pointerVersion, p.OID, p.Size)
}

func TestParseLFSPointer(t *testing.T) {
	p, encoded := fixturePointer([]byte{0x00, 0xff, 0x0a})
	for _, version := range []string{"https://git-lfs.github.com/spec/v1", "https://hawser.github.com/spec/v1", "http://git-media.io/v/2"} {
		if got, isPointer, err := ParseLFSPointer([]byte(strings.Replace(encoded, "https://git-lfs.github.com/spec/v1", version, 1))); got != p || !isPointer || err != nil {
			t.Fatalf("valid pointer version %s: %+v %t %v", version, got, isPointer, err)
		}
	}
	for _, malformed := range []string{
		strings.TrimSuffix(encoded, "\n"),
		"\n" + encoded,
		strings.ReplaceAll(encoded, "\n", "\r\n"),
		strings.Replace(encoded, "/spec/v1", "/spec/v4", 1),
		strings.Replace(encoded, p.OID, strings.ToUpper(p.OID), 1),
		strings.Replace(encoded, p.OID, strings.Repeat("z", 64), 1),
		strings.Replace(encoded, "sha256:", "sha1:", 1),
		strings.Replace(encoded, "size 3", "size -3", 1),
		strings.Replace(encoded, "size 3", "size 03", 1),
		strings.Replace(encoded, "size 3", "size 9223372036854775808", 1),
		strings.Replace(encoded, pointerVersion, pointerVersion+"ext-0-custom sha256:"+p.OID+"\n", 1),
		encoded + strings.Repeat("x", 1024),
	} {
		if _, isPointer, err := ParseLFSPointer([]byte(malformed)); !isPointer || !errors.Is(err, ErrLFSPointer) {
			t.Fatalf("malformed pointer was not recognized: %q (%v)", malformed, err)
		}
	}
	for _, plain := range [][]byte{nil, {0x00, 0xff}, []byte("version 1\n"), []byte("not a pointer\n" + encoded)} {
		if _, isPointer, err := ParseLFSPointer(plain); isPointer || err != nil {
			t.Fatalf("ordinary file is not a pointer: %q", plain)
		}
	}
}

func gitLFSCommit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := git(t.Context(), dir, "", 1024, nil, args...)
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return strings.TrimSpace(string(out))
}

func fixtureGitLFS(t *testing.T, files map[string]string) (dir, revision, scratch string) {
	t.Helper()
	dir, scratch = t.TempDir(), t.TempDir()
	if err := os.Chmod(scratch, 0o700); err != nil {
		t.Fatal(err)
	}
	gitLFSCommit(t, dir, "init", "-q")
	for name, data := range files {
		mode := os.FileMode(0o644)
		if strings.HasSuffix(name, ".exe") {
			mode = 0o755
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), mode); err != nil {
			t.Fatal(err)
		}
	}
	gitLFSCommit(t, dir, "add", "--all")
	gitLFSCommit(t, dir, "commit", "-q", "-m", "fixture")
	return dir, gitLFSCommit(t, dir, "rev-parse", "HEAD"), scratch
}

func TestGitSnapshotHydratesActualGitBlobsAndPreservesExecutability(t *testing.T) {
	payload := []byte{0, 1, 7, 0xff}
	p, encoded := fixturePointer(payload)
	alias := strings.Replace(encoded, "git-lfs.github.com", "hawser.github.com", 1)
	dir, revision, scratch := fixtureGitLFS(t, map[string]string{"build.exe": encoded, "same.asset": alias, "plain": "hello", "empty": ""})
	calls := 0
	snap, err := GitSnapshotWithLFS(t.Context(), dir, revision, scratch, func(_ context.Context, got LFSPointer, w io.Writer) error {
		calls++
		if p != got {
			t.Fatal("downloader did not receive the pinned pointer")
		}
		_, err := w.Write(payload)
		return err
	})
	if err != nil || calls != 1 || snap.Revision != revision || len(snap.Files) != 4 {
		t.Fatalf("hydrate: files=%d calls=%d err=%v", len(snap.Files), calls, err)
	}
	want := map[string][]byte{"build.exe": payload, "same.asset": payload, "plain": []byte("hello"), "empty": nil}
	expected := Snapshot{}
	for _, f := range snap.Files {
		if f.Data != nil || !strings.HasPrefix(f.DiskPath, scratch+string(filepath.Separator)) || f.Executable != (f.Path == "build.exe") {
			t.Fatalf("file metadata missing or not spooled: %+v", f)
		}
		got, err := os.ReadFile(f.DiskPath)
		if err != nil || !bytes.Equal(got, want[f.Path]) || f.Size != int64(len(got)) {
			t.Fatalf("content not hydrated: %s %v", f.Path, err)
		}
		expected.Files = append(expected.Files, File{Path: f.Path, Executable: f.Executable, Data: want[f.Path]})
	}
	actualDigest, err := snap.Digest()
	expectedDigest, _ := expected.Digest()
	if err != nil || actualDigest != expectedDigest {
		t.Fatalf("digest did not use hydrated bytes: %v", err)
	}
	if _, err := GitSnapshot(t.Context(), dir, revision); err == nil {
		t.Fatal("legacy non-hydrating Git API exposed pointer bytes")
	}
}

func TestGitSnapshotRejectsUnverifiedLFSAndCleansSpool(t *testing.T) {
	payload := []byte{0x11, 0x22, 0x33}
	_, encoded := fixturePointer(payload)
	dir, revision, scratch := fixtureGitLFS(t, map[string]string{"file.asset": encoded})
	for name, data := range map[string][]byte{"short": payload[:2], "false size": append(bytes.Clone(payload), 1), "wrong hash": {0, 0, 0}} {
		t.Run(name, func(t *testing.T) {
			s, err := GitSnapshotWithLFS(t.Context(), dir, revision, scratch, func(_ context.Context, _ LFSPointer, w io.Writer) error {
				_, _ = w.Write(data) // Oversize must fail even if the downloader ignores Write's error.
				return nil
			})
			leftovers, _ := os.ReadDir(scratch)
			if len(s.Files) > 0 || !errors.Is(err, ErrLFSMismatch) || len(leftovers) != 0 {
				t.Fatalf("unverified data leaked: files=%d workspace=%d err=%v", len(s.Files), len(leftovers), err)
			}
		})
	}
	dir, revision, scratch = fixtureGitLFS(t, map[string]string{"file.asset": encoded + "ext-0-custom unsupported\n"})
	if _, err := GitSnapshotWithLFS(t.Context(), dir, revision, scratch, func(context.Context, LFSPointer, io.Writer) error {
		t.Fatal("malformed LFS pointer reached downloader")
		return nil
	}); !errors.Is(err, ErrLFSPointer) {
		t.Fatalf("ignored malformed pointer: %v", err)
	}
}

func TestGitSnapshotExceedsFormerByteAndFileCaps(t *testing.T) {
	dir, _, scratch := fixtureGitLFS(t, map[string]string{"base": "seed"})
	// Use Git object plumbing on a sparse file to avoid allocating the former
	// byte limit in the test itself.
	local := filepath.Join(dir, "big")
	f, err := os.Create(local)
	if err != nil {
		t.Fatal(err)
	}
	const size = 66 << 20
	err = f.Truncate(size)
	closeErr := f.Close()
	if err != nil || closeErr != nil {
		t.Fatalf("fixture sparse file: %v %v", err, closeErr)
	}
	big := gitLFSCommit(t, dir, "hash-object", "-w", "--", "big")
	little := gitLFSCommit(t, dir, "hash-object", "--", "base")
	var entries strings.Builder
	fmt.Fprintf(&entries, "100644 blob %s\tbig\n", big)
	const fileCount = 4120
	for n := range fileCount - 1 {
		fmt.Fprintf(&entries, "100644 blob %s\tfile-%04d\n", little, n)
	}
	tree, err := git(t.Context(), dir, "", 128, strings.NewReader(entries.String()), "mktree")
	if err != nil {
		t.Fatal(err)
	}
	revision := gitLFSCommit(t, dir, "commit-tree", strings.TrimSpace(string(tree)), "-m", "big tree")
	s, err := GitSnapshotWithLFS(t.Context(), dir, revision, scratch, nil)
	if err != nil || len(s.Files) != fileCount || s.Files[0].Size != size {
		t.Fatalf("former limits still applied: files=%d err=%v", len(s.Files), err)
	}
	if st, err := os.Stat(s.Files[0].DiskPath); err != nil || st.Size() != size {
		t.Fatalf("large file was not fully streamed: %v", err)
	}
}
