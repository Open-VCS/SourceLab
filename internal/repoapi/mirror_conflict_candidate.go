package repoapi

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/Open-VCS/SourceLab/internal/mirrorbridge"
	"github.com/Open-VCS/SourceLab/internal/pullversion"
)

// Both input trees must be portable regular-file trees. Reject unsupported
// repository links, symlinks and object types before materializing the clone.
type editorMergeCLI interface {
	BinaryPath() string
	MirrorReadEnvironment(string, string) []string
	RunMirrorMerge(context.Context, string, string, ...string) (string, error)
}

// startEditorCheckout never commits or pushes: the native merge materialises only
// inside the caller's guarded private directory. Ours is the PR source.
func (s *Server) startEditorCheckout(ctx context.Context, cli editorMergeCLI, scratch, token string, repo *repository, pull mergePullRecord, paths []string) (string, error) {
	dir := filepath.Join(scratch, "checkout")
	err := s.runMirrorTransfer(ctx, scratch, token, "--cache", "clone", "--revision", pull.SourceBranchID+"@"+pull.HeadRevision, s.remoteURL(repo), dir)
	if err != nil || !mergeCloneMatches(dir, repo) {
		return "", &apiError{409, "Could not clone the pinned temporary branch. No push was attempted."}
	}
	local, err := s.mergeLore(ctx, dir, "", true, "branch", "list")
	if err != nil || !hasMergeBranch(local, pull.SourceBranchID, pull.HeadRevision) {
		return "", &apiError{409, "The temporary checkout did not match the reviewed source."}
	}
	raw, err := cli.RunMirrorMerge(ctx, dir, token, "--cache", "branch", "merge", "start", "--ignore-links", "--no-commit", "--id", pull.TargetBranchID)
	if err != nil || !editorMergeStarted(parseLoreEvents(raw), pull, len(paths)) {
		return "", &apiError{409, "Lore did not start the expected merge against the reviewed target. No push was attempted."}
	}
	return dir, nil
}

func editorDiskGuard(ctx context.Context, scratch string, sizes []mirrorbridge.LoreMergeTreeUsage) (context.Context, func(), error) {
	need, err := mergeDiskBudget(sizes)
	if err != nil {
		return nil, nil, &apiError{507, "Insufficient free space for a safe private merge."}
	}
	ctx, stop, err := guardMergeDisk(ctx, scratch, need)
	if err != nil {
		return nil, nil, &apiError{507, "Insufficient free space for a safe private merge."}
	}
	return ctx, stop, nil
}

