package mirrorbridge

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strconv"
	"strings"
)

// ErrLFSTrackingRemoved prevents a snapshot import from unintentionally
// putting previously LFS-tracked files directly into the Git object store.
var ErrLFSTrackingRemoved = errors.New("snapshot removes Git LFS tracking for a retained file; preserve its .gitattributes rule before syncing")

// LFSUpload describes the content for a candidate's pointer. File may refer
// to job-owned spool storage and stays valid until the mirror job is closed.
// The publisher must verify and upload these objects before updating any ref.
type LFSUpload struct {
	Pointer LFSPointer
	File    File
}

// GitCandidateWithLFS writes a candidate to a job-private bare repository.
// It never changes a ref or uploads any data. The candidate checks attributes
// from its own intended tree, not the runner's working tree, attributes file or
// a checkout filter. The caller must pin the parent again before publishing.
func GitCandidateWithLFS(ctx context.Context, dir, parent string, source Snapshot) (Result, []LFSUpload, error) {
	return gitCandidate(ctx, dir, parent, source, nil)
}

// GitReplayCandidate also records zero-tree-change commits, since they are
// still real entries in the native history being replayed.
func GitReplayCandidate(ctx context.Context, dir, parent string, source Snapshot, message string) (Result, []LFSUpload, error) {
	if len(message) > 64<<10 || strings.ContainsRune(message, 0) {
		return Result{}, nil, errors.New("native commit message could not be represented")
	}
	return gitCandidate(ctx, dir, parent, source, &message)
}

