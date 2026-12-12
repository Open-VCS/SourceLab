package repoapi

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"

	"github.com/Open-VCS/VersionLab/internal/workqueue"
	"github.com/sourcegraph/go-diff/diff"
)

type reviewAnchor workqueue.ReviewAnchor

func (a reviewAnchor) inPatch(patch string) bool {
	if a.Start < 1 || a.End < a.Start || a.End-a.Start >= 200 || (a.Side != "base" && a.Side != "head") {
		return false
	}
	hunks := reviewPatchHunks(patch)

	for _, h := range hunks {
		// Do not infer visible lines from an incomplete range header alone.
		var oldCount, newCount int
		for line := range bytes.SplitSeq(h.Body, []byte{'\n'}) {
			if len(line) == 0 {
				continue
			}
			switch line[0] {
			case '-':
				oldCount++
			case '+':
				newCount++
			case ' ':
				oldCount++
				newCount++
			}
		}
		if oldCount != int(h.OrigLines) || newCount != int(h.NewLines) {
			continue
		}
		start, count := int(h.OrigStartLine), oldCount
		if a.Side == "head" {
			start, count = int(h.NewStartLine), newCount
		}
		if start > 0 && a.Start >= start && a.End-start < count {
			return true
		}
	}
	return false
}

type reviewHunkView struct {
	BaseStart int32 `json:"base_start"`
	HeadStart int32 `json:"head_start"`
	BaseCount int32 `json:"base_count"`
	HeadCount int32 `json:"head_count"`
}

func reviewPatchHunks(patch string) []*diff.Hunk {
	// Lore emits one unified patch per file. Header text is presentation data;
	// path identity comes from the server's structured fileDiff event.
	if strings.HasPrefix(patch, "--- ") {
		afterOld := strings.IndexByte(patch, '\n')
		if afterOld < 0 || !strings.HasPrefix(patch[afterOld+1:], "+++ ") {
			return nil
		}
		afterNew := strings.IndexByte(patch[afterOld+1:], '\n')
		if afterNew < 0 {
			return nil
		}
		patch = patch[afterOld+1+afterNew+1:]
	}
	if !strings.HasPrefix(patch, "@@ ") {
		return nil
	}
	hunks, err := diff.ParseHunks([]byte(patch))
	if err != nil {
		return nil
	}
	return hunks
}

func reviewHunkViews(patch string) []reviewHunkView {
	hunks := reviewPatchHunks(patch)
	result := make([]reviewHunkView, 0, len(hunks))
	for _, h := range hunks {
		result = append(result, reviewHunkView{h.OrigStartLine, h.NewStartLine, h.OrigLines, h.NewLines})
	}
	return result
}

// VerifyReviewAnchor checks the exact patch shown in the review, not a mutable
// branch tip or a line from a file that did not change in this comparison.
func (s *Server) VerifyReviewAnchor(ctx context.Context, user, repository, base, head string, input workqueue.ReviewAnchor) (bool, error) {
	anchor := reviewAnchor(input)
	if !isUUID(repository) || !fullMergeHash(base, 64) || !fullMergeHash(head, 64) || base == head ||
		anchor.Path == "" || len(anchor.Path) > 4096 || strings.ContainsRune(anchor.Path, 0) {
		return false, nil
	}
	repo, err := s.repositoryForView(ctx, repository, user)
	if err != nil {
		return false, err
	}
	workspace, err := s.repositoryWorkspace(ctx, repo)
	if err != nil {
		return false, err
	}
	s.syncFromRemote(ctx, workspace, user)
	events, err := s.diffEvents(ctx, workspace, user, base, head)
	if err != nil {
		return false, err
	}
	for _, event := range events {
		if event.TagName != "fileDiff" {
			continue
		}
		var file loreFileDiff
		if json.Unmarshal(event.Data, &file) == nil && file.Path == anchor.Path {
			return anchor.inPatch(file.Patch), nil
		}
	}
	return false, nil
}
