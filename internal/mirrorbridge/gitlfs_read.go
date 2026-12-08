package mirrorbridge

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// LFSPointer identifies the unencoded file content, not the Git blob
// representing its pointer.
type LFSPointer struct {
	OID  string
	Size int64
}

const lfsPointerCutoff = 1024 // Git LFS pointer specification, not an asset limit.

var (
	ErrGitTreeUnsupported = errors.New("Git tree contains an unsupported object or mode, such as a symlink or submodule")
	ErrLFSPointer         = errors.New("invalid or unsupported Git LFS pointer")
	ErrLFSMismatch        = errors.New("Git LFS object does not match the pointer size and SHA-256")
	errGitTree            = errors.New("invalid or incomplete Git snapshot tree")
	errGitBlob            = errors.New("invalid or incomplete Git snapshot blob")
	errGitSpool           = errors.New("unable to spool the Git snapshot in the private mirror workspace")
)

// ParseLFSPointer accepts the canonical v1 format and the version aliases
// recognized by stock Git LFS. Extensions aren't silently ignored because
// their transformations can change the expected checkout bytes. The bool
// remains true for recognized but invalid LFS data.
func ParseLFSPointer(data []byte) (LFSPointer, bool, error) {
	var p LFSPointer
	first, _, _ := bytes.Cut(bytes.TrimLeft(data, " \t\r\n"), []byte{'\n'})
	firstFields := bytes.Fields(first)
	if len(firstFields) < 2 || !bytes.Equal(firstFields[0], []byte("version")) {
		return p, false, nil
	}
	version := string(firstFields[1])
	switch {
	case strings.HasPrefix(version, "https://git-lfs.github.com/spec/"),
		strings.HasPrefix(version, "https://hawser.github.com/spec/"),
		strings.HasPrefix(version, "http://git-media.io/v/"):
	default:
		return p, false, nil
	}
	if version != "https://git-lfs.github.com/spec/v1" && version != "https://hawser.github.com/spec/v1" && version != "http://git-media.io/v/2" {
		return p, true, ErrLFSPointer
	}
	if len(data) >= lfsPointerCutoff || string(first) != "version "+version || !bytes.HasPrefix(data, first) {
		return p, true, ErrLFSPointer
	}
	lines := strings.Split(string(data), "\n")
	if len(lines) != 4 || lines[3] != "" {
		return p, true, ErrLFSPointer
	}
	oid, ok := strings.CutPrefix(lines[1], "oid sha256:")
	if !ok || len(oid) != 64 || oid != strings.ToLower(oid) {
		return p, true, ErrLFSPointer
	}
	if _, err := hex.DecodeString(oid); err != nil {
		return p, true, ErrLFSPointer
	}
	size, ok := strings.CutPrefix(lines[2], "size ")
	n, err := strconv.ParseInt(size, 10, 64)
	if !ok || err != nil || n < 0 || strconv.FormatInt(n, 10) != size {
		return p, true, ErrLFSPointer
	}
	return LFSPointer{oid, n}, true, nil
}

type gitNode struct {
	name, oid  string
	executable bool
}

type spooledBlob struct {
	path string
	size int64
}

