package repoapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/lore"
)

// maxCompareOutputBytes bounds the CLI output accepted for a revision
// comparison. A comparison lists every changed file in the repository, so the
// 1 MiB default used by single-file reads is too small.
const maxCompareOutputBytes = instanceconfig.MaxDiffDisplayLimit

type compareFileResponse struct {
	PreviousPath string           `json:"previous_path,omitempty"`
	Path         string           `json:"path"`
	Action       string           `json:"action"`
	Patch        string           `json:"patch"`
	PatchOmitted string           `json:"patch_omitted,omitempty"`
	Binary       bool             `json:"binary"`
	Additions    int              `json:"additions"`
	Deletions    int              `json:"deletions"`
	ReviewHunks  []reviewHunkView `json:"review_hunks,omitempty"`
}

type compareResponse struct {
	RepositoryID string                `json:"repository_id"`
	Base         string                `json:"base"`
	Head         string                `json:"head"`
	Files        []compareFileResponse `json:"files"`
	FilesChanged int                   `json:"files_changed"`
	FilesOmitted int                   `json:"files_omitted,omitempty"`
	Additions    int                   `json:"additions"`
	Deletions    int                   `json:"deletions"`
}

type loreFileDiff struct {
	Path   string `json:"path"`
	Patch  string `json:"patch"`
	Action string `json:"action"`
}

// limitedRunner is implemented by the concrete Lore CLI adapter. Tests and
// callers that only implement LoreCLI fall back to Run and its default output
// limit.
type limitedRunner interface {
	RunLimited(ctx context.Context, dir string, offline bool, limit int, args ...string) (string, error)
}

func (s *Server) getCompare(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	callerID, ok := s.caller(w, r, false)
	if !ok {
		return
	}
	repoID := r.PathValue("repo_id")
	if !isUUID(repoID) {
		fail(w, r, http.StatusUnprocessableEntity, "invalid repository ID")
		return
	}
	if !s.requireLore(w, r) {
		return
	}
	repo, err := s.repositoryForView(r.Context(), repoID, callerID)
	if err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return
	}
	workspace, err := s.repositoryWorkspace(r.Context(), repo)
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "invalid repository storage path")
		return
	}

	base := strings.TrimSpace(r.URL.Query().Get("base"))
	head := strings.TrimSpace(r.URL.Query().Get("head"))
	if !isRevisionHash(base) {
		fail(w, r, http.StatusUnprocessableEntity, "invalid base revision")
		return
	}
	if head != "" && !isRevisionHash(head) {
		fail(w, r, http.StatusUnprocessableEntity, "invalid head revision")
		return
	}

	s.syncFromRemote(r.Context(), workspace, callerID)
	if head == "" {
		head = s.resolveRevision(r.Context(), workspace, callerID, "")
		if head == "" {
			fail(w, r, http.StatusConflict, "no revision available to compare")
			return
		}
	}
	if base == head {
		writeJSON(w, http.StatusOK, compareResponse{RepositoryID: repoID, Base: base, Head: head, Files: []compareFileResponse{}})
		return
	}

	events, err := s.diffEvents(r.Context(), workspace, callerID, base, head)
	if err != nil {
		api := loreFailure(err)
		if errors.Is(err, lore.ErrOutputLimit) {
			api = &apiError{status: http.StatusRequestEntityTooLarge, message: "comparison is too large to render"}
		}
		fail(w, r, api.status, api.message)
		return
	}

	includeReviewHunks := r.URL.Query().Get("review_hunks") == "true"
	writeJSON(w, http.StatusOK, s.comparison(r.Context(), workspace, callerID, repoID, base, head, events, includeReviewHunks))
}

