package mirrorbridge

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"math"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Open-VCS/SourceLab/internal/processlease"
)

var (
	ErrLoreManifestMetadata = errors.New("native Lore did not provide a verified tree manifest")
	ErrLoreManifestNode     = errors.New("native Lore tree contains an unsupported node type")
	ErrLoreManifestPaths    = errors.New("native Lore tree contains incompatible paths")
)

var (
	ErrLoreCandidatePinned = errors.New("candidate pinned checkout failed")
	ErrLoreCandidateStage  = errors.New("candidate staging failed")
	ErrLoreCandidateFiles  = errors.New("candidate filesystem preparation failed")
	ErrLoreCandidateCommit = errors.New("candidate commit failed")
	ErrLoreCandidateVerify = errors.New("candidate verification failed")
)

const zeroLore = "0000000000000000000000000000000000000000000000000000000000000000"

type event struct {
	Tag  string          `json:"tagName"`
	Data json.RawMessage `json:"data"`
}

func loreCLI(ctx context.Context, binary, dir string, env []string, offline bool, args ...string) ([]event, error) {
	var events []event
	err := walkLoreCLI(ctx, binary, dir, env, offline, func(e event) error {
		switch e.Tag {
		case "complete", "repositoryStatusRevision", "revisionCommitRevision", "revisionHistoryEntry":
			events = append(events, e)
		}
		return nil
	}, args...)
	return events, err
}

// Never accumulate the entire native JSON dump (or hundreds of thousands
// of progress events). The callback retains only metadata it actually uses.
// The job context, not a fixed transfer deadline, governs the subprocess.
func walkLoreCLI(ctx context.Context, binary, dir string, env []string, offline bool, visit func(event) error, args ...string) error {
	if !filepath.IsAbs(binary) || !filepath.IsAbs(dir) {
		return errors.New("Lore requires an absolute binary and disposable workspace path")
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	fixed := []string{"--json", "--non-interactive", "--no-pager", "--no-gc", "--repository", dir}
	if offline {
		fixed = append(fixed, "--offline")
	}
	cmd := exec.CommandContext(ctx, binary, append(fixed, args...)...)
	processlease.Attach(ctx, cmd)
	cmd.Dir, cmd.Env = dir, env
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return errors.New("cannot read Lore snapshot metadata stream")
	}
	if err := cmd.Start(); err != nil {
		return errors.New("cannot start Lore snapshot operation")
	}
	decoder := json.NewDecoder(stdout)
	for {
		var e event
		if err := decoder.Decode(&e); err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			cancel()
			_ = cmd.Wait()
			return errors.New("invalid Lore snapshot metadata stream")
		}
		if err := visit(e); err != nil {
			cancel()
			_ = cmd.Wait()
			return err
		}
	}
	if err := cmd.Wait(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errors.New("Lore snapshot operation failed")
	}
	return nil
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

// LoreStageDiagnostic contains only a numeric native error code and a
// fixed category. It must never retain the command's error message.
type LoreStageDiagnostic struct {
	Code       int32
	CaseRename bool
}

type loreStageFailure struct{ diagnostic LoreStageDiagnostic }

func (e loreStageFailure) Error() string { return "native Lore returned a staging error" }

// StageDiagnostic safely projects the reported stage error for operator logs.
func StageDiagnostic(err error) LoreStageDiagnostic {
	var failure loreStageFailure
	if errors.As(err, &failure) {
		return failure.diagnostic
	}
	return LoreStageDiagnostic{}
}

func stageCompletionError(events []event, err error) error {
	if err == nil && confirmed(events) {
		return nil
	}
	if err == nil {
		err = errors.New("Lore stage did not complete")
	}
	for _, e := range events {
		if e.Tag != "complete" {
			continue
		}
		var completion struct {
			Status *int
			Error  struct {
				ErrorCode int32
				Message   string
			}
		}
		if json.Unmarshal(e.Data, &completion) == nil && completion.Status != nil &&
			*completion.Status != 0 && completion.Error.ErrorCode != 0 {
			return errors.Join(err, loreStageFailure{LoreStageDiagnostic{
				Code:       completion.Error.ErrorCode,
				CaseRename: strings.HasPrefix(completion.Error.Message, "Unable to rename file system path "),
			}})
		}
	}
	return err
}

