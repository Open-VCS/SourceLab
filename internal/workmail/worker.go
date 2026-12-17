package workmail

import (
	"context"
	"errors"
	"time"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/instancemail"
	"github.com/Open-VCS/SourceLab/internal/store"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

const (
	queued        = "queued"
	preparing     = "preparing"
	finalizing    = "acceptance_possible"
	accepted      = "accepted_by_relay"
	cancelled     = "cancelled"
	failed        = "failed"
	indeterminate = "indeterminate"
	expired       = "expired"

	instancePace  = 2
	recipientPace = 30
	leaseSeconds  = 30
	receiptDays   = 7
)

var retryDelay = [...]time.Duration{time.Minute, 5 * time.Minute, 30 * time.Minute, 2 * time.Hour}

type Worker struct {
	db     *gorm.DB
	config *instanceconfig.Manager
	now    func() time.Time
}

func NewWorker(db *gorm.DB, config *instanceconfig.Manager) Worker {
	return Worker{db: db, config: config, now: time.Now}
}

func (w Worker) Run(ctx context.Context, warning func()) {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for ctx.Err() == nil {
		for range 8 {
			ran, err := w.Once(ctx)
			if err != nil && ctx.Err() == nil && warning != nil {
				warning()
			}
			if err != nil || !ran || ctx.Err() != nil {
				break
			}
		}
		select {
		case <-tick.C:
		case <-ctx.Done():
		}
	}
}

func receipt(db *gorm.DB, row store.WorkEmailDelivery) *gorm.DB {
	return db.Model(&store.WorkEmailDelivery{}).
		Where("event_kind=? AND event_id=? AND user_id=?", row.EventKind, row.EventID, row.UserID)
}

func closeReceipt(db *gorm.DB, row store.WorkEmailDelivery, state string, now int64) error {
	return receipt(db, row).Where("state=? AND lease=?", row.State, row.Lease).Updates(map[string]any{
		"state": state, "finished_unix": now, "lease": "", "lease_until": 0,
	}).Error
}

// Advance only one expired record or purge one retained receipt per tick.
// A disappeared worker after the acceptance fence is not an ordinary retry.
func reap(db *gorm.DB, now int64) (bool, error) {
	var row store.WorkEmailDelivery
	cutoff := now - int64((receiptDays*24*time.Hour)/time.Second)
	err := db.Where("(state IN ? AND expires_unix<=? AND (state=? OR lease_until<=?)) OR (state=? AND lease_until<=?) OR (finished_unix>0 AND finished_unix<=?)",
		[]string{queued, preparing}, now, queued, now, finalizing, now, cutoff).
		Order("expires_unix, event_id, user_id").Take(&row).Error
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		return false, nil
	case err != nil:
		return false, err
	case row.FinishedUnix > 0:
		return true, receipt(db, row).Where("finished_unix=?", row.FinishedUnix).Delete(&store.WorkEmailDelivery{}).Error
	case row.State == finalizing:
		return true, closeReceipt(db, row, indeterminate, now)
	default:
		return true, closeReceipt(db, row, expired, now)
	}
}

func loadPace(db *gorm.DB, scope string) (store.WorkEmailPacing, error) {
	row := store.WorkEmailPacing{Scope: scope}
	if err := db.Clauses(clause.OnConflict{DoNothing: true}).Create(&row).Error; err != nil {
		return row, err
	}
	err := db.Clauses(clause.Locking{Strength: "UPDATE"}).Where("scope = ?", scope).Take(&row).Error
	return row, err
}

func (w Worker) claim(db *gorm.DB, row *store.WorkEmailDelivery, now int64) (bool, error) {
	var success bool
	err := db.Transaction(func(tx *gorm.DB) error {
		site, err := loadPace(tx, "instance")
		if err != nil {
			return err
		}
		if site.NextUnix > now {
			return nil
		}
		account, err := loadPace(tx, row.UserID)
		if err != nil {
			return err
		}
		state := receipt(tx, *row).Where("state=? AND lease=? AND attempts=? AND due_unix=? AND expires_unix>?",
			row.State, row.Lease, row.Attempts, row.DueUnix, now)
		if row.State == preparing {
			state = state.Where("lease_until<=?", now)
		}
		if row.Attempts > len(retryDelay) {
			return closeReceipt(tx, *row, failed, now)
		}
		if due := account.NextUnix; due > now {
			return state.Updates(map[string]any{"state": queued, "lease": "", "lease_until": 0, "due_unix": due}).Error
		}
		id, lease := row.MessageID, uuid.NewString()
		if id == "" {
			id = uuid.NewString()
		}
		progress := state.Updates(map[string]any{
			"state": preparing, "lease": lease, "lease_until": now + leaseSeconds, "message_id": id,
			"attempts": row.Attempts + 1,
		})
		if progress.Error != nil || progress.RowsAffected != 1 {
			return progress.Error
		}
		for _, window := range []struct {
			key     string
			seconds int64
		}{{site.Scope, instancePace}, {account.Scope, recipientPace}} {
			if err := tx.Model(&store.WorkEmailPacing{}).Where("scope=?", window.key).
				Update("next_unix", now+window.seconds).Error; err != nil {
				return err
			}
		}
		row.State, row.Lease, row.MessageID = preparing, lease, id
		row.LeaseUntil, row.Attempts = now+leaseSeconds, row.Attempts+1
		success = true
		return nil
	})
	return success, err
}

