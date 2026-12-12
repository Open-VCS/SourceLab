package repoapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/Open-VCS/VersionLab/internal/mirrorjob"
	"github.com/Open-VCS/VersionLab/internal/pullversion"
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
	user, repo, pull, ok := s.pullForMerge(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	resolution, err := s.isMirrorResolution(ctx, pull.ID)
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "could not check resolution pull request")
		return
	}
	if !resolution || pull.State != "open" || pull.MergeRevision != "" {
		fail(w, r, http.StatusConflict, "only an open, unmerged mirror resolution can be refreshed")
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
	target, err := s.mirrorBranchTip(ctx, workspace, token, pull.TargetBranchID)
	if err != nil || target != pull.BaseRevision {
		fail(w, r, http.StatusConflict, "mirror resolution target moved")
		return
	}
	head, err := s.mirrorBranchTip(ctx, workspace, token, pull.SourceBranchID)
	if err != nil || head == target {
		fail(w, r, http.StatusConflict, "publish a new native commit to the resolution branch before refreshing")
		return
	}
	if head != pull.HeadRevision {
		// The native branch is not expected to be force-reset. Require a
		// continuous first-parent line from the earlier reviewed pin so this
		// cannot relabel an unrelated branch history as a mirror resolution.
		events, err := s.runMirrorLore(ctx, workspace, token, false, "--remote", "history", "--revision", pull.SourceBranchID+"@"+head, "--only-branch", "100")
		if err != nil || !mirrorDescends(events, head, pull.HeadRevision) {
			fail(w, r, http.StatusConflict, "the resolution must preserve the original temporary branch history")
			return
		}
		commitCount, err := s.verifyPullCommitPolicy(ctx, workspace, token, repo, pull.BaseRevision, head)
		if err != nil {
			api := normalizeError(err)
			fail(w, r, api.status, api.message)
			return
		}
		if commitCount.verified {
			verifiedHead, headErr := s.mirrorBranchTip(ctx, workspace, token, pull.SourceBranchID)
			verifiedTarget, targetErr := s.mirrorBranchTip(ctx, workspace, token, pull.TargetBranchID)
			if headErr != nil || targetErr != nil || verifiedHead != head || verifiedTarget != target {
				fail(w, r, http.StatusConflict, "a native mirror branch moved during refresh; check again")
				return
			}
		}
		errChanged := errors.New("mirror resolution changed before it could be refreshed")
		err = s.orm.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			if err := commitCount.permit(s.configuration.PullMaxCommits()); err != nil {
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
				fail(w, r, response.status, response.message)
			} else if errors.As(err, &limit) {
				fail(w, r, http.StatusConflict, limit.Error())
			} else if errors.Is(err, errChanged) {
				fail(w, r, http.StatusConflict, errChanged.Error())
			} else {
				fail(w, r, http.StatusInternalServerError, "could not refresh mirror resolution comparison")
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
