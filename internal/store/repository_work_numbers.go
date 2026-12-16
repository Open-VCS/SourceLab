package store

import (
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"time"

	"gorm.io/gorm"
)

// RepositoryWorkKind identifies one of the two independent display sequences.
type RepositoryWorkKind uint8

const (
	IssueNumber RepositoryWorkKind = iota + 1
	PullRequestNumber

	// Keep numbers exact in browser JSON clients.
	maxRepositoryWorkNumber int64 = 1<<53 - 1
)

type workSequence struct{ table, counter string }

func sequenceFor(kind RepositoryWorkKind) (workSequence, bool) {
	switch kind {
	case IssueNumber:
		return workSequence{"issues", "last_issue_number"}, true
	case PullRequestNumber:
		return workSequence{"pull_requests", "last_pull_request_number"}, true
	default:
		return workSequence{}, false
	}
}

// ReserveRepositoryWorkNumber increments the durable high-water mark while
// holding the repository row lock. The caller must pass the transaction that
// creates the issue or pull request, so a failed write rolls back its reserve.
func ReserveRepositoryWorkNumber(tx *gorm.DB, repositoryID string, kind RepositoryWorkKind) (int64, error) {
	sequence, ok := sequenceFor(kind)
	if !ok {
		return 0, errors.New("unknown repository work sequence")
	}
	result := tx.Exec("UPDATE repositories SET "+sequence.counter+"="+sequence.counter+
		"+1 WHERE id=? AND "+sequence.counter+">=0 AND "+sequence.counter+"<?", repositoryID, maxRepositoryWorkNumber)
	if result.Error != nil {
		return 0, result.Error
	}
	if result.RowsAffected != 1 {
		return 0, errors.New("repository work number could not be reserved")
	}
	return readRepositoryWorkCounter(tx, repositoryID, sequence)
}

func readRepositoryWorkCounter(db *gorm.DB, repositoryID string, sequence workSequence) (int64, error) {
	var counter int64
	err := db.Raw("SELECT "+sequence.counter+" FROM repositories WHERE id=?", repositoryID).Row().Scan(&counter)
	return counter, err
}

func backfillRepositoryWorkNumbers(db *gorm.DB) error {
	const batchSize = 128
	for _, kind := range []RepositoryWorkKind{IssueNumber, PullRequestNumber} {
		sequence, _ := sequenceFor(kind)
		after := ""
		for {
			var repositories []string
			err := db.Table(sequence.table+" AS work").
				Joins("JOIN repositories r ON r.id=work.repository_id").
				Where("work.repository_id>? AND (work.work_number IS NULL OR work.work_number>r."+sequence.counter+")", after).
				Distinct("work.repository_id").Order("work.repository_id").Limit(batchSize).
				Pluck("work.repository_id", &repositories).Error
			if err != nil {
				return err
			}
			if len(repositories) == 0 {
				break
			}
			for _, repositoryID := range repositories {
				if err := backfillOneWorkSequence(db, repositoryID, sequence); err != nil {
					return fmt.Errorf("%s sequence for repository %s: %w", sequence.table, repositoryID, err)
				}
				after = repositoryID
			}
		}
	}
	return nil
}

func backfillOneWorkSequence(db *gorm.DB, repositoryID string, sequence workSequence) error {
	return db.Transaction(func(tx *gorm.DB) error {
		// The no-op UPDATE obtains the same portable write lock as allocation,
		// including on SQLite. Read and assign only after obtaining it.
		if err := tx.Exec("UPDATE repositories SET "+sequence.counter+"="+sequence.counter+" WHERE id=?", repositoryID).Error; err != nil {
			return err
		}
		counter, err := readRepositoryWorkCounter(tx, repositoryID, sequence)
		if errors.Is(err, sql.ErrNoRows) {
			return nil // A removed repository has no visible work sequence.
		}
		if err != nil {
			return err
		}
		if counter < 0 || counter > maxRepositoryWorkNumber {
			return errors.New("invalid repository work sequence")
		}
		// Repair an older or restored high-water mark without moving it
		// backwards. Normal creation never derives a number from work rows.
		var assigned int64
		if err := tx.Raw("SELECT COALESCE(MAX(work_number),0) FROM "+sequence.table+" WHERE repository_id=?", repositoryID).Row().Scan(&assigned); err != nil {
			return err
		}
		next := max(counter, assigned)
		if next > maxRepositoryWorkNumber {
			return errors.New("invalid assigned repository work number")
		}

		type legacyWork struct {
			ID, CreatedAt string
			instant       time.Time
			validTime     bool
		}
		var pending []legacyWork
		if err := tx.Table(sequence.table).Select("id", "created_at").
			Where("repository_id=? AND work_number IS NULL", repositoryID).Find(&pending).Error; err != nil {
			return err
		}
		for i := range pending {
			instant, err := time.Parse(time.RFC3339Nano, pending[i].CreatedAt)
			pending[i].instant, pending[i].validTime = instant, err == nil
		}
		// Compare instants, not RFC3339 text: fractional seconds and offsets
		// do not sort chronologically as raw strings. Old unparsable timestamps
		// follow valid instants in deterministic stored text and UUID order.
		sort.Slice(pending, func(i, j int) bool {
			a, b := pending[i], pending[j]
			if a.validTime != b.validTime {
				return a.validTime
			}
			if a.validTime && !a.instant.Equal(b.instant) {
				return a.instant.Before(b.instant)
			}
			if !a.validTime && a.CreatedAt != b.CreatedAt {
				return a.CreatedAt < b.CreatedAt
			}
			return a.ID < b.ID
		})

		for _, row := range pending {
			if next == maxRepositoryWorkNumber {
				return errors.New("repository work sequence exhausted")
			}
			result := tx.Exec("UPDATE "+sequence.table+" SET work_number=? WHERE id=? AND repository_id=? AND work_number IS NULL", next+1, row.ID, repositoryID)
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected == 1 {
				next++
			}
		}
		if next == counter {
			return nil
		}
		return tx.Exec("UPDATE repositories SET "+sequence.counter+"=? WHERE id=?", next, repositoryID).Error
	})
}