func recipientJoins(query *gorm.DB) *gorm.DB {
	return query.
		Joins("JOIN repositories r ON r.id=i.repository_id AND r.id=work_email_deliveries.repository_id").
		Joins("JOIN repository_watches w ON w.repository_id=r.id AND w.id=work_email_deliveries.watch_id AND w.user_id=work_email_deliveries.user_id").
		Joins("JOIN users u ON u.id=w.user_id").
		Joins("JOIN account_email_verifications v ON v.user_id=u.id AND v.generation=work_email_deliveries.email_generation").
		Joins("JOIN work_email_preferences p ON p.user_id=u.id AND p.event_kind=work_email_deliveries.event_kind AND p.generation=work_email_deliveries.preference_generation AND p.email_generation=v.generation").
		Where(eligibleIssue + " AND " + currentReadGrant())
}

func targetFor(db *gorm.DB, row store.WorkEmailDelivery, now int64) (mailbox, error) {
	var target mailbox
	err := recipientJoins(db.Table("work_email_deliveries").
		Joins("JOIN issues i ON i.id=work_email_deliveries.event_id")).
		Select("u.email, v.generation, v.address_digest, v.verified_unix").
		Where("work_email_deliveries.event_kind=? AND work_email_deliveries.event_id=? AND work_email_deliveries.user_id=? AND work_email_deliveries.state=? AND work_email_deliveries.lease=? AND work_email_deliveries.lease_until>? AND work_email_deliveries.expires_unix>?",
			row.EventKind, row.EventID, row.UserID, preparing, row.Lease, now, now).
		Take(&target).Error
	return target, err
}

func admitData(db *gorm.DB, row store.WorkEmailDelivery, target mailbox, now int64) (bool, error) {
	live := recipientJoins(db.Session(&gorm.Session{NewDB: true}).Table("issues i")).Select("1").
		Where("i.id=work_email_deliveries.event_id").
		Where("u.email=? AND v.address_digest=?", target.Email, target.AddressDigest)
	update := receipt(db, row).Where("state=? AND lease=? AND lease_until>? AND expires_unix>? AND EXISTS (?)",
		preparing, row.Lease, now, now, live).
		Update("state", finalizing)
	return update.RowsAffected == 1, update.Error
}

func requeue(db *gorm.DB, row store.WorkEmailDelivery, due int64, refund bool) error {
	values := map[string]any{"state": queued, "due_unix": due, "lease": "", "lease_until": 0}
	if refund {
		values["attempts"] = gorm.Expr("attempts - 1")
	}
	return receipt(db, row).Where("state=? AND lease=?", row.State, row.Lease).Updates(values).Error
}

// Once is intentionally a single unit of work, usable by the process loop
// and the restart/SMTP integration tests.
func (w Worker) Once(ctx context.Context) (bool, error) {
	if w.db == nil || w.config.ReadOnlyMode() {
		return false, nil
	}
	db := w.db.WithContext(ctx).Session(&gorm.Session{Logger: logger.Discard})
	now := w.now().Unix()
	if ran, err := reap(db, now); ran || err != nil {
		return ran, err
	}
	if PauseReason(w.config) != "" {
		return false, nil
	}
	var row store.WorkEmailDelivery
	err := db.Where("expires_unix>? AND ((state=? AND due_unix<=?) OR (state=? AND lease_until<=?))",
		now, queued, now, preparing, now).
		Order("due_unix, event_id, user_id").Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	own, err := w.claim(db, &row, now)
	if !own || err != nil {
		return false, err
	}
	return true, w.send(ctx, db, row)
}

func (w Worker) send(ctx context.Context, db *gorm.DB, row store.WorkEmailDelivery) error {
	now := w.now().Unix()
	target, err := targetFor(db, row, now)
	if errors.Is(err, gorm.ErrRecordNotFound) || err == nil && !target.verified() {
		return closeReceipt(db, row, cancelled, now)
	}
	if err != nil {
		return err
	}
	if PauseReason(w.config) != "" {
		return requeue(db, row, now, true)
	}
	settings := w.config.SMTPSettings()
	origin, _ := w.config.Value("server.public_url").(string)
	var fenceErr error
	paused := false
	out := instancemail.SendWatchedIssue(ctx, settings, target.Email, origin, row.MessageID, func() bool {
		paused = PauseReason(w.config) != "" || settings != w.config.SMTPSettings()
		if paused {
			return false
		}
		var granted bool
		granted, fenceErr = admitData(db, row, target, w.now().Unix())
		if granted {
			row.State = finalizing
		}
		return granted
	})
	if fenceErr != nil {
		return fenceErr
	}
	now = w.now().Unix()
	switch out {
	case instancemail.Accepted:
		return closeReceipt(db, row, accepted, now)
	case instancemail.Temporary:
		if row.Attempts <= len(retryDelay) {
			next := now + int64(retryDelay[row.Attempts-1]/time.Second)
			if next < row.ExpiresUnix {
				return requeue(db, row, next, false)
			}
			return closeReceipt(db, row, expired, now)
		}
		return closeReceipt(db, row, failed, now)
	case instancemail.Abandoned:
		if paused {
			return requeue(db, row, now, true)
		}
		return closeReceipt(db, row, cancelled, now)
	case instancemail.Indeterminate:
		return closeReceipt(db, row, indeterminate, now)
	default:
		return closeReceipt(db, row, failed, now)
	}
}
