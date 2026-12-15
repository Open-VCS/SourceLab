package repoapi

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/Open-VCS/SourceLab/internal/mergejob"
	"gorm.io/gorm"
)

const (
	mergeWaitingChecks = "waiting_checks"
	mergeWaitDeadline  = 24 * time.Hour
	mergeWaitPoll      = 15 * time.Second
	waitPending        = "pending"
	waitComplete       = "complete"
	waitChanged        = "changed"
	waitFailed         = "checks_failed"
)

func mergeCancellable(state string) bool {
	return state == "queued" || state == "preparing" || state == mergeWaitingChecks
}

// Bind the same actor, permission, exact pins, and review checks as ordinary
// queue admission. The only eligibility omitted is success of external checks.
func (s *Server) reviewAllowsCheckWait(tx *gorm.DB, j mergejob.Job, evidence ...codeOwnerEvidence) (bool, error) {
	var ok bool
	ownerSQL := ""
	args := s.queuedPolicyIdentityArgs(j)
	if len(evidence) > 0 {
		where, ownerArgs := s.codeOwnerCondition(evidence[0])
		ownerSQL = " AND " + where
		args = append(args, ownerArgs...)
	}
	err := tx.Raw("SELECT EXISTS (SELECT 1 FROM pull_requests WHERE "+eligibleQueuedPull+
		" AND COALESCE(merge_revision,'')='' AND "+queuedReviewPolicies+ownerSQL+")",
		args...).Row().Scan(&ok)
	return ok, err
}

func (s *Server) inspectCheckWait(tx *gorm.DB, j mergejob.Job) ([]requiredRevisionCheck, error) {
	// Use the same resolver with this transaction and the current live
	// configuration. No network calls or native credentials are needed here.
	scope := Server{orm: tx, configuration: s.configuration}
	return scope.requiredRevisionChecks(tx.Statement.Context, j.RepositoryID, j.Head)
}

func classifyWaitChecks(checks []requiredRevisionCheck) string {
	if len(checks) == 0 {
		return waitChanged
	}
	outcome := waitComplete
	for _, c := range checks {
		switch c.State {
		case "success":
		case "", "pending", "running":
			outcome = waitPending
		default:
			return waitFailed
		}
	}
	return outcome
}

func (s *Server) admitCheckWait(tx *gorm.DB, j *mergejob.Job, evidence ...codeOwnerEvidence) error {
	if !s.mergeQueueEnabled() {
		return errMergeJobConflict
	}
	allowed, err := s.reviewAllowsCheckWait(tx, *j, evidence...)
	if err != nil {
		return err
	}
	if !allowed {
		return errMergeJobConflict
	}
	checks, err := s.inspectCheckWait(tx, *j)
	if err != nil {
		return err
	}
	if classifyWaitChecks(checks) != waitPending {
		return errMergeJobConflict
	}
	names := make([]string, 0, len(checks))
	for _, c := range checks {
		names = append(names, c.Context)
	}
	encoded, err := json.Marshal(names)
	if err != nil {
		return err
	}
	j.WaitContexts = string(encoded)
	return nil
}

func frozenWaitContexts(j mergejob.Job) []string {
	var names []string
	if json.Unmarshal([]byte(j.WaitContexts), &names) != nil {
		return nil
	}
	return names
}

func (s *Server) waitCheckOutcome(tx *gorm.DB, j mergejob.Job) (string, error) {
	frozen := frozenWaitContexts(j)
	if len(frozen) == 0 {
		return waitChanged, nil
	}
	checks, err := s.inspectCheckWait(tx, j)
	if err != nil {
		return "", err
	}
	current := make([]string, 0, len(checks))
	for _, c := range checks {
		current = append(current, c.Context)
	}
	if !slices.Equal(frozen, current) {
		return waitChanged, nil
	}
	return classifyWaitChecks(checks), nil
}

// No native data is touched while waiting. Promotion reserves ordinary queue
// work only; the existing worker checks both live Lore pins before publishing.
func (s *Server) advanceCheckWait(ctx context.Context, j mergejob.Job, now time.Time) error {
	err := s.orm.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		pin := tx.Exec("UPDATE pull_requests SET id=id WHERE id=? AND repository_id=?", j.PullID, j.RepositoryID)
		if pin.Error != nil {
			return pin.Error
		}
		if now.Unix()-j.RequestedAt >= int64(mergeWaitDeadline.Seconds()) {
			return finishPrepublication(tx, j, "failed", "wait_expired")
		}
		if !s.mergeQueueEnabled() {
			return finishPrepublication(tx, j, "failed", waitChanged)
		}
		allowed, err := s.reviewAllowsCheckWait(tx, j)
		if err != nil {
			return err
		}
		if !allowed {
			return finishPrepublication(tx, j, "failed", waitChanged)
		}
		outcome, err := s.waitCheckOutcome(tx, j)
		if err != nil {
			return err
		}
		fields := map[string]any{}
		switch outcome {
		case waitPending:
			fields["next_at"] = now.Add(mergeWaitPoll).Unix()
		case waitComplete:
			fields["state"] = "queued"
		default:
			return finishPrepublication(tx, j, "failed", outcome)
		}
		return tx.Model(&mergejob.Job{}).Where("pull_id=? AND id=? AND state=? AND next_at=?", j.PullID, j.ID, mergeWaitingChecks, j.NextAt).Updates(fields).Error
	})
	if errors.Is(err, errMergeJobConflict) {
		return nil
	}
	return err
}
