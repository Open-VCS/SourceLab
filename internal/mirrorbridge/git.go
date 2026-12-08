package mirrorbridge

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type gitNode struct {
	name, oid  string
	executable bool
}

func GitSnapshot(ctx context.Context, dir, revision string) (Snapshot, error) {
	var s Snapshot
	if !validRevision(revision, 40, 64) {
		return s, errors.New("Git snapshot requires a full commit hash")
	}
	actual, err := git(ctx, dir, "", 128, nil, "rev-parse", "--verify", revision+"^{commit}")
	if err != nil || strings.TrimSpace(string(actual)) != revision {
		return s, errors.New("Git source is not the pinned commit")
	}
	contents, err := git(ctx, dir, "", maxMetadata, nil, "ls-tree", "-r", "-t", "-z", "--full-tree", revision)
	if err != nil {
		return s, err
	}
	var nodes []gitNode
	var names, dirs []string
	for len(contents) > 0 {
		record, rest, ok := bytes.Cut(contents, []byte{0})
		if !ok || len(nodes)+len(dirs) >= MaxFiles*2 {
			return s, errors.New("incomplete or oversized Git tree")
		}
		contents = rest
		header, name, ok := strings.Cut(string(record), "\t")
		fields := strings.Fields(header)
		if !ok || len(fields) != 3 || !validRevision(fields[2], len(revision)) {
			return s, errors.New("Git tree record is invalid")
		}
		if fields[1] == "tree" && fields[0] == "040000" {
			dirs = append(dirs, name)
			continue
		}
		if len(nodes) >= MaxFiles || fields[1] != "blob" || fields[0] != "100644" && fields[0] != "100755" {
			return s, errors.New("Git tree contains an unsupported object or mode (including symlinks and submodules)")
		}
		names = append(names, name)
		nodes = append(nodes, gitNode{name, fields[2], fields[0] == "100755"})
	}
	if err := validatePaths(names); err != nil {
		return s, err
	}
	if err := checkDirectories(names, dirs); err != nil {
		return s, err
	}
	s = Snapshot{VCS: "git", Revision: revision}
	remaining := MaxBytes
	for _, node := range nodes {
		data, err := git(ctx, dir, "", remaining, nil, "cat-file", "blob", node.oid)
		if err != nil {
			return Snapshot{}, err
		}
		if lfsPointer(data) {
			return Snapshot{}, errors.New("Git LFS pointer needs object hydration before mirroring")
		}
		remaining -= len(data)
		s.Files = append(s.Files, File{node.name, node.executable, data})
	}
	return s, nil
}

// GitCandidate writes objects only; the caller must compare-and-swap the
// destination ref or push under a verified policy.
func GitCandidate(ctx context.Context, dir, parent string, source Snapshot) (Result, error) {
	var result Result
	files, err := source.validated()
	if err != nil {
		return result, err
	}
	message, err := sourceMessage(source)
	if err != nil {
		return result, err
	}
	digest, _ := source.Digest()
	base := Snapshot{}
	if parent != "" {
		base, err = GitSnapshot(ctx, dir, parent)
		if err != nil {
			return result, err
		}
	}
	before, err := base.Digest()
	if err != nil {
		return result, err
	}
	if before == digest {
		return Result{parent, digest, false}, nil
	}
	temp, err := os.MkdirTemp("", "sourcelab-mirror-index-")
	if err != nil {
		return result, err
	}
	defer os.RemoveAll(temp)
	index := filepath.Join(temp, "index")
	var entries bytes.Buffer
	for _, f := range files {
		raw, err := git(ctx, dir, "", 128, bytes.NewReader(f.Data), "hash-object", "-w", "--stdin")
		if err != nil {
			return result, err
		}
		oid := strings.TrimSpace(string(raw))
		if !validRevision(oid, 40, 64) {
			return result, errors.New("Git returned invalid blob ID")
		}
		mode := "100644"
		if f.Executable {
			mode = "100755"
		}
		fmt.Fprintf(&entries, "%s %s\t%s\x00", mode, oid, f.Path)
	}
	if _, err := git(ctx, dir, index, 1024, nil, "read-tree", "--empty"); err != nil {
		return result, err
	}
	if _, err := git(ctx, dir, index, 1024, &entries, "update-index", "-z", "--index-info"); err != nil {
		return result, err
	}
	rawTree, err := git(ctx, dir, index, 128, nil, "write-tree")
	if err != nil {
		return result, err
	}
	tree := strings.TrimSpace(string(rawTree))
	if !validRevision(tree, 40, 64) {
		return result, errors.New("Git returned invalid tree ID")
	}
	args := []string{"commit-tree", tree, "-F", "-"}
	if parent != "" {
		args = append(args, "-p", parent)
	}
	raw, err := git(ctx, dir, "", 128, strings.NewReader(message), args...)
	if err != nil {
		return result, err
	}
	revision := strings.TrimSpace(string(raw))
	produced, err := GitSnapshot(ctx, dir, revision)
	if err != nil {
		return result, err
	}
	got, err := produced.Digest()
	if err != nil || got != digest {
		return result, errors.New("Git candidate does not match source snapshot")
	}
	return Result{revision, digest, true}, nil
}
