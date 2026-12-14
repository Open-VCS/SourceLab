package repoapi

import (
	"strings"

	"gorm.io/gorm"
)

// pinnedOwnerApprovalCoverage is intentionally not a merge gate on its own.
// The caller must obtain groups from the exact immutable target/source pair,
// verify the current write policy, and run the predicate in its reservation or
// publication transaction. This reuses current independent-review eligibility,
// but never carries an approval across source revisions for owner coverage.
func pinnedOwnerApprovalCoverage(tx *gorm.DB, pullID, repoID, base, head string, groups [][]string) (bool, error) {
	var exists bool
	if err := tx.Raw(`SELECT EXISTS(SELECT 1 FROM pull_requests
 WHERE id=? AND repository_id=? AND state='open' AND base_revision=? AND head_revision=?)`,
		pullID, repoID, base, head).Row().Scan(&exists); err != nil || !exists {
		return false, err
	}
	if len(groups) == 0 {
		return true, nil
	}
	// Use a correlated predicate to retain one SQL snapshot for all eligible
	// votes. Joining the exact pull uniquely also prevents cross-repo reviews.
	rows, err := tx.Raw(`SELECT DISTINCT LOWER(voter.username)
 FROM pull_requests
 JOIN pull_request_discussion vote ON vote.pull_request_id=pull_requests.id
 JOIN users voter ON voter.id=vote.author_id
 WHERE pull_requests.id=? AND pull_requests.repository_id=? AND pull_requests.state='open'
 AND pull_requests.base_revision=? AND pull_requests.head_revision=?
 AND EXISTS (SELECT 1 `+mergeRelevantReviews+` AND d.id=vote.id
  AND d.verdict='approve' AND d.head_revision=pull_requests.head_revision)`, pullID, repoID, base, head).Rows()
	if err != nil {
		return false, err
	}
	defer rows.Close()
	qualified := make(map[string]struct{})
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return false, err
		}
		qualified[name] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		return false, err
	}
	return coversCodeOwnerGroups(groups, qualified), nil
}

func coversCodeOwnerGroups(groups [][]string, qualified map[string]struct{}) bool {
	for _, group := range groups {
		covered := false
		for _, owner := range group {
			if _, yes := qualified[strings.ToLower(owner)]; yes {
				covered = true
				break
			}
		}
		if !covered {
			return false
		}
	}
	return true
}
