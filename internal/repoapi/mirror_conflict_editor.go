package repoapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"regexp"
	"slices"
	"time"
	"unicode/utf8"

	"github.com/Open-VCS/SourceLab/internal/mirrorbridge"
)

const maxEditorFiles = 8

var temporaryMirrorName = regexp.MustCompile("^mirror-sync-[a-f0-9]{12}$")

type mirrorEditorFile struct {
	Path     string                `json:"path"`
	Source   string                `json:"source"`
	Target   string                `json:"target"`
	Segments []mirrorEditorSegment `json:"segments,omitempty"`
}
type mirrorEditorPreview struct {
	Base  string             `json:"base_revision"`
	Head  string             `json:"head_revision"`
	Files []mirrorEditorFile `json:"files"`
}
type mirrorEditorRequest struct {
	Base        string `json:"base_revision"`
	Head        string `json:"head_revision"`
	Resolutions []struct {
		Path    string  `json:"path"`
		Content *string `json:"content"`
	} `json:"resolutions"`
}

// Every path must be the *same* existing, modified file on both sides of
// a completed, exact-pinned three-way comparison. Never accept a partial list.
func editableConflictPaths(events []loreEvent, pull mergePullRecord) ([]string, bool) {
	count, paths, ok := nativeConflictEvidence(events, pull)
	if !ok || count == 0 || count > maxEditorFiles || len(paths) != count {
		return nil, false
	}
	var n int
	for _, e := range events {
		if e.TagName != "branchDiffConflict" {
			continue
		}
		var d struct {
			SourceChange, TargetChange struct{ Action, Path, FromPath string }
		}
		if json.Unmarshal(e.Data, &d) != nil {
			return nil, false
		}
		a, b := d.SourceChange, d.TargetChange
		if n >= len(paths) || a.Action != "keep" || b.Action != "keep" || a.FromPath != "" || b.FromPath != "" || a.Path != b.Path || a.Path != paths[n] {
			return nil, false
		}
		n++
	}
	return paths, n == count
}
func validConflictText(s string) bool {
	if len(s) > maxEditorBytes || !utf8.ValidString(s) {
		return false
	}
	for _, r := range s {
		if (r < 32 && r != '\n' && r != '\r' && r != '\t') || r == 127 {
			return false
		}
	}
	return true
}
func (s *Server) editorAdmission(ctx context.Context, user string, repo *repository, pull mergePullRecord, workspace, token string) error {
	if s.configuration.ReadOnlyMode() {
		return &apiError{403, "Read-only mode prevents resolving conflicts."}
	}
	if err := s.checkMirrorPolicy(ctx, repo.ID); err != nil {
		return &apiError{403, "Managed mirrors are paused or their policy is unavailable."}
	}
	if repo.Archived || !repo.PullsEnabled || repo.ProvisioningState != "active" || repo.LoreRepositoryID == nil ||
		!fullMergeHash(pull.SourceBranchID, 32) || !fullMergeHash(pull.TargetBranchID, 32) ||
		!fullMergeHash(pull.HeadRevision, 64) || !fullMergeHash(pull.BaseRevision, 64) ||
		pull.SourceBranchID == pull.TargetBranchID || pull.State != "open" || pull.MergeRevision != "" || !temporaryMirrorName.MatchString(pull.SourceBranch) {
		return &apiError{409, "Only an open, unmerged temporary mirror branch can be edited here."}
	}
	associated, err := s.isMirrorResolution(ctx, pull.ID)
	if err != nil || !associated {
		return &apiError{409, "This pull request is not a mirror resolution."}
	}
	allowed, err := s.hasRepositoryPermission(ctx, repo, user, permPushRepository)
	if err != nil || !allowed {
		return &apiError{403, "Repository write access is required to resolve conflicts."}
	}
	latest, found, err := s.readMergePull(ctx, repo.ID, pull.ID)
	if err != nil || !found || latest != pull {
		return &apiError{409, "This pull request changed. Reload before resolving conflicts."}
	}
	events, err := s.runMirrorLore(ctx, workspace, token, false, "--remote", "repository", "info")
	current := verifiedArchiveDefault(events, *repo.LoreRepositoryID)
	if err != nil || current == "" || current == pull.SourceBranchID {
		return &apiError{409, "The source must be a verified, non-default branch."}
	}
	protection := s.branchProtection(ctx, workspace, user, pull.SourceBranchID)
	if protection == nil || *protection {
		return &apiError{409, "The source is protected, or its protection could not be verified."}
	}
	source, err := s.editorBranchInfo(ctx, workspace, token, pull.SourceBranchID)
	if err != nil {
		return err
	}
	if source.Name != pull.SourceBranch || source.Category != "" || source.Revision != pull.HeadRevision {
		return &apiError{409, "The temporary source branch changed. Refresh the reviewed revisions."}
	}
	target, err := s.editorBranchInfo(ctx, workspace, token, pull.TargetBranchID)
	if err != nil {
		return err
	}
	if target.Revision != pull.BaseRevision {
		return &apiError{409, "The target branch changed. Refresh the reviewed revisions."}
	}
	return nil
}