func (s *Server) prepareMirrorResolution(ctx context.Context, workspace, scratch, token string, repo *repository, pull mergePullRecord, paths []string, resolved map[string]string, sizes []mirrorbridge.LoreMergeTreeUsage) (string, string, error) {
	cli, ok := s.lore.(editorMergeCLI)
	if !ok {
		return "", "", &apiError{503, "Native Lore resolution is unavailable."}
	}
	ctx, stop, err := editorDiskGuard(ctx, scratch, sizes)
	if err != nil {
		return "", "", err
	}
	defer stop()
	dir, err := s.startEditorCheckout(ctx, cli, scratch, token, repo, pull, paths)
	if err != nil {
		return "", "", err
	}

	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", "", &apiError{503, "Cannot access the private checkout."}
	}
	defer root.Close()
	for _, path := range paths {
		// Lore writes conflict markers to regular files in this private
		// checkout. Resolve the user's exact bytes, not the whole source
		// or target file. Native resolve stages those bytes itself.
		if err = writeResolvedText(root, path, resolved[path]); err != nil {
			return "", "", err
		}
		if _, err = s.mergeLore(ctx, dir, "", true, "branch", "merge", "resolve", "--", path); err != nil {
			return "", "", &apiError{409, "Lore could not resolve the expected file locally. No push was attempted."}
		}
	}
	// Some valid parents keep immutable fragments on the remote; stock Lore
	// can hydrate them while committing locally. This is not a push.
	raw, err := cli.RunMirrorMerge(ctx, dir, token, "--cache", "commit", "Resolve conflicts on "+pull.SourceBranch)
	candidate := editorCandidate(parseLoreEvents(raw), *repo.LoreRepositoryID, pull)
	if err != nil || candidate == "" {
		return "", "", &apiError{409, "Lore did not commit both reviewed parents on the temporary branch. No push was attempted."}
	}
	if err := mirrorbridge.VerifyLocalLoreMergeTree(ctx, cli.BinaryPath(), dir, candidate, cli.MirrorReadEnvironment(scratch, "")); err != nil {
		return "", "", &apiError{422, "The resolved tree is unsupported. No push was attempted."}
	}
	for _, path := range paths {
		data, err := s.readEditorPin(ctx, dir, "", scratch, candidate, path, true)
		if err != nil || !bytes.Equal(data, []byte(resolved[path])) {
			return "", "", &apiError{409, "The committed text differs from the submitted resolution. No push was attempted."}
		}
	}
	if ctx.Err() != nil {
		return "", "", &apiError{503, "The private merge was interrupted before publishing."}
	}
	return candidate, dir, nil
}
func editorMergeStarted(events []loreEvent, pull mergePullRecord, count int) bool {
	started, ended := false, false
	for _, e := range events {
		switch e.TagName {
		case "branchMergeStartBegin":
			var p struct{ Branch, Revision string }
			if started || ended || json.Unmarshal(e.Data, &p) != nil || p.Branch != pull.TargetBranchID || p.Revision != pull.BaseRevision {
				return false
			}
			started = true
		case "branchMergeStartEnd":
			var p struct{ HasConflicts *int }
			if !started || ended || json.Unmarshal(e.Data, &p) != nil || p.HasConflicts == nil || *p.HasConflicts != count {
				return false
			}
			ended = true
		case "revisionCommitRevision":
			return false
		}
	}
	return started && ended
}
func editorCandidate(events []loreEvent, repo string, pull mergePullRecord) string {
	var id string
	for _, e := range events {
		if e.TagName != "revisionCommitRevision" {
			continue
		}
		var d struct{ Repository, Branch, Revision, Parent, ParentOther string }
		if id != "" || json.Unmarshal(e.Data, &d) != nil || d.Repository != repo || d.Branch != pull.SourceBranchID || d.Parent != pull.HeadRevision || d.ParentOther != pull.BaseRevision || !fullMergeHash(d.Revision, 64) {
			return ""
		}
		id = d.Revision
	}
	return id
}
func writeResolvedText(root *os.Root, path, content string) error {
	unsupported := &apiError{422, "Only ordinary text files inside the private checkout can be edited. No push was attempted."}
	if !validRepositoryPath(path) || !validConflictText(content) {
		return unsupported
	}
	for dir := filepath.Dir(path); dir != "."; dir = filepath.Dir(dir) {
		info, err := root.Lstat(dir)
		if err != nil || !info.IsDir() {
			return unsupported
		}
	}
	info, err := root.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return unsupported
	}
	file, err := root.OpenFile(path, os.O_WRONLY|os.O_TRUNC, 0)
	if err != nil {
		return unsupported
	}
	_, err = file.WriteString(content)
	closed := file.Close()
	if err != nil || closed != nil {
		return &apiError{503, "Failed to save text in the private checkout."}
	}
	return nil
}
func (s *Server) readEditorPin(ctx context.Context, workspace, token, scratch, revision, name string, offline bool) ([]byte, error) {
	root, err := os.MkdirTemp(scratch, "pin-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(root)
	return s.fileAtSuggestionPin(ctx, workspace, token, root, revision, name, offline)
}
func (s *Server) checkEditorVersionCapacity(ctx context.Context, pull mergePullRecord) error {
	err := pullversion.CheckAdvance(s.orm.WithContext(ctx), pull.ID, pull.BaseRevision, pull.HeadRevision, s.configuration.PullMaxComparisonVersions())
	if err != nil {
		if l, ok := err.(*pullversion.LimitError); ok {
			return &apiError{409, l.Error()}
		}
		return &apiError{503, "Cannot verify the pull request comparison limit."}
	}
	return nil
}
