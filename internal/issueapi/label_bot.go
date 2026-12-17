package issueapi

import (
	"errors"
	"fmt"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// LockRepositoryLabel guards against concurrent deletion and verifies that an
// opted-in label actually belongs to the selected repository.
func LockRepositoryLabel(tx *gorm.DB, repo, label string) error {
	var row labelRow
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id").
		Where("repository_id = ? AND id = ?", repo, label).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return errNotFound
	}
	return err
}

func lockIssueForLabels(tx *gorm.DB, repo, issue string) error {
	var row issueRow
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id").
		Where("repository_id = ? AND id = ?", repo, issue).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return fmt.Errorf("%w: issue %s", errNotFound, issue)
	}
	return err
}

// AddBotIssueLabel is intentionally additive and exact. The caller must have
// already authorized a single bot, repository and label for this transaction.
// It never returns issue or label data or uses a human-account write principal.
func AddBotIssueLabel(tx *gorm.DB, repo, issue, label string) (bool, error) {
	if err := lockIssueForLabels(tx, repo, issue); err != nil {
		return false, err
	}
	if err := LockRepositoryLabel(tx, repo, label); err != nil {
		return false, err
	}
	var current issueLabelRow
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("issue_id = ? AND label_id = ?", issue, label).Take(&current).Error
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return false, err
	}
	return true, tx.Create(&issueLabelRow{IssueID: issue, LabelID: label}).Error
}