func (s *Server) comparison(ctx context.Context, workspace, callerID, repoID, base, head string, events []loreEvent, includeReviewHunks bool) compareResponse {
	files := make([]compareFileResponse, 0)
	totalAdditions, totalDeletions := 0, 0
	review := callerID != "" && includeReviewHunks
	limits := s.configuration.DiffDisplayLimits()
	filesChanged, shownLines := 0, 0
	var previousPaths map[string]string
	movesLoaded := false
	var reviewPaths []string
	for _, event := range events {
		if event.TagName != "fileDiff" {
			continue
		}
		var diff loreFileDiff
		if err := json.Unmarshal(event.Data, &diff); err != nil || diff.Path == "" {
			continue
		}
		filesChanged++
		additions, deletions := patchStats(diff.Patch)
		totalAdditions += additions
		totalDeletions += deletions
		// Review-file verification is independent of display settings. Keep the
		// existing full-file index (or its oversize sentinel), not a subset.
		if review && len(reviewPaths) <= reviewFilesCachePaths {
			reviewPaths = append(reviewPaths, diff.Path)
		}
		if limits.Files > 0 && len(files) >= limits.Files {
			continue
		}

		if diff.Action == "move" && !movesLoaded {
			previousPaths = s.comparisonMovePaths(ctx, workspace, callerID, base, head)
			movesLoaded = true
		}
		file := compareFileResponse{
			PreviousPath: previousPaths[diff.Path],
			Path:         diff.Path,
			Action:       diff.Action,
			Patch:        diff.Patch,
			Binary:       isBinaryPatch(diff.Patch),
			Additions:    additions,
			Deletions:    deletions,
		}
		if !file.Binary {
			lines := strings.Count(strings.TrimSuffix(file.Patch, "\n"), "\n")
			if file.Patch != "" {
				lines++
			}
			switch {
			case limits.PatchBytes > 0 && len(file.Patch) > limits.PatchBytes:
				file.PatchOmitted = "file_bytes"
			case limits.Lines > 0 && lines > limits.Lines-shownLines:
				file.PatchOmitted = "diff_lines"
			default:
				shownLines += lines
			}
			if file.PatchOmitted != "" {
				file.Patch = "" // do not return incomplete hunks or review anchors
			} else if includeReviewHunks {
				file.ReviewHunks = reviewHunkViews(file.Patch)
			}
		}
		files = append(files, file)
	}

	if review {
		s.reviewFiles.add(reviewFilesKey{repoID, base, head}, reviewPaths)
	}
	return compareResponse{
		RepositoryID: repoID,
		Base:         base,
		Head:         head,
		Files:        files,
		FilesChanged: filesChanged,
		FilesOmitted: filesChanged - len(files),
		Additions:    totalAdditions,
		Deletions:    totalDeletions,
	}
}

// Stock Lore fileDiff gives only a textual patch for moved files. Use
// revisionDiffFile's structured fromPath instead of parsing patch prose.
func (s *Server) comparisonMovePaths(ctx context.Context, workspace, user, base, head string) map[string]string {
	args := []string{"revision", "diff", base, "--target", head}
	events, err := s.runLoreLimited(ctx, workspace, user, true, args...)
	if err != nil && s.remote != "" {
		events, err = s.runLoreLimited(ctx, workspace, user, false, args...)
	}
	if err != nil {
		return nil
	}
	paths := map[string]string{}
	for _, event := range events {
		if event.TagName != "revisionDiffFile" {
			continue
		}
		var change struct {
			Path, FromPath, Action string
			OldIsFile, NewIsFile   int
		}
		if json.Unmarshal(event.Data, &change) != nil || change.Action != "move" ||
			change.OldIsFile != 1 || change.NewIsFile != 1 || change.Path == change.FromPath ||
			!validRepositoryPath(change.Path) || !validRepositoryPath(change.FromPath) ||
			(comparisonRasterMIME(change.Path) == "" && comparisonRasterMIME(change.FromPath) == "") {
			continue
		}
		if _, duplicate := paths[change.Path]; duplicate {
			paths[change.Path] = ""
		} else {
			paths[change.Path] = change.FromPath
		}
	}
	return paths
}

// diffEvents asks the official CLI for a two-way unified diff between two
// revisions. Local fragments normally cover recent history; a failed offline
// read is retried through the managed remote with the caller's credential.
func (s *Server) diffEvents(ctx context.Context, workspace, callerID, base, head string) ([]loreEvent, error) {
	args := []string{"diff", "--source", base, "--target", head}
	events, err := s.runLoreLimited(ctx, workspace, callerID, true, args...)
	if err == nil {
		return events, nil
	}
	if s.remote == "" {
		return nil, err
	}
	return s.runLoreLimited(ctx, workspace, callerID, false, args...)
}

func (s *Server) runLoreLimited(ctx context.Context, workspace, callerID string, offline bool, args ...string) ([]loreEvent, error) {
	if s.lore == nil {
		return nil, errLoreUnavailable
	}
	jsonArgs := make([]string, 0, len(args)+3)
	jsonArgs = append(jsonArgs, "--json")
	if !offline {
		token, err := s.accessToken(ctx, callerID)
		if err != nil {
			return nil, errors.New("native Lore credential unavailable")
		}
		if token != "" {
			jsonArgs = append(jsonArgs, "--access-token", token)
		}
	}
	jsonArgs = append(jsonArgs, args...)

	var stdout string
	var err error
	if runner, ok := s.lore.(limitedRunner); ok {
		stdout, err = runner.RunLimited(ctx, workspace, offline, maxCompareOutputBytes, jsonArgs...)
	} else {
		stdout, err = s.lore.Run(ctx, workspace, offline, jsonArgs...)
	}
	if err != nil {
		return nil, err
	}
	return parseLoreEvents(stdout), nil
}

func patchStats(patch string) (additions, deletions int) {
	for line := range strings.SplitSeq(patch, "\n") {
		if strings.HasPrefix(line, "+++") || strings.HasPrefix(line, "---") {
			continue
		}
		switch {
		case strings.HasPrefix(line, "+"):
			additions++
		case strings.HasPrefix(line, "-"):
			deletions++
		}
	}
	return additions, deletions
}

func isBinaryPatch(patch string) bool {
	return strings.TrimSpace(patch) == "Binary files differ"
}
