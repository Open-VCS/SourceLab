package issueapi

import (
	"errors"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ErrExactIssueNotFound also covers matching issues that have already been
// removed. It never reports where an issue under a different repository lives.
var ErrExactIssueNotFound = errNotFound

// CloseExactIssue changes only state and close timestamp. The caller holds
// repository moderation authority for the life of tx. No issue details leave
// this method, and a repeated close does not replace the original timestamp.
func CloseExactIssue(tx *gorm.DB, repoID, issueID string) (bool, error) {
	var issue issueRow
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("state").
		Where("repository_id = ? AND id = ?", repoID, issueID).Take(&issue).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, ErrExactIssueNotFound
	}
	if err != nil || issue.State == "closed" {
		return false, err
	}
	changed, err := writeIssueState(tx, repoID, issueID, "closed")
	return changed == 1, err
}

// DeleteExactIssue performs the same board and issue cleanup as normal deletion.
// The caller holds repository moderation authority for the life of tx.
func DeleteExactIssue(tx *gorm.DB, repoID, issueID string) error {
	return deleteIssueAndBoardCards(tx, repoID, issueID)
}
