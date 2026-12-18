package repoapi

import (
	"context"
	"encoding/json"
	"io"
	"os"

	"github.com/Open-VCS/SourceLab/internal/mirrorbridge"
)

const maxEditorPreviewBytes = 8 << 20

var unsupportedHunks = &apiError{422, "Lore could not produce an unambiguous, bounded text conflict preview for this file. Resolve it with the native Lore client. No branch was changed."}

func (s *Server) readEditorHunks(ctx context.Context, workspace, scratch, token string, repo *repository, pull mergePullRecord, events []loreEvent, paths []string, sizes []mirrorbridge.LoreMergeTreeUsage, files []mirrorEditorFile) error {
	cli, ok := s.lore.(editorMergeCLI)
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
	ctx, stop, err := editorDiskGuard(ctx, scratch, sizes)
	if err != nil {
		return err
	}
	defer stop()
	dir, err := s.startEditorCheckout(ctx, cli, scratch, token, repo, pull, paths)
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return &apiError{503, "Could not open the private merge workspace."}
	}
	defer root.Close()
	for i := range files {
		f := &files[i]
		base, err := s.readEditorPin(ctx, workspace, token, scratch, ancestor, f.Path, false)
		if err != nil {
			return &apiError{503, "Could not read the pinned Lore merge ancestor. Retry the preview."}
		}
		if !validConflictText(string(base)) {
			return unsupportedHunks
		}
		marked, err := readNativeMarkedFile(root, f.Path)
		if err != nil {
			return err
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

func readNativeMarkedFile(root *os.Root, path string) (string, error) {
	// The reviewed manifests contain only portable regular-file trees; disallow
	// following a symlink even inside that tree. This checkout is never shared.
	if !validRepositoryPath(path) {
		return "", unsupportedHunks
	}
	st, err := root.Lstat(path)
	if err != nil || !st.Mode().IsRegular() || st.Size() > maxNativeMarkedBytes {
		return "", unsupportedHunks
	}
	f, err := root.Open(path)
	if err != nil {
		return "", unsupportedHunks
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxNativeMarkedBytes+1))
	if err != nil || len(data) > maxNativeMarkedBytes {
		return "", unsupportedHunks
	}
	return string(data), nil
}
