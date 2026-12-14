package repoapi

import (
	"context"
	"errors"
	"fmt"

	"github.com/Open-VCS/SourceLab/internal/revisionstatus"
)

const maxRequiredRevisionChecks = 20

// Correlated with the locked PR row at claim and with its exact pins at final
// authorization. An absent report is never a success.
const mergeRevisionPolicy = `NOT EXISTS (
	SELECT 1 FROM required_revision_checks required
	WHERE required.repository_id = pull_requests.repository_id AND NOT EXISTS (
		SELECT 1 FROM revision_status_reports report
		WHERE report.repository_id = required.repository_id
		  AND report.status_context = required.status_context
		  AND report.revision = pull_requests.head_revision AND report.state = 'success'
	)
)`

type requiredRevisionCheck struct {
	Context string `gorm:"column:status_context"`
	State   string
}

func (s *Server) requiredRevisionChecks(ctx context.Context, repoID, revision string) ([]requiredRevisionCheck, error) {
	items := make([]requiredRevisionCheck, 0)
	err := s.orm.WithContext(ctx).Raw(`SELECT required.status_context, COALESCE(report.state, '') AS state
		FROM required_revision_checks required LEFT JOIN revision_status_reports report
		ON report.repository_id = required.repository_id AND report.status_context = required.status_context AND report.revision = ?
		WHERE required.repository_id = ? ORDER BY required.status_context`, revision, repoID).Scan(&items).Error
	return items, err
}

func validateRequiredRevisionChecks(contexts []string) error {
	if len(contexts) > maxRequiredRevisionChecks {
		return errors.New("at most 20 check contexts can be required")
	}
	seen := make(map[string]bool, len(contexts))
	for _, name := range contexts {
		if !revisionstatus.ValidContext(name) || seen[name] {
			return errors.New("check contexts must be unique valid lowercase revision status names")
		}
		seen[name] = true
	}
	return nil
}

func (s *Server) replaceRequiredRevisionChecks(ctx context.Context, repoID string, contexts []string) error {
	db := s.orm.WithContext(ctx)
	if err := db.Where("repository_id = ?", repoID).Delete(&revisionstatus.RequiredCheck{}).Error; err != nil {
		return err
	}
	if len(contexts) == 0 {
		return nil
	}
	models := make([]revisionstatus.RequiredCheck, 0, len(contexts))
	for _, name := range contexts {
		models = append(models, revisionstatus.RequiredCheck{RepositoryID: repoID, Context: name})
	}
	return db.Create(&models).Error
}

func (s *Server) revisionChecklistItem(ctx context.Context, repoID, revision string) mergeChecklistItem {
	const key = "required_revision_checks"
	list, err := s.requiredRevisionChecks(ctx, repoID, revision)
	if err != nil {
		return mergeCheck(key, checkUnavailable, "Required external checks could not be read.")
	}
	if len(list) == 0 {
		return mergeCheck(key, checkPassed, "No external checks are required for web merges.")
	}
	passed := 0
	var blocker, blockerState, result string
	for _, item := range list {
		state, status := "not reported", checkPending
		switch item.State {
		case "success":
			passed++
			continue
		case "pending", "running":
			state = item.State
		case "failure":
			state, status = "failed", checkFailed
		case "cancelled":
			state, status = "cancelled", checkFailed
		}
		// Show a failure before an unfinished check, retaining the stable
		// context order when blockers have the same severity.
		if blocker == "" || (status == checkFailed && result != checkFailed) {
			blocker, blockerState, result = item.Context, state, status
		}
	}
	if passed == len(list) {
		return mergeCheck(key, checkPassed, fmt.Sprintf("All %d required external checks passed for the pinned source revision.", passed))
	}
	return mergeCheck(key, result, fmt.Sprintf("%d of %d required external checks passed. %s: %s.", passed, len(list), blocker, blockerState))
}