func gitCandidate(ctx context.Context, dir, parent string, source Snapshot, replayMessage *string) (Result, []LFSUpload, error) {
	if !filepath.IsAbs(dir) || (parent != "" && !validRevision(parent, 40, 64)) {
		return Result{}, nil, errors.New("Git mirror requires an absolute workspace and immutable parent")
	}
	files, err := source.validated()
	if err != nil {
		return Result{}, nil, err
	}
	message, err := sourceMessage(source)
	if err != nil {
		return Result{}, nil, err
	}
	if replayMessage != nil {
		message = *replayMessage
	}
	digest, err := source.DigestContext(ctx)
	if err != nil {
		return Result{}, nil, err
	}

	tmp, err := os.MkdirTemp(dir, "versionlab-lfs-index-")
	if err != nil {
		return Result{}, nil, errors.New("could not allocate Git mirror index storage")
	}
	defer os.RemoveAll(tmp)

	// Evaluate the exact incoming set of tracked .gitattributes, including
	// nested files, Git macros and unset/overridden attributes.
	index := filepath.Join(tmp, "incoming-index")
	if _, err := git(ctx, dir, index, 1024, nil, "read-tree", "--empty"); err != nil {
		return Result{}, nil, err
	}
	if err := putGitEntries(ctx, dir, index, tmp, func(out io.Writer) error {
		for _, f := range files {
			if path.Base(f.Path) != ".gitattributes" {
				continue
			}
			if err := writeGitFile(ctx, dir, out, f); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return Result{}, nil, err
	}
	incoming, err := gitLFSPaths(ctx, dir, index, tmp, files)
	if err != nil {
		return Result{}, nil, err
	}

	var parentTree string
	if parent != "" {
		base := filepath.Join(tmp, "parent-index")
		if _, err := git(ctx, dir, base, 1024, nil, "read-tree", parent); err != nil {
			return Result{}, nil, errors.New("could not read the pinned Git destination")
		}
		previous, err := gitLFSPaths(ctx, dir, base, tmp, files)
		if err != nil {
			return Result{}, nil, err
		}
		for name := range previous {
			if !incoming[name] {
				return Result{}, nil, ErrLFSTrackingRemoved
			}
		}
		if parentTree, err = gitObjectID(ctx, dir, "", nil, "rev-parse", "--verify", parent+"^{tree}"); err != nil {
			return Result{}, nil, err
		}
	}

	uploads := make([]LFSUpload, 0)
	seen := map[string]bool{}
	if err := putGitEntries(ctx, dir, index, tmp, func(out io.Writer) error {
		for _, f := range files {
			// An empty file is its own Git LFS pointer and needs no upload.
			if !incoming[f.Path] || f.ByteSize() == 0 {
				if err := writeGitFile(ctx, dir, out, f); err != nil {
					return err
				}
				continue
			}
			if path.Base(f.Path) == ".gitattributes" {
				return errors.New("Git attributes files must not be tracked by LFS")
			}
			p, err := gitLFSPayload(ctx, f)
			if err != nil {
				return err
			}
			pointer := "version https://git-lfs.github.com/spec/v1\noid sha256:" + p.OID + "\nsize " + strconv.FormatInt(p.Size, 10) + "\n"
			if err := putGitEntry(ctx, dir, out, f, strings.NewReader(pointer)); err != nil {
				return err
			}
			if !seen[p.OID] {
				seen[p.OID] = true
				uploads = append(uploads, LFSUpload{Pointer: p, File: f})
			}
		}
		return nil
	}); err != nil {
		return Result{}, nil, err
	}
	tree, err := gitObjectID(ctx, dir, index, nil, "write-tree")
	if err != nil {
		return Result{}, nil, err
	}
	if tree == parentTree && replayMessage == nil {
		return Result{Revision: parent, Digest: digest, Changed: false}, nil, nil
	}
	args := []string{"commit-tree", tree, "-F", "-"}
	if parent != "" {
		args = append(args, "-p", parent)
	}
	rev, err := gitObjectID(ctx, dir, "", strings.NewReader(message), args...)
	if err != nil {
		return Result{}, nil, err
	}
	got, err := gitObjectID(ctx, dir, "", nil, "rev-parse", "--verify", rev+"^{tree}")
	if err != nil || got != tree {
		return Result{}, nil, errors.New("Git candidate does not contain the generated tree")
	}
	return Result{Revision: rev, Digest: digest, Changed: true}, uploads, nil
}

func gitLFSPayload(ctx context.Context, f File) (LFSPointer, error) {
	h := sha256.New()
	if err := CopyFile(ctx, h, f); err != nil {
		return LFSPointer{}, err
	}
	return LFSPointer{OID: hex.EncodeToString(h.Sum(nil)), Size: f.ByteSize()}, nil
}

func gitObjectID(ctx context.Context, dir, index string, source io.Reader, args ...string) (string, error) {
	raw, err := git(ctx, dir, index, 128, source, args...)
	if err != nil {
		return "", err
	}
	oid := strings.TrimSpace(string(raw))
	if !validRevision(oid, 40, 64) {
		return "", errors.New("Git returned an invalid object ID")
	}
	return oid, nil
}

func writeGitFile(ctx context.Context, dir string, out io.Writer, f File) error {
	rd, err := f.Open()
	if err != nil {
		return err
	}
	defer rd.Close()
	return putGitEntry(ctx, dir, out, f, rd)
}

func putGitEntry(ctx context.Context, dir string, out io.Writer, f File, rd io.Reader) error {
	// The job owns the deadline. A fresh per-blob timeout would impose
	// an unintended file-size limit on slow disks.
	cmd := exec.CommandContext(ctx, "git", "--no-pager", "-c", "core.hooksPath="+os.DevNull,
		"hash-object", "-w", "--no-filters", "--stdin")
	cmd.Dir, cmd.Stdin, cmd.Stderr = dir, rd, io.Discard
	cmd.Env = []string{"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull,
		"GIT_TERMINAL_PROMPT=0", "GIT_NO_REPLACE_OBJECTS=1"}
	stdout := &limited{cap: 128}
	cmd.Stdout = stdout
	err := cmd.Run()
	oid := strings.TrimSpace(stdout.String())
	if err != nil || !validRevision(oid, 40, 64) {
		return errors.New("could not write the Git mirror candidate blob")
	}
	mode := "100644"
	if f.Executable {
		mode = "100755"
	}
	_, err = fmt.Fprintf(out, "%s %s\t%s\x00", mode, oid, f.Path)
	return err
}

// Spool the index entries so the aggregate metadata isn't bounded by a
// subprocess buffer, by argument length, or by a fixed count.
func putGitEntries(ctx context.Context, dir, index, tmp string, write func(io.Writer) error) error {
	file, err := os.CreateTemp(tmp, "entries-")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	defer file.Close()
	bw := bufio.NewWriter(file)
	if err := write(bw); err != nil {
		return err
	}
	if err := bw.Flush(); err != nil {
		return err
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return err
	}
	_, err = git(ctx, dir, index, 1024, file, "update-index", "-z", "--index-info")
	return err
}

func gitLFSPaths(ctx context.Context, dir, index, tmp string, files []File) (map[string]bool, error) {
	input, err := os.CreateTemp(tmp, "attribute-paths-")
	if err != nil {
		return nil, err
	}
	defer os.Remove(input.Name())
	defer input.Close()
	bw := bufio.NewWriter(input)
	for _, file := range files {
		if _, err := bw.WriteString(file.Path + "\x00"); err != nil {
			return nil, err
		}
	}
	if err := bw.Flush(); err != nil {
		return nil, err
	}
	if _, err := input.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}

	output, err := os.CreateTemp(tmp, "attribute-values-")
	if err != nil {
		return nil, err
	}
	defer os.Remove(output.Name())
	defer output.Close()
	cmd := exec.CommandContext(ctx, "git", "--no-pager", "-c", "core.attributesFile="+os.DevNull, "-c", "core.hooksPath="+os.DevNull,
		"-c", "core.fsmonitor=false", "check-attr", "--cached", "-z", "--stdin", "filter")
	cmd.Dir, cmd.Stdin, cmd.Stdout, cmd.Stderr = dir, input, output, io.Discard
	// Also ignore the bare workspace's info/attributes file. The production
	// workspace is new and it must not depend on per-repository local state.
	info := filepath.Join(dir, "info", "attributes")
	if _, err := os.Lstat(info); !errors.Is(err, os.ErrNotExist) {
		return nil, errors.New("unexpected local Git attributes file in mirror workspace")
	}
	cmd.Env = []string{"GIT_CONFIG_NOSYSTEM=1", "GIT_ATTR_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull,
		"GIT_TERMINAL_PROMPT=0", "GIT_NO_REPLACE_OBJECTS=1", "GIT_INDEX_FILE=" + index}
	if err := cmd.Run(); err != nil {
		return nil, errors.New("Git could not evaluate the pinned .gitattributes rules")
	}
	if _, err := output.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	br := bufio.NewReader(output)
	tracked := make(map[string]bool)
	for _, file := range files {
		name, nameErr := br.ReadSlice(0)
		if nameErr != nil || string(name) != file.Path+"\x00" {
			return nil, errors.New("unexpected Git attribute path")
		}
		attr, attrErr := br.ReadSlice(0)
		if attrErr != nil || string(attr) != "filter\x00" {
			return nil, errors.New("unexpected Git attribute field")
		}
		value, valueErr := br.ReadSlice(0)
		if valueErr != nil {
			return nil, errors.New("unexpected Git filter value")
		}
		if string(value) == "lfs\x00" {
			tracked[file.Path] = true
		}
	}
	if _, err := br.ReadByte(); !errors.Is(err, io.EOF) {
		return nil, errors.New("unexpected trailing Git attribute data")
	}
	return tracked, nil
}