type loreNode struct {
	Name, TypeData string
	Mode, Flags    uint32
	Size           uint64
}

type loreBlob struct {
	Address string
	Hash    [32]byte
}

// loreManifest inspects regular tracked files at an exact immutable revision.
// Validate the entire manifest before writing any working-tree files.
type loreTree struct {
	nodes []loreNode
	dirs  []string
}

func loreManifest(ctx context.Context, binary, dir, revision string, env []string, offline bool) ([]loreNode, error) {
	tree, err := readLoreTree(ctx, binary, dir, revision, env, offline)
	return tree.nodes, err
}

func readLoreTree(ctx context.Context, binary, dir, revision string, env []string, offline bool, visitNode ...func(loreNode, bool) error) (loreTree, error) {
	if !validRevision(revision, 64) {
		return loreTree{}, errors.New("Lore snapshot requires a full revision hash")
	}
	var nodes []loreNode
	var files, dirs []string
	var began, ended, success bool
	err := walkLoreCLI(ctx, binary, dir, env, offline, func(e event) error {
		switch e.Tag {
		case "repositoryDumpBegin":
			var d struct{ Revision string }
			if began || json.Unmarshal(e.Data, &d) != nil || d.Revision != revision {
				return errors.New("Lore did not dump the requested pin")
			}
			began = true
		case "repositoryStateDumpNode":
			var n loreNode
			if !began || ended || json.Unmarshal(e.Data, &n) != nil {
				return ErrLoreManifestMetadata
			}
			// Older revisions may retain Lore's ExternalNameDeprecated flag.
			// Directory/file shape is still checked and node links are rejected.
			if n.Flags&^uint32(0x5) != 0 || n.Mode > 0x1fff {
				return ErrLoreManifestNode
			}
			directory := strings.HasPrefix(n.TypeData, "child ") && strings.HasSuffix(n.Name, "/") && n.Flags&1 == 0
			for _, visit := range visitNode {
				if err := visit(n, directory); err != nil {
					return err
				}
			}
			if directory {
				dirs = append(dirs, strings.TrimSuffix(n.Name, "/"))
				return nil
			}
			if !strings.HasPrefix(n.TypeData, "addr ") || n.Size > math.MaxInt64 {
				return ErrLoreManifestNode
			}
			nodes = append(nodes, n)
			files = append(files, n.Name)
		case "repositoryDumpEnd":
			if !began || ended {
				return errors.New("ambiguous Lore dump")
			}
			ended = true
		case "complete":
			success = confirmed([]event{e})
		}
		return nil
	}, "repository", "dump", "--revision", revision)
	if err != nil {
		return loreTree{}, errors.Join(ErrLoreManifestMetadata, err)
	}
	if !success || !began || !ended {
		return loreTree{}, ErrLoreManifestMetadata
	}
	if err := validateLoreDirectories(files, dirs); err != nil {
		return loreTree{}, errors.Join(ErrLoreManifestPaths, err)
	}
	return loreTree{nodes: nodes, dirs: dirs}, nil
}

// LoreSnapshotTo leaves all blob bytes under caller-owned scratch until the
// caller releases that job workspace. The checkout can be removed separately.
func LoreSnapshotTo(ctx context.Context, binary, dir, revision, scratch string) (Snapshot, error) {
	return loreSnapshot(ctx, binary, dir, revision, scratch, nil, true)
}

// VerifyRemoteLoreTree checks an immutable regular-file manifest without
// transferring its payloads or keeping a bounded aggregate stdout buffer.
func VerifyRemoteLoreTree(ctx context.Context, binary, dir, revision string, env []string) error {
	_, err := loreManifest(ctx, binary, dir, revision, env, false)
	return err
}

// ReadRemoteLoreSnapshot materializes regular files at an immutable pin
// without checking untrusted repository paths out. Scratch must be job-owned
// and quota-backed; the caller removes it after all consumers have finished.
func ReadRemoteLoreSnapshot(ctx context.Context, binary, dir, revision, scratch string, env []string) (Snapshot, error) {
	return loreSnapshot(ctx, binary, dir, revision, scratch, env, false)
}

