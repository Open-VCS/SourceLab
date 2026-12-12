package workfeed

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/Open-VCS/VersionLab/internal/repositoryacl"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	nativeBatch    = 4
	nativeRefresh  = 30 * time.Second
	nativeBudget   = 1500 * time.Millisecond
	MaxRemoteHeads = 512
)

// RemoteHead names a revision confirmed at an active remote branch head.
type RemoteHead struct {
	BranchID    string
	BranchLabel string
	Revision    string
}

// RemoteHeadReader reads through caller-specific native authorization. An
// error means the listing is not authoritative and cannot advance the baseline.
type RemoteHeadReader func(ctx context.Context, userID, repoID string) ([]RemoteHead, error)

type nativeCursor struct {
	RepositoryID string `gorm:"primaryKey;size:36"`
	LastAttempt  int64  `gorm:"not null;index"`
	Initialized  bool   `gorm:"not null"`
}

func (nativeCursor) TableName() string { return "work_lore_native_cursors" }

type nativeObserver struct {
	reader RemoteHeadReader
	active chan struct{}
}

// refresh is deliberately opportunistic and time-bounded. It is not an
// unattended poller, does not mint privileged credentials, and never turns a
// failed read, authorization request, or first-ever baseline into a push.
func (o nativeObserver) refresh(ctx context.Context, db *gorm.DB, caller string, now time.Time) {
	if o.reader == nil {
		return
	}
	select {
	case o.active <- struct{}{}:
		defer func() { <-o.active }()
	default:
		return
	}
	ctx, cancel := context.WithTimeout(ctx, nativeBudget)
	defer cancel()
	var ids []string
	cutoff := now.Add(-nativeRefresh).Unix()
	linked, args := repositoryacl.LinkedRead(caller)
	q := db.WithContext(ctx).Table("repositories r").
		Joins("LEFT JOIN work_lore_native_cursors c ON c.repository_id = r.id").
		Where("r.provisioning_state = 'active' AND "+linked, args...).
		Where("c.last_attempt IS NULL OR c.last_attempt <= ?", cutoff).
		Order("COALESCE(c.last_attempt, 0) ASC, r.id ASC").
		Limit(nativeBatch)
	if err := q.Pluck("r.id", &ids).Error; err != nil {
		return
	}
	var waiting sync.WaitGroup
	for _, id := range ids {
		waiting.Go(func() {
			lease, ok := claimNative(ctx, db, id, cutoff, now.Unix())
			if !ok {
				return
			}
			heads, err := o.reader(ctx, caller, id)
			if err != nil || len(heads) > MaxRemoteHeads || ctx.Err() != nil {
				return
			}
			_ = saveNative(ctx, db, lease, heads, now)
		})
	}
	waiting.Wait()
}

func claimNative(ctx context.Context, db *gorm.DB, id string, cutoff, now int64) (nativeCursor, bool) {
	db = db.WithContext(ctx)
	claim := nativeCursor{RepositoryID: id}
	created := db.Clauses(clause.OnConflict{DoNothing: true}).Create(&claim)
	if created.Error != nil {
		return nativeCursor{}, false
	}
	updated := db.Model(&nativeCursor{}).Where("repository_id = ? AND last_attempt <= ?", id, cutoff).Update("last_attempt", now)
	if updated.Error != nil || updated.RowsAffected != 1 {
		return nativeCursor{}, false
	}
	return claim, db.Where("repository_id = ? AND last_attempt = ?", id, now).Take(&claim).Error == nil
}

func saveNative(ctx context.Context, db *gorm.DB, lease nativeCursor, heads []RemoteHead, now time.Time) error {
	origin := "observed"
	if !lease.Initialized {
		origin = "baseline"
	}
	seen := make(map[string]struct{}, len(heads))
	rows := make([]LoreRevision, 0, len(heads))
	for _, head := range heads {
		hash := strings.ToLower(head.Revision)
		if !validRevision(hash) {
			return fmt.Errorf("invalid remote revision")
		}
		if _, ok := seen[hash]; ok {
			continue
		}
		seen[hash] = struct{}{}
		title := "Observed remote revision " + hash[:8]
		if label := strings.TrimSpace(head.BranchLabel); label != "" {
			title = revisionSubject("Remote "+label+" at "+hash[:8], title)
		}
		rows = append(rows, LoreRevision{ID: uuid.NewString(), RepositoryID: lease.RepositoryID, Revision: hash, Origin: origin, Title: title, OccurredAt: now.UTC().Format(time.RFC3339Nano)})
	}

	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Re-check the lease under the write lock; another replica may have
		// rotated the cursor if the client ignored the read deadline.
		var current nativeCursor
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("repository_id = ? AND last_attempt = ?", lease.RepositoryID, lease.LastAttempt).Take(&current).Error; err != nil {
			return err
		}
		if len(rows) > 0 {
			if err := tx.Clauses(ignoreRevisionDuplicate()).CreateInBatches(rows, 50).Error; err != nil {
				return err
			}
		}
		if !lease.Initialized {
			return tx.Model(&nativeCursor{}).Where("repository_id = ? AND last_attempt = ?", lease.RepositoryID, lease.LastAttempt).Update("initialized", true).Error
		}
		return nil
	})
}
