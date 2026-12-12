package repoapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/Open-VCS/VersionLab/internal/pullversion"
	"github.com/Open-VCS/VersionLab/internal/repositoryhook"
	"gorm.io/gorm"
)

// refreshPullSource changes only the reviewed source pin of an open
// ordinary PR. It never rebases, writes a native branch, or adjusts the target.
func (s *Server) refreshPullSource(w http.ResponseWriter, r *http.Request) {
	user, repo, pull, ok := s.pullForMerge(w, r)
	if !ok {
		return
	}
	var body struct {
		Head string `json:"head_revision"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil || !errors.Is(dec.Decode(new(any)), io.EOF) || !fullMergeHash(body.Head, 64) {
		fail(w, r, http.StatusBadRequest, "supply the displayed source revision")
		return
	}
	if pull.State != "open" || pull.MergeRevision != "" || pull.HeadRevision != body.Head ||
		!fullMergeHash(pull.BaseRevision, 64) || !fullMergeHash(pull.SourceBranchID, 32) ||
		!fullMergeHash(pull.TargetBranchID, 32) || strings.EqualFold(pull.SourceBranchID, pull.TargetBranchID) {
		fail(w, r, http.StatusConflict, "pull request state or pins changed; reload the pull request before refreshing")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	isMirror, err := s.isMirrorResolution(ctx, pull.ID)
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "could not verify the pull request type")
		return
	}
	if isMirror {
		fail(w, r, http.StatusConflict, "use the resolution branch refresh for mirror pull requests")
		return
	}
	if s.remote == "" || s.lore == nil || repo.LoreRepositoryID == nil || !validLoreRemoteName(repo.LoreRemoteName) {
		fail(w, r, http.StatusConflict, "refresh requires a managed native Lore repository")
		return
	}
	workspace, err := s.repositoryWorkspace(ctx, repo)
	if err != nil {
		fail(w, r, http.StatusConflict, "repository workspace unavailable")
		return
	}
	token, err := s.accessToken(ctx, user)
	if err != nil {
		fail(w, r, http.StatusServiceUnavailable, "native credential unavailable")
		return
	}
	target, err := s.actualMergeBranch(ctx, workspace, token, pull.TargetBranchID)
	if err != nil || !strings.EqualFold(target, pull.BaseRevision) {
		fail(w, r, http.StatusConflict, "target branch changed or could not be verified; open a pull request for the current revisions")
		return
	}
	head, err := s.actualMergeBranch(ctx, workspace, token, pull.SourceBranchID)
	if err != nil || strings.EqualFold(head, target) {
		fail(w, r, http.StatusConflict, "publish a new native commit to the source branch before refreshing")
		return
	}
	// Re-observing the currently pinned head is an idempotent no-op even
	// when the pull is at its configured version cap.
	if strings.EqualFold(head, pull.HeadRevision) {
		writeJSON(w, http.StatusOK, map[string]string{"head_revision": pull.HeadRevision})
		return
	}
	events, err := s.mergeLore(ctx, workspace, token, false, "--remote", "history", "--revision", pull.SourceBranchID+"@"+head, "--only-branch", "100")
	if err != nil || !mirrorDescends(events, head, pull.HeadRevision) {
		fail(w, r, http.StatusConflict, "could not verify continuous history from the previous source revision")
		return
	}
	commitCount, err := s.verifyPullCommitPolicy(ctx, workspace, token, repo, pull.BaseRevision, head)
	if err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return
	}
	// Verify both tips once more immediately before the SQL compare-and-set.
	// A native push after this observation can make these pins stale again;
	// the existing merge fencing will independently refuse stale pins.
	verifiedHead, headErr := s.actualMergeBranch(ctx, workspace, token, pull.SourceBranchID)
	verifiedTarget, targetErr := s.actualMergeBranch(ctx, workspace, token, pull.TargetBranchID)
	if headErr != nil || targetErr != nil || !strings.EqualFold(head, verifiedHead) || !strings.EqualFold(target, verifiedTarget) {
		fail(w, r, http.StatusConflict, "a native branch moved during refresh; check again")
		return
	}
	sendWebhook := s.nativePullHooks(ctx, repo)
	err = s.orm.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := commitCount.permit(s.configuration.PullMaxCommits()); err != nil {
			return err
		}
		now := nowTimestamp()
		result := tx.Exec(`UPDATE pull_requests SET head_revision=?, source_refreshed=TRUE, updated_at=?
		WHERE id=? AND repository_id=? AND state='open' AND base_revision=? AND head_revision=?
		AND source_branch_id=? AND target_branch_id=? AND COALESCE(merge_revision,'')=''
		AND NOT EXISTS (SELECT 1 FROM mirror_resolution_reviews mr WHERE mr.pull_id=pull_requests.id)
		AND `+mergeRepoPermission, head, now, pull.ID, repo.ID, pull.BaseRevision, pull.HeadRevision,
			pull.SourceBranchID, pull.TargetBranchID, user)

		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return &apiError{http.StatusConflict, "pull request state, permission or pins changed before refresh"}
		}
		if err := pullversion.Advance(tx, pull.ID, pull.BaseRevision, pull.HeadRevision, head, pullversion.SourceUpdated, now, s.configuration.PullMaxComparisonVersions()); err != nil {
			return err
		}
		if !sendWebhook {
			return nil
		}
		var draft bool
		if err := tx.Raw("SELECT draft FROM pull_requests WHERE id=?", pull.ID).Row().Scan(&draft); err != nil {
			return err
		}
		return s.enqueuePullWebhook(tx, repo, repositoryhook.PullSourceUpdated, repositoryhook.Pull{
			ID: pull.ID, Draft: draft, SourceBranchID: pull.SourceBranchID, SourceRevision: head, TargetBranchID: pull.TargetBranchID,
			TargetRevision: pull.BaseRevision, PreviousSourceRevision: pull.HeadRevision,
		})
	})
	if err != nil {
		var response *apiError
		var limit *pullversion.LimitError
		if errors.As(err, &limit) {
			fail(w, r, http.StatusConflict, limit.Error())
		} else if errors.As(err, &response) {
			fail(w, r, response.status, response.message)
		} else {
			fail(w, r, http.StatusInternalServerError, "could not refresh the source revision")
		}
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Head string `json:"head_revision"`
	}{head})
}