func loreSnapshot(ctx context.Context, binary, dir, revision, parent string, env []string, offline bool, reuse ...Snapshot) (Snapshot, error) {
	if !filepath.IsAbs(parent) {
		return Snapshot{}, errors.New("Lore snapshot scratch path must be absolute")
	}
	tree, err := readLoreTree(ctx, binary, dir, revision, env, offline)
	if err != nil {
		return Snapshot{}, err
	}
	scratch, err := os.MkdirTemp(parent, "sourcelab-mirror-lore-read-")
	if err != nil {
		return Snapshot{}, err
	}
	ok := false
	defer func() {
		if !ok {
			_ = os.RemoveAll(scratch)
		}
	}()
	s := Snapshot{VCS: "lore", Revision: revision, loreBlobs: map[string]loreBlob{}, loreDirs: tree.dirs}
	type verifiedFile struct {
		file File
		hash [32]byte
	}
	// An offline commit may keep a server-side address without storing
	// its bytes again locally. Reuse only independently verified bytes at
	// that exact address, and only if the content still hashes the same.
	retained := map[string]verifiedFile{}
	for _, old := range reuse {
		for _, file := range old.Files {
			blob, found := old.loreBlobs[file.Path]
			if !found {
				continue
			}
			hash, err := hashLoreBlob(ctx, file.Open, file.ByteSize())
			if err != nil || hash != blob.Hash {
				return Snapshot{}, errors.New("retained Lore blob differs from its pin")
			}
			retained[blob.Address] = verifiedFile{file, hash}
		}
	}
	for _, n := range tree.nodes {
		if prior, found := retained[n.TypeData]; found && prior.file.ByteSize() == int64(n.Size) {
			file := prior.file
			file.Path, file.Executable = n.Name, n.Mode&1 != 0
			s.Files = append(s.Files, file)
			s.loreBlobs[n.Name] = loreBlob{n.TypeData, prior.hash}
			continue
		}
		// The native writer should create the file. All blob destinations
		// are generated by us under a private directory, not by repo paths.
		slot, err := os.MkdirTemp(scratch, "blob-")
		if err != nil {
			return Snapshot{}, err
		}
		out := filepath.Join(slot, "content")
		events, err := loreCLI(ctx, binary, dir, env, offline, "file", "write", "--path="+n.Name, "--revision", revision, "--output", out)
		if err != nil {
			return Snapshot{}, err
		}
		if !confirmed(events) {
			return Snapshot{}, errors.New("Lore file materialization did not complete")
		}
		file := File{Path: n.Name, Executable: n.Mode&1 != 0, DiskPath: out, Size: int64(n.Size)}
		hash, err := hashLoreBlob(ctx, file.Open, file.ByteSize())
		if err != nil {
			return Snapshot{}, errors.New("Lore materialized unexpected bytes")
		}
		if pointer, err := isLoreLFSPointer(file); err != nil || pointer {
			return Snapshot{}, errors.New("Git LFS pointer needs object hydration before mirroring")
		}
		s.Files = append(s.Files, file)
		s.loreBlobs[n.Name] = loreBlob{n.TypeData, hash}
	}
	ok = true
	return s, nil
}

func isLoreLFSPointer(file File) (bool, error) {
	reader, err := file.Open()
	if err != nil {
		return false, err
	}
	defer reader.Close()
	// The version line is at most a few dozen bytes; inspect only a small
	// prefix rather than loading the original payload into memory.
	var prefix [128]byte
	n, err := io.ReadFull(reader, prefix[:])
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return false, err
	}
	return lfsPointer(prefix[:n]), nil
}

type loreContextReader struct {
	ctx context.Context
	r   io.Reader
}

func (r loreContextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.r.Read(p)
}

func copyLoreBytes(ctx context.Context, dst io.Writer, src io.Reader, size int64) error {
	if size < 0 {
		return errors.New("invalid Lore blob length")
	}
	src = loreContextReader{ctx, src}
	n, err := io.Copy(dst, io.LimitReader(src, size))
	if err != nil {
		return err
	}
	if n != size {
		return errors.New("Lore blob ended before its expected length")
	}
	var extra [1]byte
	if n, err := io.ReadFull(src, extra[:]); n != 0 || !errors.Is(err, io.EOF) {
		return errors.New("Lore blob does not match its expected length")
	}
	return nil
}

