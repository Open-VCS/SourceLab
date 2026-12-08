package mirrorbridge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const zeroLore = "0000000000000000000000000000000000000000000000000000000000000000"

type event struct {
	Tag  string          `json:"tagName"`
	Data json.RawMessage `json:"data"`
}

func lore(ctx context.Context, binary, dir string, args ...string) ([]event, error) {
	if !filepath.IsAbs(binary) || !filepath.IsAbs(dir) {
		return nil, errors.New("Lore requires an absolute binary and disposable workspace path")
	}
	fixed := []string{"--json", "--offline", "--non-interactive", "--no-pager", "--repository", dir}
	raw, err := command(ctx, binary, dir, 30*time.Second, maxMetadata, nil, nil, append(fixed, args...)...)
	if err != nil {
		return nil, err
	}
	var events []event
	for line := range bytes.SplitSeq(raw, []byte{'\n'}) {
		if len(line) == 0 {
			continue
		}
		var e event
		if err := json.Unmarshal(line, &e); err != nil {
			return nil, errors.New("invalid Lore JSON event")
		}
		events = append(events, e)
	}
	return events, nil
}

func confirmed(events []event) bool {
	// Offline commit can emit an additional nonfatal relay completion;
	// callers validate both the success and exact candidate event.
	for _, e := range events {
		if e.Tag == "complete" {
			var c struct{ Status *int }
			if json.Unmarshal(e.Data, &c) == nil && c.Status != nil && *c.Status == 0 {
				return true
			}
		}
	}
	return false
}

func LoreSnapshot(ctx context.Context, binary, dir, revision string) (Snapshot, error) {
	var s Snapshot
	if !validRevision(revision, 64) {
		return s, errors.New("Lore snapshot requires a full revision hash")
	}
	events, err := lore(ctx, binary, dir, "repository", "dump", "--revision", revision)
	if err != nil {
		return s, err
	}
	if !confirmed(events) {
		return s, errors.New("Lore dump did not complete")
	}
	type node struct {
		Name, TypeData string
		Mode, Flags    uint32
		Size           uint64
	}
	var nodes []node
	var files, dirs []string
	var began, ended bool
	var total uint64
	for _, e := range events {
		switch e.Tag {
		case "repositoryDumpBegin":
			var d struct{ Revision string }
			if began || json.Unmarshal(e.Data, &d) != nil || d.Revision != revision {
				return s, errors.New("Lore did not dump the requested pin")
			}
			began = true
		case "repositoryStateDumpNode":
			var n node
			if !began || ended || json.Unmarshal(e.Data, &n) != nil || n.Flags != 0 && n.Flags != 1 || len(nodes)+len(dirs) >= MaxFiles*2 {
				return s, errors.New("unsupported or oversized Lore tree")
			}
			if strings.HasPrefix(n.TypeData, "child ") && strings.HasSuffix(n.Name, "/") && (n.Mode == 0 || n.Mode == 1) {
				dirs = append(dirs, strings.TrimSuffix(n.Name, "/"))
				continue
			}
			if !strings.HasPrefix(n.TypeData, "addr ") || n.Mode > 1 || n.Size > MaxBytes-total || len(nodes) >= MaxFiles {
				return s, errors.New("Lore tree has an unsupported node, mode or size")
			}
			total += n.Size
			nodes = append(nodes, n)
			files = append(files, n.Name)
		case "repositoryDumpEnd":
			if !began || ended {
				return s, errors.New("ambiguous Lore dump")
			}
			ended = true
		}
	}
	if !began || !ended {
		return s, errors.New("incomplete Lore dump")
	}
	if err := validatePaths(files); err != nil {
		return s, err
	}
	if err := checkDirectories(files, dirs); err != nil {
		return s, err
	}
	scratch, err := os.MkdirTemp("", "sourcelab-mirror-lore-read-")
	if err != nil {
		return s, err
	}
	defer os.RemoveAll(scratch)
	out := filepath.Join(scratch, "blob")
	s = Snapshot{VCS: "lore", Revision: revision}
	for _, n := range nodes {
		events, err := lore(ctx, binary, dir, "file", "write", "--path="+n.Name, "--revision", revision, "--output", out)
		if err != nil {
			return Snapshot{}, err
		}
		if !confirmed(events) {
			return Snapshot{}, errors.New("Lore file materialization did not complete")
		}
		f, err := os.Open(out)
		if err != nil {
			return Snapshot{}, err
		}
		data, err := io.ReadAll(io.LimitReader(f, int64(n.Size)+1))
		f.Close()
		if err != nil || uint64(len(data)) != n.Size {
			return Snapshot{}, errors.New("Lore materialized unexpected bytes")
		}
		if lfsPointer(data) {
			return Snapshot{}, errors.New("Git LFS pointer needs object hydration before mirroring")
		}
		if err := os.Remove(out); err != nil {
			return Snapshot{}, err
		}
		s.Files = append(s.Files, File{n.Name, n.Mode == 1, data})
	}
	return s, nil
}

func checkDirectories(files, dirs []string) error {
	expected := make(map[string]bool)
	for _, p := range files {
		for d := path.Dir(p); d != "."; d = path.Dir(d) {
			expected[d] = true
		}
	}
	for _, d := range dirs {
		if !expected[d] {
			return errors.New("unsupported empty, duplicate, or inconsistent directory entry")
		}
		delete(expected, d)
	}
	if len(expected) != 0 {
		return errors.New("mirror tree directory listing incomplete")
	}
	return nil
}

type status struct{ Revision, RevisionLocal, RevisionStaged, Branch string }