// A transient metadata failure is not evidence that a pin moved. Retry only
// the idempotent lookup, never the push, and distinguish unavailable from stale.
func (s *Server) editorBranchInfo(ctx context.Context, dir, token, id string) (workbenchBranch, error) {
	for i := 0; i < 2 && ctx.Err() == nil; i++ {
		events, err := s.runMirrorLore(ctx, dir, token, false, "--no-gc", "--remote", "branch", "info", id)
		if row, found := branchFromInfo(events, id); err == nil && found {
			return row, nil
		}
	}
	return workbenchBranch{}, &apiError{503, "Lore could not verify the live branch revisions. Retry shortly; no push was attempted."}
}
func (s *Server) mirrorConflictEditor(w http.ResponseWriter, r *http.Request) {
	user, repo, pull, ok := s.pullForMerge(w, r)
	if !ok {
		return
	}
	apply := r.Method == http.MethodPost
	var req mirrorEditorRequest
	if apply {
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 6*maxEditorFiles*maxEditorBytes+65536))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&req) != nil || !errors.Is(decoder.Decode(new(any)), io.EOF) || len(req.Resolutions) == 0 || len(req.Resolutions) > maxEditorFiles {
			fail(w, r, 422, "Provide the reviewed revisions and a resolution for each conflicted text file.")
			return
		}
		if req.Base != pull.BaseRevision || req.Head != pull.HeadRevision {
			fail(w, r, 409, "The reviewed revisions changed. Reload the editor.")
			return
		}
	}
	select {
	case mergePreparation <- struct{}{}:
		defer func() { <-mergePreparation }()
	default:
		fail(w, r, 503, "Another native review operation is in progress. Retry shortly.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	workspace, err := s.repositoryWorkspace(ctx, repo)
	if err != nil {
		fail(w, r, 503, "The native repository is unavailable.")
		return
	}
	token, err := s.accessToken(ctx, user)
	if err != nil {
		fail(w, r, 503, "Your native repository credential is unavailable.")
		return
	}
	reject := func(err error) { e := normalizeError(err); fail(w, r, e.status, e.message) }
	if err = s.editorAdmission(ctx, user, repo, pull, workspace, token); err != nil {
		reject(err)
		return
	}
	cli, ok := s.lore.(interface {
		RunMergePreflight(context.Context, string, string, string, string) (string, error)
	})
	if !ok {
		fail(w, r, 503, "Native conflict inspection is unavailable.")
		return
	}
	root := s.mergeRoot(true)
	if err = os.MkdirAll(root, 0700); err != nil {
		fail(w, r, 503, "The private merge workspace is unavailable.")
		return
	}
	scratch, err := os.MkdirTemp(root, "resolve-")
	if err != nil {
		fail(w, r, 503, "The private merge workspace is unavailable.")
		return
	}
	defer os.RemoveAll(scratch)
	raw, err := cli.RunMergePreflight(ctx, workspace, token, pull.SourceBranchID, pull.TargetBranchID)
	if err != nil {
		fail(w, r, 503, "Lore could not verify the pinned comparison.")
		return
	}
	events := parseLoreEvents(raw)
	paths, supported := editableConflictPaths(events, pull)
	if !supported {
		fail(w, r, 422, "This editor supports up to eight existing text files modified on both branches. Binary, renamed, deleted, linked or larger conflicts require the native Lore client.")
		return
	}
	files, sizes, err := s.readMirrorEditorFiles(ctx, workspace, scratch, token, pull, paths)
	if err != nil {
		reject(err)
		return
	}
	recheck := func() error {
		fresh, err := s.repositoryForView(ctx, repo.ID, user)
		if err != nil {
			return err
		}
		return s.editorAdmission(ctx, user, fresh, pull, workspace, token)
	}
	if !apply {
		if err = s.readEditorHunks(ctx, workspace, scratch, token, repo, pull, events, paths, sizes, files); err != nil {
			reject(err)
			return
		}
		preview := mirrorEditorPreview{pull.BaseRevision, pull.HeadRevision, files}
		// Bound the actual JSON response, including escaping, not just the input files.
		encoded, err := json.Marshal(preview)
		if err != nil || len(encoded) > maxEditorPreviewBytes {
			fail(w, r, 422, "The conflict preview exceeds the browser size limit. Use native Lore.")
			return
		}
		if err = recheck(); err != nil {
			reject(err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, 200, json.RawMessage(encoded))
		return
	}
	contents := map[string]string{}
	for _, f := range req.Resolutions {
		if _, dup := contents[f.Path]; dup || f.Content == nil || !validConflictText(*f.Content) {
			fail(w, r, 422, "Each conflicted path needs one UTF-8 text resolution of at most 256 KiB.")
			return
		}
		contents[f.Path] = *f.Content
	}
	if len(contents) != len(files) {
		fail(w, r, 422, "Resolve every conflict, without adding unrelated paths.")
		return
	}
	for _, f := range files {
		if _, ok := contents[f.Path]; !ok {
			fail(w, r, 422, "An expected conflict is missing.")
			return
		}
	}
	candidate, dir, err := s.prepareMirrorResolution(ctx, workspace, scratch, token, repo, pull, paths, contents, sizes)
	if err != nil {
		reject(err)
		return
	}
	if _, err = s.verifyPullCommitPolicy(ctx, dir, token, repo, pull.BaseRevision, candidate); err != nil {
		reject(err)
		return
	}
	if err = s.checkEditorVersionCapacity(ctx, pull); err != nil {
		reject(err)
		return
	}
	if err = recheck(); err != nil {
		reject(err)
		return
	}
	// No force or auto-merge. A concurrent source push must be rejected by Lore.
	// Confirm the exact remote result even when a successful push loses its reply.
	_ = s.runMirrorTransfer(ctx, dir, token, "push", pull.SourceBranchID)
	head, err := s.mirrorBranchTip(ctx, workspace, token, pull.SourceBranchID)
	if err != nil || head != candidate {
		fail(w, r, 409, "Could not confirm the resolution on the temporary branch. Recheck the branch before retrying.")
		return
	}
	s.refreshMirrorResolutionAt(w, r, candidate, pull)
}
func (s *Server) readMirrorEditorFiles(ctx context.Context, workspace, scratch, token string, pull mergePullRecord, paths []string) ([]mirrorEditorFile, []mirrorbridge.LoreMergeTreeUsage, error) {
	cli, ok := s.lore.(interface {
		BinaryPath() string
		MirrorReadEnvironment(string, string) []string
	})
	if !ok {
		return nil, nil, &apiError{503, "Native Lore conflict inspection is unavailable."}
	}
	env := cli.MirrorReadEnvironment(scratch, token)
	var sizes []mirrorbridge.LoreMergeTreeUsage
	var sourceModes []uint32
	files := make([]mirrorEditorFile, len(paths))
	for side, pin := range []string{pull.HeadRevision, pull.BaseRevision} {
		tree, modes, err := mirrorbridge.InspectConflictEditorTree(ctx, cli.BinaryPath(), workspace, pin, env, paths, maxEditorBytes)
		if err != nil {
			return nil, nil, &apiError{422, "The pinned tree contains a linked, unsupported or oversized file. Use native Lore."}
		}
		if side == 0 {
			sourceModes = modes
		} else if !slices.Equal(modes, sourceModes) {
			return nil, nil, &apiError{422, "This conflict also changes file permissions. Use native Lore."}
		}
		sizes = append(sizes, tree)
		for i, path := range paths {
			data, err := s.readEditorPin(ctx, workspace, token, scratch, pin, path, false)
			if err != nil {
				return nil, nil, &apiError{503, "Could not read the complete pinned file. No branch was changed."}
			}
			text := string(data)
			if !validConflictText(text) {
				return nil, nil, &apiError{422, "The comparison contains a binary or oversized file. Use native Lore."}
			}
			files[i].Path = path
			if side == 0 {
				files[i].Source = text
			} else {
				files[i].Target = text
			}
		}
	}
	return files, sizes, nil
}
