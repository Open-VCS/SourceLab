package repoapi

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Bound scratch subprocesses across the instance. This runs only on a pull
// detail request and never scans a repository's list of pull requests.
var conflictCheckSlots = make(chan struct{}, 2)

const maxConflictPaths = 30

type pullConflictResult struct {
	State            string   `json:"state"`
	BaseRevision     string   `json:"base_revision"`
	HeadRevision     string   `json:"head_revision"`
	Count            int      `json:"count"`
	Paths            []string `json:"paths"`
	Detail           string   `json:"detail"`
	AncestorRevision string   `json:"ancestor_revision,omitempty"`
	GraphPaths       []string `json:"graph_paths,omitempty"`
}

func (s *Server) pullConflictStatus(w http.ResponseWriter, r *http.Request) {
	user, repo, ok := s.workbenchRepo(w, r)
	if !ok {
		return
	}
	if user == "" {
		fail(w, r, http.StatusUnauthorized, "sign in to check pull request conflicts")
		return
	}
	id := r.PathValue("id")
	if !isUUID(id) || !repo.PullsEnabled {
		fail(w, r, http.StatusNotFound, "pull request not found")
		return
	}
	pull, found, err := s.readMergePull(r.Context(), repo.ID, id)
	if err != nil {
		fail(w, r, http.StatusServiceUnavailable, "could not load the pull request")
		return
	}
	if !found {
		fail(w, r, http.StatusNotFound, "pull request not found")
		return
	}
	result := s.checkPullConflicts(r.Context(), user, repo, pull)
	if result.State == "conflicting" || result.State == "clean" {
		// The native read can take longer than a normal page request. Do
		// not reveal paths after repository access was revoked mid-check.
		current, err := s.repositoryForView(r.Context(), repo.ID, user)
		if err != nil || !current.PullsEnabled {
			fail(w, r, http.StatusNotFound, "pull request not found")
			return
		}
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) checkPullConflicts(parent context.Context, user string, repo *repository, pull mergePullRecord) pullConflictResult {
	result := pullConflictResult{State: "unavailable", BaseRevision: pull.BaseRevision, HeadRevision: pull.HeadRevision,
		Paths: []string{}, Detail: "Lore could not verify file conflicts for this pull request."}
	if pull.State != "open" || repo.Archived || repo.ProvisioningState != "active" ||
		s.remote == "" || repo.LoreRepositoryID == nil || !validLoreRemoteName(repo.LoreRemoteName) ||
		!fullMergeHash(pull.SourceBranchID, 32) || !fullMergeHash(pull.TargetBranchID, 32) ||
		!fullMergeHash(pull.HeadRevision, 64) || !fullMergeHash(pull.BaseRevision, 64) ||
		strings.EqualFold(pull.SourceBranchID, pull.TargetBranchID) {
		result.Detail = "This pull request has no active managed Lore branches and revisions to check."
		return result
	}
	cli, ok := s.lore.(interface {
		RunMergePreflight(context.Context, string, string, string, string) (string, error)
	})
	if !ok {
		return result
	}
	select {
	case conflictCheckSlots <- struct{}{}:
		defer func() { <-conflictCheckSlots }()
	default:
		result.Detail = "Lore conflict checks are busy. Try again shortly."
		return result
	}
	ctx, cancel := context.WithTimeout(parent, 12*time.Second)
	defer cancel()
	token, err := s.accessToken(ctx, user)
	if err != nil {
		return result
	}
	staging, err := os.MkdirTemp(s.root, ".versionlab-conflict-")
	if err != nil {
		return result
	}
	defer os.RemoveAll(staging)
	dir := filepath.Join(staging, "bare")
	// No working files, local commit, remote push, or persistent merge state.
	// Do not cache whole repository contents. The store uses a small
	// compaction target for metadata, alongside the hard operation deadline.
	if err := s.runMirrorTransfer(ctx, staging, token, "clone", "--bare", "--max-size", "67108864",
		"--revision", pull.TargetBranchID+"@"+pull.BaseRevision, s.remoteURL(repo), dir); err != nil || !mergeCloneMatches(dir, repo) {
		return result
	}
	anchor, err := s.mergeLore(ctx, dir, "", true, "branch", "list")
	if err != nil || !hasMergeBranch(anchor, pull.TargetBranchID, pull.BaseRevision) {
		return result
	}
	checkHeads := func() string {
		source, sourceErr := s.actualMergeBranch(ctx, dir, token, pull.SourceBranchID)
		target, targetErr := s.actualMergeBranch(ctx, dir, token, pull.TargetBranchID)
		if (sourceErr == nil && !strings.EqualFold(source, pull.HeadRevision)) ||
			(targetErr == nil && !strings.EqualFold(target, pull.BaseRevision)) {
			return "stale"
		}
		if sourceErr != nil || targetErr != nil {
			return "unavailable"
		}
		return ""
	}
	stale := func() pullConflictResult {
		result.State, result.Detail = "stale", "A branch or pull request revision changed. Refresh the reviewed revisions before checking conflicts."
		return result
	}
	if status := checkHeads(); status != "" {
		if status == "stale" {
			return stale()
		}
		return result
	}
	raw, runErr := cli.RunMergePreflight(ctx, dir, token, pull.SourceBranchID, pull.TargetBranchID)
	latest, found, readErr := s.readMergePull(ctx, repo.ID, pull.ID)
	if readErr != nil || !found {
		return result
	}
	if latest.State != "open" || latest.SourceBranchID != pull.SourceBranchID || latest.TargetBranchID != pull.TargetBranchID ||
		latest.HeadRevision != pull.HeadRevision || latest.BaseRevision != pull.BaseRevision {
		return stale()
	}
	if status := checkHeads(); status != "" {
		if status == "stale" {
			return stale()
		}
		return result
	}
	if runErr != nil {
		return result
	}
	events := parseLoreEvents(raw)
	count, paths, verified := nativeConflictEvidence(events, pull)
	if !verified {
		return result
	}
	result.Count, result.Paths = count, paths
	if count > 0 {
		result.AncestorRevision, result.GraphPaths = nativeConflictGraphEvidence(events, paths)
		result.State, result.Detail = "conflicting", "Lore found conflicts when combining the reviewed source and target. Resolve them in Lore, then update the pull request."
	} else {
		result.State, result.Detail = "clean", "No unresolved file conflicts found between the reviewed revisions. Approval and other merge requirements still apply."
	}
	return result
}

func nativeConflictEvidence(events []loreEvent, pull mergePullRecord) (int, []string, bool) {
	var began, conflictBegan, conflictEnded, ended, complete bool
	count, reported := 0, 0
	paths := []string{}
	seen := map[string]bool{}
	for _, event := range events {
		if complete {
			break
		}
		switch event.TagName {
		case "branchDiffBegin":
			var data struct{ SourceBranch, SourceRevision, TargetBranch, TargetRevision string }
			if began || json.Unmarshal(event.Data, &data) != nil ||
				!strings.EqualFold(data.SourceBranch, pull.SourceBranchID) ||
				!strings.EqualFold(data.SourceRevision, pull.HeadRevision) ||
				!strings.EqualFold(data.TargetBranch, pull.TargetBranchID) ||
				!strings.EqualFold(data.TargetRevision, pull.BaseRevision) {
				return 0, nil, false
			}
			began = true
		case "branchDiffConflictBegin":
			var data struct{ ConflictsCount *int }
			if !began || conflictBegan || json.Unmarshal(event.Data, &data) != nil ||
				data.ConflictsCount == nil || *data.ConflictsCount < 0 {
				return 0, nil, false
			}
			conflictBegan, count = true, *data.ConflictsCount
		case "branchDiffConflict":
			var data struct {
				SourceChange, TargetChange struct{ Path string }
			}
			if !conflictBegan || conflictEnded || reported >= count || json.Unmarshal(event.Data, &data) != nil ||
				data.SourceChange.Path == "" || data.TargetChange.Path == "" {
				return 0, nil, false
			}
			reported++
			path := strings.TrimSuffix(data.SourceChange.Path, "/")
			if len(paths) < maxConflictPaths && validRepositoryPath(path) && !seen[path] {
				seen[path] = true
				paths = append(paths, path)
			}
		case "branchDiffConflictEnd":
			if !conflictBegan || conflictEnded || count != reported {
				return 0, nil, false
			}
			conflictEnded = true
		case "branchDiffEnd":
			if !conflictEnded || ended {
				return 0, nil, false
			}
			ended = true
		case "revisionCommitRevision":
			return 0, nil, false // A preflight must never commit a revision.
		case "complete":
			var data struct{ Status *int }
			if !ended || json.Unmarshal(event.Data, &data) != nil || data.Status == nil || *data.Status != 0 {
				return 0, nil, false
			}
			complete = true
		}
	}
	if !complete {
		return 0, nil, false
	}
	return count, paths, true
}

// Only advertise an ancestor for unrenamed Unreal files modified on both sides.
// Callers must first verify the complete native event stream and exact pins.
func nativeConflictGraphEvidence(events []loreEvent, paths []string) (string, []string) {
	var ancestor string
	var graphPaths []string
	seen := make(map[string]bool, len(paths))
	for _, path := range paths {
		seen[path] = true
	}
	for _, event := range events {
		switch event.TagName {
		case "branchDiffBegin":
			var data struct{ BaseRevision string }
			if json.Unmarshal(event.Data, &data) != nil || !fullMergeHash(data.BaseRevision, 64) {
				return "", nil
			}
			ancestor = data.BaseRevision
		case "branchDiffConflict":
			var data struct {
				SourceChange, TargetChange struct{ Action, Path, FromPath string }
			}
			if json.Unmarshal(event.Data, &data) != nil {
				continue
			}
			source, target := data.SourceChange, data.TargetChange
			lower := strings.ToLower(source.Path)
			if !seen[source.Path] || !(strings.HasSuffix(lower, ".uasset") || strings.HasSuffix(lower, ".umap")) ||
				source.Path != target.Path || source.Action != "keep" || target.Action != "keep" ||
				source.FromPath != "" || target.FromPath != "" {
				continue
			}
			delete(seen, source.Path)
			graphPaths = append(graphPaths, source.Path)
		}
	}
	if len(graphPaths) == 0 {
		return "", nil
	}
	return ancestor, graphPaths
}
