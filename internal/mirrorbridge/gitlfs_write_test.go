package mirrorbridge

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func lfsCandidateGit(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := InitGitWorkspace(t.Context(), dir); err != nil {
		t.Fatal(err)
	}
	return dir
}

func lfsCandidateRead(t *testing.T, dir, object string) string {
	t.Helper()
	b, err := git(t.Context(), dir, "", 1024, nil, "cat-file", "-p", object)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func fixtureSnapshot(files ...File) Snapshot {
	return Snapshot{VCS: "lore", Revision: strings.Repeat("a", 64), Files: files}
}

func fixtureFile(name, body string) File {
	return File{Path: name, Data: []byte(body)}
}

func TestGitCandidateWithLFSUsesNativeAttributes(t *testing.T) {
	dir := lfsCandidateGit(t)
	source := fixtureSnapshot(
		fixtureFile(".gitattributes", "[attr]large filter=lfs diff=lfs merge=lfs -text\n*.bin large\n"),
		fixtureFile("a.bin", "asset"),
		fixtureFile("empty.bin", ""),
		File{Path: "b.bin", Data: []byte("asset"), Executable: true},
		fixtureFile("nested/.gitattributes", "override.bin -filter\n*.dat filter=lfs\n"),
		fixtureFile("nested/override.bin", "ordinary"),
		fixtureFile("nested/data.dat", "nested data"),
		fixtureFile("nested/normal", "keep"),
		fixtureFile("nested/remove", "delete"),
	)
	prev, uploads, err := GitCandidateWithLFS(t.Context(), dir, "", source)
	if err != nil || !prev.Changed || len(uploads) != 2 {
		t.Fatalf("candidate=%+v upload count=%d err=%v", prev, len(uploads), err)
	}
	asset := fmt.Sprintf("version https://git-lfs.github.com/spec/v1\noid sha256:%x\nsize 5\n", sha256.Sum256([]byte("asset")))
	if got := lfsCandidateRead(t, dir, prev.Revision+":a.bin"); got != asset {
		t.Fatalf("not a canonical LFS pointer: %q", got)
	}
	if got := lfsCandidateRead(t, dir, prev.Revision+":empty.bin"); got != "" {
		t.Fatalf("empty LFS file is not the empty Git blob: %q", got)
	}
	if got := lfsCandidateRead(t, dir, prev.Revision+":b.bin"); got != asset {
		t.Fatalf("duplicate content pointer mismatch: %q", got)
	}
	if got := lfsCandidateRead(t, dir, prev.Revision+":nested/override.bin"); got != "ordinary" {
		t.Fatalf("nested rule override ignored: %q", got)
	}
	if got := lfsCandidateRead(t, dir, prev.Revision+":nested/data.dat"); !strings.Contains(got, "size 11\n") {
		t.Fatalf("nested LFS rule ignored: %q", got)
	}
	list, err := git(t.Context(), dir, "", 256, nil, "ls-tree", prev.Revision, "b.bin")
	if err != nil || !strings.HasPrefix(string(list), "100755 blob ") {
		t.Fatalf("executable bit lost: %q, %v", list, err)
	}
	if reps, second, err := GitCandidateWithLFS(t.Context(), dir, prev.Revision, source); err != nil || reps.Changed || len(second) != 0 {
		t.Fatalf("duplicate candidate made: %+v, uploads %d: %v", reps, len(second), err)
	}
	source.Files = source.Files[:len(source.Files)-1] // remove a previously synced file
	next, _, err := GitCandidateWithLFS(t.Context(), dir, prev.Revision, source)
	if err != nil || !next.Changed || next.Digest == prev.Digest {
		t.Fatalf("deletion did not change the candidate: %+v, %v", next, err)
	}
	if _, err := git(t.Context(), dir, "", 128, nil, "cat-file", "-e", next.Revision+":nested/remove"); err == nil {
		t.Fatal("deleted file still exists")
	}
	// The writer never creates or advances a branch by itself.
	refs, err := git(t.Context(), dir, "", 128, nil, "for-each-ref")
	if err != nil || len(refs) != 0 {
		t.Fatalf("candidate unexpectedly writes refs: %s (%v)", refs, err)
	}
}

func TestGitCandidateWithLFSDoesNotSilentlyDropDestinationTracking(t *testing.T) {
	dir := lfsCandidateGit(t)
	before, _, err := GitCandidateWithLFS(t.Context(), dir, "", fixtureSnapshot(
		fixtureFile(".gitattributes", "*.bin filter=lfs\n"), fixtureFile("tracked.bin", "before"),
	))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := GitCandidateWithLFS(t.Context(), dir, before.Revision, fixtureSnapshot(fixtureFile("tracked.bin", "after"))); err != ErrLFSTrackingRemoved {
		t.Fatalf("downgrade returned %v", err)
	}
	// It is safe to delete a policy when no previously tracked path will
	// end up as an ordinary blob.
	if _, _, err := GitCandidateWithLFS(t.Context(), dir, before.Revision, fixtureSnapshot(fixtureFile("ordinary.txt", "after"))); err != nil {
		t.Fatal(err)
	}
}

func TestGitCandidateWithLFSStreamsDiskFilePastOldLimit(t *testing.T) {
	dir := lfsCandidateGit(t)
	p := filepath.Join(dir, "asset-on-spool")
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	block := bytes.Repeat([]byte("VersionLab streaming fixture\n"), 4096)
	h := sha256.New()
	var size int64
	for size <= 65<<20 {
		n, err := io.MultiWriter(f, h).Write(block)
		if err != nil {
			f.Close()
			t.Fatal(err)
		}
		size += int64(n)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	candidate, uploads, err := GitCandidateWithLFS(t.Context(), dir, "", fixtureSnapshot(
		fixtureFile(".gitattributes", "*.bin filter=lfs\n"),
		File{Path: "large.bin", DiskPath: p, Size: size},
	))
	if err != nil || !candidate.Changed || len(uploads) != 1 {
		t.Fatalf("unexpected large LFS candidate: %+v len=%d err=%v", candidate, len(uploads), err)
	}
	if uploads[0].Pointer.OID != fmt.Sprintf("%x", h.Sum(nil)) || uploads[0].Pointer.Size != size ||
		uploads[0].File.DiskPath != p || uploads[0].File.Data != nil {
		t.Fatal("large upload was not a verified disk-backed stream")
	}
	if !strings.Contains(lfsCandidateRead(t, dir, candidate.Revision+":large.bin"), fmt.Sprintf("size %d\n", size)) {
		t.Fatal("large pointer records wrong size")
	}
}

func TestGitCandidateWithLFSDoesNotReadUnapprovedLocalAttributes(t *testing.T) {
	dir := lfsCandidateGit(t)
	if err := os.MkdirAll(filepath.Join(dir, "info"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "info", "attributes"), []byte("*.txt filter=lfs\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if candidate, _, err := GitCandidateWithLFS(ctx, dir, "", fixtureSnapshot(fixtureFile("ordinary.txt", "safe"))); err == nil || candidate.Changed {
		t.Fatal("Git candidate accepted mutable workspace-local attributes")
	}
}