// GitSnapshotWithLFS streams a pinned Git tree to disk, hydrating verified
// LFS assets without running filters, hooks, or code from the repository.
// scratch must be an absolute, private directory controlled by the caller.
// On success the spool belongs to scratch and lives until its owner removes
// it; on failure the incomplete spool is removed. No size or count quota is
// imposed here: the caller owns the context and quota-backed workspace.
func GitSnapshotWithLFS(ctx context.Context, dir, revision, scratch string, download func(context.Context, LFSPointer, io.Writer) error) (Snapshot, error) {
	if !validRevision(revision, 40, 64) {
		return Snapshot{}, errors.New("Git snapshot requires a full commit hash")
	}
	actual, err := git(ctx, dir, "", 128, nil, "rev-parse", "--verify", revision+"^{commit}")
	if err != nil || strings.TrimSpace(string(actual)) != revision {
		return Snapshot{}, errors.New("Git source is not the pinned commit")
	}
	nodes, err := diskGitTree(ctx, dir, revision)
	if err != nil {
		return Snapshot{}, err
	}
	info, err := os.Lstat(scratch)
	if err != nil || !filepath.IsAbs(scratch) || !info.IsDir() || info.Mode().Perm()&0o077 != 0 {
		return Snapshot{}, errGitSpool
	}
	spool, err := os.MkdirTemp(scratch, "git-snapshot-")
	if err != nil {
		return Snapshot{}, errGitSpool
	}
	success := false
	defer func() {
		if !success {
			_ = os.RemoveAll(spool)
		}
	}()

	src := Snapshot{VCS: "git", Revision: revision, Files: make([]File, 0, len(nodes))}
	cache := make(map[string]spooledBlob)
	objects := make(map[string]spooledBlob)
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	proc := streamingGit(runCtx, dir, "cat-file", "--batch")
	in, err := proc.StdinPipe()
	if err != nil {
		return Snapshot{}, errGitBlob
	}
	defer in.Close()
	out, err := proc.StdoutPipe()
	if err != nil {
		return Snapshot{}, errGitBlob
	}
	defer out.Close()
	if err := proc.Start(); err != nil {
		return Snapshot{}, errGitBlob
	}
	waited := false
	defer func() {
		if !waited {
			cancel()
			_ = in.Close()
			_ = out.Close()
			_ = proc.Wait()
		}
	}()
	reader := bufio.NewReader(out)
	for _, node := range nodes {
		if err := ctx.Err(); err != nil {
			return Snapshot{}, err
		}
		blob, ok := cache[node.oid]
		if !ok {
			blob, err = spoolGitBlob(ctx, in, reader, node.oid, spool, objects, download)
			if err != nil {
				return Snapshot{}, err
			}
			cache[node.oid] = blob
		}
		src.Files = append(src.Files, File{Path: node.name, Executable: node.executable, DiskPath: blob.path, Size: blob.size})
	}
	if err := in.Close(); err != nil {
		return Snapshot{}, errGitBlob
	}
	if _, err := reader.ReadByte(); err != io.EOF {
		return Snapshot{}, errGitBlob
	}
	err = proc.Wait()
	waited = true
	if err != nil {
		return Snapshot{}, errGitBlob
	}
	success = true
	return src, nil
}

func diskGitTree(ctx context.Context, dir, revision string) ([]gitNode, error) {
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	proc := streamingGit(runCtx, dir, "ls-tree", "-r", "-t", "-z", "--full-tree", revision)
	out, err := proc.StdoutPipe()
	if err != nil {
		return nil, errGitTree
	}
	defer out.Close()
	if err := proc.Start(); err != nil {
		return nil, errGitTree
	}
	waited := false
	defer func() {
		if !waited {
			cancel()
			_ = out.Close()
			_ = proc.Wait()
		}
	}()
	var nodes []gitNode
	var names, dirs []string
	reader := bufio.NewReader(out)
	for {
		record, err := reader.ReadSlice(0)
		if err == io.EOF && len(record) == 0 {
			break
		}
		if err != nil {
			return nil, errGitTree
		}
		header, name, ok := strings.Cut(string(record[:len(record)-1]), "\t")
		fields := strings.Fields(header)
		if !ok || len(fields) != 3 || !validRevision(fields[2], len(revision)) {
			return nil, errGitTree
		}
		if fields[1] == "tree" && fields[0] == "040000" {
			dirs = append(dirs, name)
			continue
		}
		if fields[1] != "blob" || fields[0] != "100644" && fields[0] != "100755" {
			return nil, ErrGitTreeUnsupported
		}
		names = append(names, name)
		nodes = append(nodes, gitNode{name, fields[2], fields[0] == "100755"})
	}
	err = proc.Wait()
	waited = true
	if err != nil {
		return nil, errGitTree
	}
	if err := validatePaths(names); err != nil {
		return nil, err
	}
	if err := checkDirectories(names, dirs); err != nil {
		return nil, err
	}
	return nodes, nil
}

