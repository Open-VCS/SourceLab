// Package overviewtraffic records opt-in aggregate web root-tree responses.
// It does not receive requests, credentials, or any visitor identifiers.
package overviewtraffic

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Open-VCS/SourceLab/internal/uuidutil"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

const (
	MaxRepositories = 128
	Days            = 14
	pendingLimit    = 2 * MaxRepositories
	// Keep reported counts integer-exact in JavaScript.
	maxReads = 1<<53 - 1
)

type Daily struct {
	RepositoryID string `gorm:"type:varchar(36);primaryKey"`
	DayUTC       int64  `gorm:"primaryKey;autoIncrement:false;index"`
	ReadCount    int64  `gorm:"not null"`
}

func (Daily) TableName() string { return "repository_overview_daily" }

// One writer fence serializes prune-and-increment across instances using the
// same database. A configuration change can therefore never grow the table
// beyond MaxRepositories*Days even while an older replica is shutting down.
type WriteFence struct {
	ID int `gorm:"primaryKey;autoIncrement:false"`
}

func (WriteFence) TableName() string { return "repository_overview_writer" }

type bucket struct {
	repo string
	day  int64
}

type Recorder struct {
	configured map[string]struct{}
	ids        []string
	paused     bool
	mu         sync.Mutex
	pending    map[bucket]int64
}

func ValidateRepositories(ids []string) error {
	if len(ids) > MaxRepositories {
		return errors.New("at most 128 repository UUIDs may be selected")
	}
	seen := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		if !uuidutil.ValidHyphenated(id) || id != strings.ToLower(id) {
			return errors.New("select repositories by lowercase SourceLab repository UUID")
		}
		if _, found := seen[id]; found {
			return errors.New("repository UUIDs must be unique")
		}
		seen[id] = struct{}{}
	}
	return nil
}

func New(ids []string, paused bool) *Recorder {
	r := &Recorder{configured: map[string]struct{}{}, paused: paused, pending: map[bucket]int64{}}
	// Invalid values cannot broaden collection if a caller bypasses normal
	// instance-config validation.
	if ValidateRepositories(ids) != nil {
		return r
	}
	r.ids = slices.Clone(ids)
	for _, id := range r.ids {
		r.configured[id] = struct{}{}
	}
	return r
}

func (r *Recorder) Selected(id string) bool {
	if r == nil {
		return false
	}
	_, ok := r.configured[id]
	return ok
}

func (r *Recorder) Recording(id string) bool { return r.Selected(id) && !r.paused }

func (r *Recorder) Interval() time.Duration {
	if len(r.ids) == 0 {
		return 24 * time.Hour
	}
	return time.Minute
}

func UTCDate(day int64) string { return time.Unix(day*86400, 0).UTC().Format(time.DateOnly) }

func UTCDay(t time.Time) int64 { return t.Unix() / 86400 }

func (r *Recorder) Record(id string, now time.Time) {
	if !r.Recording(id) {
		return
	}
	key := bucket{id, UTCDay(now)}
	r.mu.Lock()
	defer r.mu.Unlock()
	n := r.pending[key]
	if n == 0 && len(r.pending) >= pendingLimit {
		return
	}
	if n < maxReads {
		r.pending[key] = n + 1
	}
}

// Flush trades at most one interval of accepted-but-not-stored responses for
// bounded work. Failures, including indeterminate commit results, are not
// retried: repeating an uncertain commit could inflate retained counts.
func (r *Recorder) Flush(ctx context.Context, db *gorm.DB, now time.Time) error {
	if r.paused {
		return nil
	}
	r.mu.Lock()
	pending := r.pending
	r.pending = map[bucket]int64{}
	r.mu.Unlock()
	// The application lifecycle already reports a failed flush without
	// printing exact repository IDs or their private counts.
	db = db.Session(&gorm.Session{Logger: logger.Discard})
	today := UTCDay(now)
	oldest := today - Days + 1
	// With no configured repositories and no stored history, the default
	// deployment does not acquire a traffic write lock or create a fence row.
	if len(r.ids) == 0 {
		var exists int64
		if err := db.WithContext(ctx).Model(&Daily{}).Limit(1).Count(&exists).Error; err != nil || exists == 0 {
			return err
		}
	}
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.OnConflict{
			Columns: []clause.Column{{Name: "id"}}, DoUpdates: clause.AssignmentColumns([]string{"id"}),
		}).Create(&WriteFence{ID: 1}).Error; err != nil {
			return err
		}
		var active []string
		if len(r.ids) != 0 {
			if err := tx.Table("repositories").
				Where("id IN ? AND provisioning_state = 'active'", r.ids).Pluck("id", &active).Error; err != nil {
				return err
			}
		}
		if len(active) == 0 {
			return tx.Where("1 = 1").Delete(&Daily{}).Error
		}
		if err := tx.Where("day_utc < ? OR day_utc > ? OR repository_id NOT IN ?", oldest, today, active).Delete(&Daily{}).Error; err != nil {
			return err
		}
		for key, n := range pending {
			if key.day < oldest || key.day > today || !slices.Contains(active, key.repo) {
				continue
			}
			// GORM emits an engine-native conflict update. Bound the
			// addition before evaluating it; arithmetic near the API limit
			// must not overflow or yield imprecise browser totals.
			if err := tx.Clauses(clause.OnConflict{
				Columns: []clause.Column{{Name: "repository_id"}, {Name: "day_utc"}},
				DoUpdates: clause.Assignments(map[string]any{
					"read_count": gorm.Expr("CASE WHEN repository_overview_daily.read_count > ? THEN ? ELSE repository_overview_daily.read_count + ? END", maxReads-n, maxReads, n),
				}),
			}).Create(&Daily{RepositoryID: key.repo, DayUTC: key.day, ReadCount: n}).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
