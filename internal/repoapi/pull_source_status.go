package repoapi

import (
	"context"
	"net/http"
	"strings"
	"time"
)

// Opening a review must not queue behind builds, merges or other reviews.
// Saturated callers get an unavailable observation and can retry explicitly.
var pullSourceObservations = make(chan struct{}, 4)

type pullSourceObservation struct {
	State        string `json:"state"`
	HeadRevision string `json:"head_revision,omitempty"`
}

func (s *Server) pullSourceStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	user, ok := s.caller(w, r, true)
	if !ok {
		return
	}
	repoID, pullID := r.PathValue("repo_id"), r.PathValue("id")
	if !isUUID(repoID) || !isUUID(pullID) {
		fail(w, r, http.StatusNotFound, "pull request not found")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
	defer cancel()
	repo, err := s.repositoryForView(ctx, repoID, user)
	if err != nil {
		e := normalizeError(err)
		fail(w, r, e.status, e.message)
		return
	}
	pull, found, err := s.readMergePull(ctx, repoID, pullID)
	switch {
	case err != nil:
		fail(w, r, http.StatusServiceUnavailable, "could not check the pull request source")
		return
	case !found:
		fail(w, r, http.StatusNotFound, "pull request not found")
		return
	}
	reply := func(state string) {
		writeJSON(w, http.StatusOK, pullSourceObservation{State: state, HeadRevision: pull.HeadRevision})
	}
	if pull.State != "open" || !repo.PullsEnabled || repo.Archived || repo.ProvisioningState != "active" ||
		repo.LoreRepositoryID == nil || !validLoreRemoteName(repo.LoreRemoteName) ||
		!fullMergeHash(pull.HeadRevision, 64) || !fullMergeHash(pull.BaseRevision, 64) ||
		!fullMergeHash(pull.SourceBranchID, 32) || !fullMergeHash(pull.TargetBranchID, 32) ||
		strings.EqualFold(pull.SourceBranchID, pull.TargetBranchID) {
		reply("not_applicable")
		return
	}
	mirror, err := s.isMirrorResolution(ctx, pull.ID)
	if err != nil {
		reply("unavailable")
		return
	}
	if mirror {
		reply("not_applicable")
		return
	}

	// Use the same exact, scoped metadata read as native branch observation.
	// In particular, branch list and cached workspace tips can be stale.
	tokens, scoped := s.tokens.(branchReadTokens)
	cli, native := s.lore.(interface {
		RunWithAccessToken(context.Context, string, string, ...string) (string, error)
	})
	if s.remote == "" || !scoped || !native {
		reply("unavailable")
		return
	}
	select {
	case pullSourceObservations <- struct{}{}:
		defer func() { <-pullSourceObservations }()
	default:
		reply("unavailable")
		return
	}
	workspace, err := s.repositoryWorkspace(ctx, repo)
	if err != nil || !mergeCloneMatches(workspace, repo) {
		reply("unavailable")
		return
	}
	token, done, err := tokens.LoreBranchReadToken(ctx, user, repo.ID, *repo.LoreRepositoryID)
	if err != nil {
		reply("unavailable")
		return
	}
	defer done()
	id := strings.ToLower(pull.SourceBranchID)
	output, err := cli.RunWithAccessToken(ctx, workspace, token, "--json", "--no-block", "--no-gc", "--remote", "branch", "info", id)
	if err != nil {
		reply("unavailable")
		return
	}
	tip, err := confirmedBranchTip(parseLoreEvents(output), id)
	if err != nil || tip.Revision == "" {
		reply("unavailable")
		return
	}

	// Do not publish an observation made under revoked access or compare it
	// against a pin that another browser has already refreshed.
	if currentUser, err := s.userID(r.WithContext(ctx)); err != nil || currentUser != user {
		fail(w, r, http.StatusUnauthorized, "authentication required")
		return
	}
	currentRepo, err := s.repositoryForView(ctx, repoID, user)
	if err != nil {
		e := normalizeError(err)
		fail(w, r, e.status, e.message)
		return
	}
	current, found, err := s.readMergePull(ctx, repoID, pullID)
	if err != nil || !found || current.State != "open" || current.HeadRevision != pull.HeadRevision ||
		current.BaseRevision != pull.BaseRevision || current.SourceBranchID != pull.SourceBranchID ||
		current.TargetBranchID != pull.TargetBranchID || !currentRepo.PullsEnabled || currentRepo.Archived ||
		currentRepo.ProvisioningState != "active" || currentRepo.StorageID != repo.StorageID ||
		currentRepo.LoreRepositoryID == nil || *currentRepo.LoreRepositoryID != *repo.LoreRepositoryID ||
		currentRepo.LoreRemoteName != repo.LoreRemoteName {
		reply("unavailable")
		return
	}
	if strings.EqualFold(tip.Revision, pull.HeadRevision) {
		reply("current")
		return
	}
	reply("moved")
}
