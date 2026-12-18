package repoapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/Open-VCS/SourceLab/internal/mirrorjob"
	"github.com/Open-VCS/SourceLab/internal/pullversion"
	"gorm.io/gorm"
)

func (s *Server) isMirrorResolution(ctx context.Context, pullID string) (bool, error) {
	var count int64
	result := s.orm.WithContext(ctx).Model(&mirrorjob.ResolutionRecord{}).Where("pull_id = ?", pullID).Count(&count)
	return count == 1, result.Error
}

// refreshMirrorResolution lets a contributor publish a native fix to the
// temporary branch and continue on the very same PR. It never advances refs,
// changes the peer pin, or carries approvals over to a new revision.
func (s *Server) refreshMirrorResolution(w http.ResponseWriter, r *http.Request) {
	s.refreshMirrorResolutionAt(w, r, "", mergePullRecord{})
}

// For the web editor, never label another writer's revision as the submitted resolution.
func (s *Server) refreshMirrorResolutionAt(w http.ResponseWriter, r *http.Request, expectedHead string, prior mergePullRecord) {
	user, repo, pull, ok := s.pullForMerge(w, r)
	if !ok {
		return
	}
	deny := func(status int, message string) {
		if expectedHead != "" {
			message = "The resolution was published to the temporary source branch. Reload the pull request and refresh the source pin before retrying. " + message
		}
		fail(w, r, status, message)
	}
	if expectedHead != "" && (pull.BaseRevision != prior.BaseRevision || pull.HeadRevision != prior.HeadRevision || pull.TargetBranchID != prior.TargetBranchID || pull.SourceBranchID != prior.SourceBranchID) {
		deny(http.StatusConflict, "The reviewed pins changed.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	resolution, err := s.isMirrorResolution(ctx, pull.ID)
	if err != nil {
		deny(http.StatusInternalServerError, "could not check resolution pull request")
		return
	}
	if !resolution || pull.State != "open" || pull.MergeRevision != "" {
		deny(http.StatusConflict, "only an open, unmerged mirror resolution can be refreshed")
		return
	}
	workspace, err := s.repositoryWorkspace(ctx, repo)
	if err != nil {
		deny(http.StatusConflict, "repository workspace unavailable")
		return
	}
	token, err := s.accessToken(ctx, user)
	if err != nil {
		deny(http.StatusServiceUnavailable, "native credential unavailable")
		return
	}
	target, err := s.mirrorBranchTip(ctx, workspace, token, pull.TargetBranchID)
	if err != nil || target != pull.BaseRevision {
		deny(http.StatusConflict, "mirror resolution target moved")
		return
	}
	head, err := s.mirrorBranchTip(ctx, workspace, token, pull.SourceBranchID)
	if err != nil || head == target {
		deny(http.StatusConflict, "publish a new native commit to the resolution branch before refreshing")
		return
	}
	if expectedHead != "" && head != expectedHead {
		deny(http.StatusConflict, "The temporary source changed after publishing. Recheck the branch before refreshing.")
		return
	}
	if head != pull.HeadRevision {
		// The native branch is not expected to be force-reset. Require a
		// continuous first-parent line from the earlier reviewed pin so this
		// cannot relabel an unrelated branch history as a mirror resolution.
		events, err := s.runMirrorLore(ctx, workspace, token, false, "--remote", "history", "--revision", pull.SourceBranchID+"@"+head, "--only-branch", "100")
		if err != nil || !mirrorDescends(events, head, pull.HeadRevision) {
			deny(http.StatusConflict, "the resolution must preserve the original temporary branch history")
			return
		}
		commitCount, err := s.verifyPullCommitPolicy(ctx, workspace, token, repo, pull.BaseRevision, head)
		if err != nil {
			api := normalizeError(err)
			deny(api.status, api.message)
			return
		}
		if commitCount.verified || expectedHead != "" {
			verifiedHead, headErr := s.mirrorBranchTip(ctx, workspace, token, pull.SourceBranchID)
			verifiedTarget, targetErr := s.mirrorBranchTip(ctx, workspace, token, pull.TargetBranchID)
			if headErr != nil || targetErr != nil || verifiedHead != head || verifiedTarget != target {
				deny(http.StatusConflict, "a native mirror branch moved during refresh; check again")
				return
			}
		}
		errChanged := errors.New("mirror resolution changed before it could be refreshed")
		err = s.orm.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			if err := s.admitPullCommitCount(tx, repo.ID, commitCount); err != nil {
				return err
			}
			now := nowTimestamp()
			result := tx.Exec(`UPDATE pull_requests SET head_revision=?, updated_at=? WHERE id=? AND repository_id=?
				AND state='open' AND base_revision=? AND head_revision=? AND COALESCE(merge_revision,'')=''
				AND EXISTS (SELECT 1 FROM mirror_resolution_reviews mr WHERE mr.pull_id=pull_requests.id)
				AND `+mergeRepoPermission, head, now, pull.ID, repo.ID, pull.BaseRevision, pull.HeadRevision, user)
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return errChanged
			}
			return pullversion.Advance(tx, pull.ID, pull.BaseRevision, pull.HeadRevision, head, pullversion.MirrorUpdated, now, s.configuration.PullMaxComparisonVersions())
		})
		if err != nil {
			var limit *pullversion.LimitError
			var response *apiError
			if errors.As(err, &response) {
				deny(response.status, response.message)
			} else if errors.As(err, &limit) {
				deny(http.StatusConflict, limit.Error())
			} else if errors.Is(err, errChanged) {
				deny(http.StatusConflict, errChanged.Error())
			} else {
				deny(http.StatusInternalServerError, "could not refresh mirror resolution comparison")
			}
			return
		}
	}
	pull.HeadRevision = head
	check, err := s.inspectPullMerge(ctx, user, repo, pull)
	if err != nil {
		fail(w, r, http.StatusServiceUnavailable, "refreshed the resolution, but could not verify readiness")
		return
	}
	check.status.HeadRevision = head
	writeJSON(w, http.StatusOK, check.status)
}

func mirrorDescends(events []loreEvent, head, older string) bool {
	cursor := head
	for _, ev := range events {
		if ev.TagName != "revisionHistoryEntry" {
			continue
		}
		var row struct {
			Revision string
			Parent   [2]string
		}
		if json.Unmarshal(ev.Data, &row) != nil || row.Revision != cursor {
			return false
		}
		if row.Revision == older {
			return true
		}
		cursor = row.Parent[0]
	}
	return false
}