func loreStatus(ctx context.Context, binary, dir string) (status, error) {
	events, err := lore(ctx, binary, dir, "status")
	if err != nil {
		return status{}, err
	}
	var state status
	// RevisionMerged is also populated after cloning a completed merge.
	// Require the checked-out and committed local revisions to agree; the
	// candidate still must prove one exact parent and no second parent.
	if confirmed(events) {
		for _, e := range events {
			if e.Tag != "repositoryStatusRevision" {
				continue
			}
			if state.Branch != "" || json.Unmarshal(e.Data, &state) != nil || !validRevision(state.Branch, 32) ||
				state.Revision != zeroLore && !validRevision(state.Revision, 64) || state.RevisionStaged != zeroLore || state.RevisionLocal != state.Revision {
				return status{}, errors.New("Lore checkout has a pending change or invalid revision")
			}
		}
	}
	if state.Branch == "" {
		return status{}, errors.New("Lore did not provide checkout status")
	}
	return state, nil
}

// LoreCandidate commits in a caller-owned disposable local checkout. The
// caller must discard that checkout if it fails and must never reuse a live
// repository workspace. This function does not publish the candidate.
func LoreCandidate(ctx context.Context, binary, dir, parent string, source Snapshot) (Result, error) {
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
	if parent != "" && !validRevision(parent, 64) {
		return result, errors.New("Lore destination requires a full expected parent")
	}
	stat, err := loreStatus(ctx, binary, dir)
	if err != nil {
		return result, err
	}
	expected := parent
	if expected == "" {
		expected = zeroLore
	}
	if expected != stat.Revision {
		return result, errors.New("Lore checkout moved from the expected parent")
	}
	base := Snapshot{}
	if parent != "" {
		base, err = LoreSnapshot(ctx, binary, dir, parent)
		if err != nil {
			return result, err
		}
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return result, err
	}
	defer root.Close()
	if err := checkCleanCheckout(ctx, root, base); err != nil {
		return result, err
	}
	before, _ := base.Digest()
	if before == digest {
		return Result{parent, digest, false}, nil
	}
	var dirs []string
	dirSet := make(map[string]bool)
	for _, f := range base.Files {
		if err := root.Remove(f.Path); err != nil {
			return result, err
		}
		for d := path.Dir(f.Path); d != "."; d = path.Dir(d) {
			if !dirSet[d] {
				dirs = append(dirs, d)
				dirSet[d] = true
			}
		}
	}
	slices.SortFunc(dirs, func(a, b string) int { return len(b) - len(a) })
	for _, d := range dirs {
		if err := root.Remove(d); err != nil {
			return result, err
		}
	}
	for _, f := range files {
		if err := root.MkdirAll(path.Dir(f.Path), 0o755); err != nil {
			return result, err
		}
		out, err := root.OpenFile(f.Path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err != nil {
			return result, err
		}
		mode := fs.FileMode(0o644)
		if f.Executable {
			mode = 0o755
		}
		_, err = out.Write(f.Data)
		err = errors.Join(err, out.Chmod(mode), out.Close())
		if err != nil {
			return result, err
		}
	}
	events, err := lore(ctx, binary, dir, "stage", "--scan", ".")
	if err != nil {
		return result, err
	}
	if !confirmed(events) {
		return result, errors.New("Lore stage did not complete")
	}
	events, err = lore(ctx, binary, dir, "commit", message)
	if err != nil {
		return result, err
	}
	if !confirmed(events) {
		return result, errors.New("Lore commit did not complete")
	}
	var revision string
	for _, e := range events {
		if e.Tag != "revisionCommitRevision" {
			continue
		}
		var c struct{ Revision, Parent, ParentOther, Branch string }
		if revision != "" || json.Unmarshal(e.Data, &c) != nil || !validRevision(c.Revision, 64) ||
			c.Parent != expected || c.ParentOther != zeroLore || c.Branch != stat.Branch {
			return result, errors.New("Lore did not report the expected single-parent candidate")
		}
		revision = c.Revision
	}
	candidate, err := LoreSnapshot(ctx, binary, dir, revision)
	if err != nil {
		return result, err
	}
	got, err := candidate.Digest()
	if err != nil || got != digest {
		return result, errors.New("Lore candidate does not match source snapshot")
	}
	return Result{revision, digest, true}, nil
}

func checkCleanCheckout(ctx context.Context, root *os.Root, base Snapshot) error {
	expected := make(map[string]File)
	dirs := make(map[string]bool)
	for _, f := range base.Files {
		expected[f.Path] = f
		for d := path.Dir(f.Path); d != "."; d = path.Dir(d) {
			dirs[d] = true
		}
	}
	err := fs.WalkDir(root.FS(), ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if name == "." {
			return nil
		}
		if name == ".lore" && d.IsDir() {
			return fs.SkipDir
		}
		if d.IsDir() && dirs[name] {
			return nil
		}
		f, ok := expected[name]
		if !ok || !d.Type().IsRegular() {
			return errors.New("Lore destination is not a clean isolated checkout")
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if info.Size() != int64(len(f.Data)) || (info.Mode()&0o100 != 0) != f.Executable {
			return errors.New("Lore destination differs from the pinned checkout")
		}
		read, err := root.Open(name)
		if err != nil {
			return err
		}
		content, err := io.ReadAll(io.LimitReader(read, int64(len(f.Data))+1))
		read.Close()
		if err != nil || !bytes.Equal(content, f.Data) {
			return errors.New("Lore destination differs from the pinned checkout")
		}
		delete(expected, name)
		return nil
	})
	if err != nil {
		return err
	}
	if len(expected) != 0 {
		return errors.New("Lore destination is missing tracked files")
	}
	return nil
}
