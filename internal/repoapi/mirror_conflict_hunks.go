package repoapi

import (
	"context"
	"encoding/json"

	"github.com/Open-VCS/SourceLab/internal/mirrorbridge"
)

const maxEditorPreviewBytes = 8 << 20

var unsupportedHunks = &apiError{422, "Lore could not produce an unambiguous, bounded text conflict preview for this file. Resolve it with the native Lore client. No branch was changed."}

func (s *Server) readEditorHunks(ctx context.Context, workspace, scratch, token string, repo *repository, pull mergePullRecord, events []loreEvent, paths []string, files []mirrorEditorFile) error {
	cli, ok := s.lore.(interface {
		BinaryPath() string
		MirrorReadEnvironment(string, string) []string
		RunLimitedWithAccessToken(context.Context, string, string, int, ...string) (string, error)
	})
	if !ok {
		return &apiError{503, "Native Lore conflict inspection is unavailable."}
	}
	// branchDiffBegin supplies the merge ancestor. The PR 'base_revision'
	// is instead the target tip. Never guess an ancestor from either parent.
	var ancestor string
	for _, ev := range events {
		if ev.TagName == "branchDiffBegin" {
			var begin struct{ BaseRevision string }
			if ancestor != "" || json.Unmarshal(ev.Data, &begin) != nil || !fullMergeHash(begin.BaseRevision, 64) {
				return unsupportedHunks
			}
			ancestor = begin.BaseRevision
		}
	}
	if ancestor == "" {
		return unsupportedHunks
	}
	if _, _, err := mirrorbridge.InspectConflictEditorTree(ctx, cli.BinaryPath(), workspace, ancestor, cli.MirrorReadEnvironment(scratch, token), paths, maxEditorBytes); err != nil {
		return unsupportedHunks
	}
	for i := range files {
		f := &files[i]
		base, err := s.readEditorPin(ctx, workspace, token, scratch, ancestor, f.Path, false)
		if err != nil {
			return &apiError{503, "Could not read the pinned Lore merge ancestor. Retry the preview."}
		}
		if !validConflictText(string(base)) {
			return unsupportedHunks
		}
		// Unlike branch diff --file-diff (which displays destination first),
		// file diff's explicit source and target are ordered exactly as named.
		// The command is read-only, touches no clone and requests a single path.
		raw, err := cli.RunLimitedWithAccessToken(ctx, workspace, token, 6*maxNativeMarkedBytes+64*1024, "--json", "--no-gc", "--remote", "file", "diff", "--diff3", "--source", pull.SourceBranchID+"@"+pull.HeadRevision, "--target", pull.TargetBranchID+"@"+pull.BaseRevision, "--", f.Path)
		if err != nil {
			return &apiError{503, "Lore could not read the complete pinned file diff. Retry the preview; no branch was changed."}
		}
		marked, ok := boundEditorPatch(parseLoreEvents(raw), pull, *repo.LoreRepositoryID, f.Path)
		if !ok {
			return unsupportedHunks
		}
		segs, ok := nativeEditorSegments(marked, string(base), f.Source, f.Target)
		if !ok {
			return unsupportedHunks
		}
		f.Segments = segs
	}
	if ctx.Err() != nil {
		return &apiError{503, "The native merge preview was interrupted. No branch was changed."}
	}
	return nil
}

// Require the native acknowledgements of both exact branch/revision pairs,
// the repository, the requested path and successful completion. Never use a
// guessed file or a patch from an older comparison, even on a partial stream.
func boundEditorPatch(events []loreEvent, pull mergePullRecord, repository, path string) (string, bool) {
	var marked string
	pins := 0
	completed := false
	for _, e := range events {
		if completed {
			return "", false
		}
		switch e.TagName {
		case "revisionResolve":
			var p struct {
				Repository, Branch, Revision, Target string
				Remote                               int
			}
			if pins >= 2 || json.Unmarshal(e.Data, &p) != nil || p.Repository != repository || p.Target != "signature" || p.Remote != 1 {
				return "", false
			}
			branches := [2]string{pull.SourceBranchID, pull.TargetBranchID}
			revisions := [2]string{pull.HeadRevision, pull.BaseRevision}
			if p.Branch != branches[pins] || p.Revision != revisions[pins] {
				return "", false
			}
			pins++
		case "fileDiff":
			var p struct{ Path, Patch, Action string }
			if pins != 2 || marked != "" || json.Unmarshal(e.Data, &p) != nil || p.Path != path || p.Action != "keep" || p.Patch == "" || len(p.Patch) > maxNativeMarkedBytes {
				return "", false
			}
			marked = p.Patch
		case "complete":
			var p struct{ Status *int }
			if marked == "" || json.Unmarshal(e.Data, &p) != nil || p.Status == nil || *p.Status != 0 {
				return "", false
			}
			completed = true
		case "revisionCommitRevision":
			return "", false
		}
	}
	return marked, completed
}