func hashLoreBlob(ctx context.Context, open func() (io.ReadCloser, error), size int64) ([32]byte, error) {
	f, err := open()
	if err != nil {
		return [32]byte{}, err
	}
	h := sha256.New()
	err = errors.Join(copyLoreBytes(ctx, h, f, size), f.Close())
	var sum [32]byte
	copy(sum[:], h.Sum(nil))
	return sum, err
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

func loreStatus(ctx context.Context, binary, dir string, env []string) (status, error) {
	events, err := loreCLI(ctx, binary, dir, env, true, "status")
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
	return loreCandidate(ctx, binary, dir, parent, source, nil, LoreCandidateEnvironment{}, nil)
}

// LoreCandidateFromSnapshot uses an independently verified canonical snapshot
// for the pinned parent. Stock Lore can materialize a complete clone without
// retaining all source fragments locally for subsequent offline file reads.
// The clone's exact revision and working files are rechecked before staging.
func LoreCandidateFromSnapshot(ctx context.Context, binary, dir, parent string, source, base Snapshot, environment LoreCandidateEnvironment) (Result, error) {
	if base.VCS != "lore" || base.Revision != parent {
		return Result{}, errors.New("Lore candidate base must match exact parent revision")
	}
	if _, err := base.DigestContext(ctx); err != nil {
		return Result{}, err
	}
	return loreCandidate(ctx, binary, dir, parent, source, &base, environment, nil)
}

var ErrLoreReplayEmpty = errors.New("Lore cannot replay a Git commit with no projected file changes")

type loreReplayOptions struct {
	message, scratch string
	next             *Snapshot
}

// LoreReplayCandidate prepares one independently verified commit in the same
// private checkout. Its target snapshot may reuse verified parent blobs, so
// the caller retains the verification scratch until publication is complete.
func LoreReplayCandidate(ctx context.Context, binary, dir, parent string, source, base Snapshot, message, scratch string) (Result, Snapshot, error) {
	current := Snapshot{}
	if base.VCS != "lore" || base.Revision != parent || source.VCS != "git" ||
		!filepath.IsAbs(scratch) || !validRevision(parent, 64) || len(message) > 64<<10 || strings.ContainsRune(message, 0) || strings.TrimSpace(message) == "" {
		return Result{}, current, errors.New("invalid Lore replay pin or message")
	}
	result, err := loreCandidate(ctx, binary, dir, parent, source, &base, LoreCandidateEnvironment{}, &loreReplayOptions{message, scratch, &current})
	if err == nil && !result.Changed {
		return Result{}, Snapshot{}, ErrLoreReplayEmpty
	}
	return result, current, err
}

// LoreCandidateEnvironment separates credentials for reading the approved
// remote during staging from the private local commit and verification.
type LoreCandidateEnvironment struct {
	Local []string
	// StageRead is for a verified disposable clone. Nil keeps staging offline.
	StageRead []string
}

func loreCandidate(ctx context.Context, binary, dir, parent string, source Snapshot, preflight *Snapshot, environment LoreCandidateEnvironment, replay *loreReplayOptions) (result Result, failure error) {
	// Only fixed stage markers leave the job as status codes. Raw native
	// output and local paths must not enter job records or logs.
	env := environment.Local
	var phase error
	defer func() {
		if failure != nil && phase != nil {
			failure = errors.Join(phase, failure)
		}
	}()
	files, err := source.validated()
	if err != nil {
		return result, err
	}
	message, err := sourceMessage(source)
	if err != nil {
		return result, err
	}
	digest, err := source.DigestContext(ctx)
	if err != nil {
		return result, err
	}
	verificationRoot := filepath.Dir(dir)
	if replay != nil {
		message, verificationRoot = replay.message, replay.scratch
	}
	verification, err := os.MkdirTemp(verificationRoot, "lore-verify-")
	if err != nil {
		return result, errors.Join(ErrLoreCandidateFiles, err)
	}
	if replay == nil {
		defer os.RemoveAll(verification)
	}
	if parent != "" && !validRevision(parent, 64) {
		return result, errors.New("Lore destination requires a full expected parent")
	}
	phase = ErrLoreCandidatePinned
	stat, err := loreStatus(ctx, binary, dir, env)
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
	if preflight != nil {
		base = *preflight
	} else if parent != "" {
		base, err = loreSnapshot(ctx, binary, dir, parent, verification, env, true)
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
	before, err := base.DigestContext(ctx)
	if err != nil {
		return result, err
	}
	if before == digest {
		return Result{parent, digest, false}, nil
	}
	phase = ErrLoreCandidateFiles
	var dirs []string
	dirSet := make(map[string]bool)
	for _, d := range base.loreDirs {
		dirSet[d] = true
		dirs = append(dirs, d)
	}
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
	// Git mirrors regular files, not empty folders. Preserve those already
	// in Lore, even when one-way file overwrite is enabled.
	preserved := loreEmptyLeaves(base.Files, base.loreDirs)
	if err := validatePreservedDirectories(files, preserved); err != nil {
		return result, err
	}
	for _, empty := range preserved {
		if err := root.MkdirAll(empty, 0o755); err != nil {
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
		err = errors.Join(CopyFile(ctx, out, f), out.Chmod(mode), out.Close())
		if err != nil {
			return result, err
		}
	}
	// This private checkout was checked against the full parent and now
	// contains only validated snapshot files and preserved directories.
	// An ignore rule controls discovery of local work, not which files are
	// mirrored from an already tracked source revision. Force only local
	// staging; remote publication remains unforced and verified.
	// Each snapshot already rejects same-tree case collisions. An intended
	// case-only rename across two clean snapshots must retain the spelling
	// in the source instead of failing at Lore's default case check.
	phase = ErrLoreCandidateStage
	stageEnv, offline := env, true
	stageArgs := []string{"stage", "--force", "--case", "rename", "."}
	if environment.StageRead != nil {
		// A clone can materialize every file yet lack a content object the
		// stage needs to read. Let stock Lore fetch and verify that object
		// from this checkout's approved origin rather than requiring it
		// to be present in the local cache. Stage still changes only
		// private checkout state; it never updates a server branch.
		stageEnv, offline = environment.StageRead, false
		stageArgs = append([]string{"--cache"}, stageArgs...)
	}
	events, err := loreCLI(ctx, binary, dir, stageEnv, offline, stageArgs...)
	if err := stageCompletionError(events, err); err != nil {
		return result, err
	}
	phase = ErrLoreCandidateCommit
	events, err = loreCLI(ctx, binary, dir, env, true, "commit", "--", message)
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
	phase = ErrLoreCandidateVerify
	candidate, err := loreSnapshot(ctx, binary, dir, revision, verification, env, true, base)
	if err != nil {
		return result, err
	}
	got, err := candidate.DigestContext(ctx)
	if err != nil || got != digest {
		return result, errors.New("Lore candidate does not match source snapshot")
	}
	publishedDirs := make(map[string]bool, len(candidate.loreDirs))
	for _, dir := range candidate.loreDirs {
		publishedDirs[dir] = true
	}
	for _, dir := range preserved {
		if !publishedDirs[dir] {
			return result, errors.New("Lore candidate did not preserve a destination directory")
		}
	}
	if replay != nil {
		*replay.next = candidate
	}
	return Result{revision, digest, true}, nil
}

func checkCleanCheckout(ctx context.Context, root *os.Root, base Snapshot) error {
	expected := make(map[string]File)
	dirs := make(map[string]bool)
	for _, d := range base.loreDirs {
		dirs[d] = true
	}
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
			delete(dirs, name)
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
		if info.Size() != f.ByteSize() || (info.Mode()&0o100 != 0) != f.Executable {
			return errors.New("Lore destination differs from the pinned checkout")
		}
		onDisk, err := hashLoreBlob(ctx, func() (io.ReadCloser, error) { return root.Open(name) }, f.ByteSize())
		if err != nil {
			return err
		}
		want, err := hashLoreBlob(ctx, f.Open, f.ByteSize())
		if err != nil || onDisk != want {
			return errors.New("Lore destination differs from the pinned checkout")
		}
		delete(expected, name)
		return nil
	})
	if err != nil {
		return err
	}
	if len(expected) != 0 || len(dirs) != 0 {
		return errors.New("Lore destination is missing tracked files or directories")
	}
	return nil
}
