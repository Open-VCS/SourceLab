// Package pullversion records the exact Lore comparison pins observed by
// SourceLab. It does not copy revisions or modify native branches.
package pullversion

import (
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"gorm.io/gorm"
)

const (
	Opened        = "opened"
	Baseline      = "baseline"
	SourceUpdated = "source_updated"
	MirrorUpdated = "mirror_updated"
)

type Version struct {
	PullID     string `gorm:"column:pull_id;type:varchar(36);primaryKey" json:"-"`
	Number     int64  `gorm:"column:version_number;primaryKey;autoIncrement:false" json:"number"`
	Base       string `gorm:"column:base_revision;type:varchar(64);not null" json:"base_revision"`
	Head       string `gorm:"column:head_revision;type:varchar(64);not null" json:"head_revision"`
	Reason     string `gorm:"column:reason;type:varchar(24);not null" json:"reason"`
	RecordedAt string `gorm:"column:recorded_at;type:varchar(64);not null" json:"recorded_at"`
}

func (Version) TableName() string { return "pull_comparison_versions" }

func validPin(value string) bool {
	if len(value) != 64 || strings.Trim(value, "0") == "" {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

// ValidPins identifies distinct complete Lore pins, never raw branch labels
// or guessed history reconstructed from reviews.
func ValidPins(base, head string) bool {
	return !strings.EqualFold(base, head) && validPin(base) && validPin(head)
}

// Start must run inside the transaction that inserts the parent pull request.
func Start(tx *gorm.DB, pull, base, head, now string) error {
	return save(tx, Version{PullID: pull, Number: 1, Base: base, Head: head, Reason: Opened, RecordedAt: now})
}

// LimitError is an admission rejection, not a partial update or a prune.
type LimitError struct{ Limit int64 }

func (e *LimitError) Error() string {
	unit := "versions"
	if e.Limit == 1 {
		unit = "version"
	}
	return fmt.Sprintf("This pull request has reached the instance limit of %d diff %s. The existing revisions are unchanged. Ask an instance administrator to raise the limit.", e.Limit, unit)
}

// Advance runs only after the caller's successful compare-and-swap on the
// parent row, in that same transaction. The write serializes version numbering.
// Never discard legacy current pins if they predate version capture.
func Advance(tx *gorm.DB, pull, base, oldHead, newHead, reason, now string, limit int64) error {
	if strings.EqualFold(oldHead, newHead) {
		return nil
	}
	number, retainBaseline, err := advanceState(tx, pull, base, oldHead, limit)
	if err != nil {
		return err
	}
	if retainBaseline {
		if err := save(tx, Version{PullID: pull, Number: 1, Base: base, Head: oldHead, Reason: Baseline, RecordedAt: now}); err != nil {
			return err
		}
		number++
	}
	return save(tx, Version{PullID: pull, Number: number + 1, Base: base, Head: newHead, Reason: reason, RecordedAt: now})
}

// CheckAdvance performs non-mutating admission before an external native push.
// Advance rechecks the same limit inside the pin update transaction.
func CheckAdvance(db *gorm.DB, pull, base, oldHead string, limit int64) error {
	_, _, err := advanceState(db, pull, base, oldHead, limit)
	return err
}
func advanceState(db *gorm.DB, pull, base, oldHead string, limit int64) (int64, bool, error) {
	var number int64
	if err := db.Model(&Version{}).Select("COALESCE(MAX(version_number), 0)").Where("pull_id = ?", pull).Scan(&number).Error; err != nil {
		return 0, false, err
	}
	retain := number == 0 && ValidPins(base, oldHead)
	used := number
	if retain {
		used++
	}
	if limit > 0 && used >= limit {
		return 0, false, &LimitError{Limit: limit}
	}
	return number, retain, nil
}

func save(tx *gorm.DB, version Version) error {
	if !ValidPins(version.Base, version.Head) {
		return errors.New("invalid pull request comparison pins")
	}
	return tx.Create(&version).Error
}