func spoolGitBlob(ctx context.Context, in io.Writer, r *bufio.Reader, oid, spool string, objects map[string]spooledBlob, download func(context.Context, LFSPointer, io.Writer) error) (spooledBlob, error) {
	var blob spooledBlob
	if _, err := fmt.Fprintln(in, oid); err != nil {
		return blob, errGitBlob
	}
	raw, err := r.ReadSlice('\n')
	if err != nil {
		return blob, errGitBlob
	}
	fields := strings.Fields(string(raw))
	if len(fields) != 3 || fields[0] != oid || fields[1] != "blob" {
		return blob, errGitBlob
	}
	n, err := strconv.ParseInt(fields[2], 10, 64)
	if err != nil || n < 0 {
		return blob, errGitBlob
	}
	var prefix [lfsPointerCutoff]byte
	peek := int(min(n, lfsPointerCutoff))
	if _, err := io.ReadFull(r, prefix[:peek]); err != nil {
		return blob, errGitBlob
	}
	pointer, isPointer, err := ParseLFSPointer(prefix[:peek])
	if err != nil {
		return blob, err
	}
	if isPointer {
		if download == nil {
			return blob, errors.New("Git LFS pointer needs object hydration before mirroring")
		}
		if prior, ok := objects[pointer.OID]; ok {
			if prior.size != pointer.Size {
				return blob, ErrLFSMismatch
			}
			blob = prior
		} else {
			blob, err = spoolLFSObject(ctx, spool, pointer, download)
			if err != nil {
				return blob, err
			}
			objects[pointer.OID] = blob
		}
	} else {
		tmp, err := os.CreateTemp(spool, "blob-")
		if err != nil {
			return blob, errGitSpool
		}
		blob = spooledBlob{path: tmp.Name(), size: n}
		_, writeErr := tmp.Write(prefix[:peek])
		if writeErr == nil {
			_, writeErr = io.CopyN(tmp, r, n-int64(peek))
		}
		closeErr := tmp.Close()
		if writeErr != nil || closeErr != nil {
			return spooledBlob{}, errGitSpool
		}
	}
	if end, err := r.ReadByte(); err != nil || end != '\n' {
		return spooledBlob{}, errGitBlob
	}
	return blob, nil
}

func spoolLFSObject(ctx context.Context, spool string, p LFSPointer, download func(context.Context, LFSPointer, io.Writer) error) (spooledBlob, error) {
	tmp, err := os.CreateTemp(spool, "lfs-")
	if err != nil {
		return spooledBlob{}, errGitSpool
	}
	digest := sha256.New()
	w := &lfsObjectWriter{dst: io.MultiWriter(tmp, digest), remaining: p.Size}
	transferErr := download(ctx, p, w)
	closeErr := tmp.Close()
	if w.overflow {
		return spooledBlob{}, ErrLFSMismatch
	}
	if transferErr != nil {
		// The downloader owns provider errors and their redaction.
		return spooledBlob{}, transferErr
	}
	if closeErr != nil || w.writeFailed {
		return spooledBlob{}, errGitSpool
	}
	if w.remaining != 0 || hex.EncodeToString(digest.Sum(nil)) != p.OID {
		return spooledBlob{}, ErrLFSMismatch
	}
	return spooledBlob{path: tmp.Name(), size: p.Size}, nil
}

type lfsObjectWriter struct {
	dst         io.Writer
	remaining   int64
	overflow    bool
	writeFailed bool
}

func (w *lfsObjectWriter) Write(data []byte) (int, error) {
	if int64(len(data)) > w.remaining {
		w.overflow = true
		return 0, ErrLFSMismatch
	}
	n, err := w.dst.Write(data)
	w.remaining -= int64(n)
	w.writeFailed = w.writeFailed || err != nil
	if err != nil {
		return n, errGitSpool
	}
	return n, nil
}

func streamingGit(ctx context.Context, dir string, args ...string) *exec.Cmd {
	fixed := []string{"--no-pager", "-c", "core.hooksPath=" + os.DevNull, "-c", "core.fsmonitor=false", "-c", "gc.auto=0"}
	proc := exec.CommandContext(ctx, "git", append(fixed, args...)...)
	proc.Dir = dir
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "GIT_") {
			proc.Env = append(proc.Env, kv)
		}
	}
	proc.Env = append(proc.Env, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_TERMINAL_PROMPT=0", "GIT_NO_REPLACE_OBJECTS=1", "GIT_NO_LAZY_FETCH=1")
	return proc
}
