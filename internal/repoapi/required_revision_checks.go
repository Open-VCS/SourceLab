package repoapi

import (
	"context"
	"fmt"
	"slices"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/revisionstatus"
)

// Evaluate all persisted scopes against the same locked pull and its exact pin.
const successfulRevisionReport = `report.repository_id = pull_requests.repository_id
 AND report.revision = pull_requests.head_revision AND report.state = 'success'`

const mergeRevisionPolicy = `NOT EXISTS (
 SELECT 1 FROM required_revision_checks required
 WHERE required.repository_id = pull_requests.repository_id AND NOT EXISTS (
  SELECT 1 FROM revision_status_reports report WHERE ` + successfulRevisionReport + `
   AND report.status_context = required.status_context
 )
) AND NOT EXISTS (
 SELECT 1 FROM repositories r JOIN projects p ON p.id = r.project_id
 JOIN team_required_revision_checks required ON required.team_id = p.team_id
 WHERE r.id = pull_requests.repository_id AND NOT EXISTS (
  SELECT 1 FROM revision_status_reports report WHERE ` + successfulRevisionReport + `
   AND report.status_context = required.status_context
 )
) AND (SELECT COUNT(*) FROM revision_status_reports report WHERE ` + successfulRevisionReport + `
 AND report.status_context IN ?) = ?`

// These arguments bind the live TOML/environment policy to each admission query.
func (s *Server) instanceRevisionCheckArgs() []any {
	contexts := instanceconfig.RequiredWebMergeChecks(s.configuration)
	return []any{contexts, len(contexts)}
}

type requiredRevisionCheck struct {
	Context string `gorm:"column:status_context"`
	State   string
}

type requiredCheckPolicy struct {
	Instance  []string `json:"instance"`
	Team      []string `json:"team"`
	Effective []string `json:"effective"`
}

func (s *Server) readRequiredCheckPolicy(ctx context.Context, repoID string) ([]string, requiredCheckPolicy, error) {
	var rows []struct {
		Context   string `gorm:"column:status_context"`
		TeamScope bool
	}
	err := s.orm.WithContext(ctx).Raw(`SELECT required.status_context, FALSE AS team_scope
  FROM required_revision_checks required WHERE required.repository_id = ?
  UNION ALL SELECT required.status_context, TRUE AS team_scope
  FROM repositories r JOIN projects p ON p.id = r.project_id
  JOIN team_required_revision_checks required ON required.team_id = p.team_id
  WHERE r.id = ? ORDER BY status_context`, repoID, repoID).Scan(&rows).Error
	local := []string{}
	policy := requiredCheckPolicy{Instance: append([]string{}, instanceconfig.RequiredWebMergeChecks(s.configuration)...), Team: []string{}}
	slices.Sort(policy.Instance)
	for _, row := range rows {
		if row.TeamScope {
			policy.Team = append(policy.Team, row.Context)
		} else {
			local = append(local, row.Context)
		}
	}
	policy.Effective = revisionstatus.UnionRequiredContexts(policy.Instance, policy.Team, local)
	return local, policy, err
}

func (s *Server) requiredRevisionChecks(ctx context.Context, repoID, revision string) ([]requiredRevisionCheck, error) {
	_, policy, err := s.readRequiredCheckPolicy(ctx, repoID)
	if err != nil || len(policy.Effective) == 0 {
		return nil, err
	}
	var reports []requiredRevisionCheck
	err = s.orm.WithContext(ctx).Raw(`SELECT status_context, state FROM revision_status_reports
  WHERE repository_id = ? AND revision = ? AND status_context IN ?`, repoID, revision, policy.Effective).Scan(&reports).Error
	if err != nil {
		return nil, err
	}
	states := make(map[string]string, len(reports))
	for _, report := range reports {
		states[report.Context] = report.State
	}
	checks := make([]requiredRevisionCheck, 0, len(policy.Effective))
	for _, name := range policy.Effective {
		checks = append(checks, requiredRevisionCheck{Context: name, State: states[name]})
	}
	return checks, nil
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
