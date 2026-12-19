package repositoryhook

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

const BranchTipChanged = "branch.tip_changed"
const maxBranches = 512

const (
	branchPollInterval = time.Minute
	branchHintCooldown = 3 * time.Second
)

type BranchTip struct {
	ID               string `json:"id"`
	Revision         string `json:"revision"`
	PreviousRevision string `json:"previous_revision"`
}
type Tip struct{ ID, Revision string }

type BranchSubscription struct {
	EndpointID   string `gorm:"primaryKey;size:36"`
	RepositoryID string `gorm:"not null;size:36;index"`
	NativeID     string `gorm:"not null;size:64;index"`
	ActorID      string `gorm:"not null;size:36"`
	Epoch        string `gorm:"not null;size:36"`
	Lease        string `gorm:"not null;size:36"`
	NextScan     int64  `gorm:"not null;index"`
	Baseline     string `gorm:"type:text;not null"`
}

func (BranchSubscription) TableName() string { return "repository_webhook_branch_subscriptions" }

var ErrBranchUnavailable = errors.New("native branch observation is unavailable for this repository")

type BranchFence func(context.Context, *gorm.DB, BranchSubscription) (bool, error)
type BranchReader func(context.Context, BranchSubscription) ([]Tip, error)

func (s *Service) ConfigureBranches(fence BranchFence, read BranchReader) {
	if s != nil {
		s.branchFence, s.branchRead = fence, read
	}
}
func (s *Service) AvailableEvents() []string {
	if s != nil && s.branchRead != nil {
		return SupportedEvents()
	}
	return []string{ReleasePublished, PullOpened, PullSourceUpdated}
}

func subscribed(values []string) bool {
	for _, v := range values {
		if v == BranchTipChanged {
			return true
		}
	}
	return false
}
func (s *Service) SetBranchSubscription(tx *gorm.DB, e Endpoint, actor, nativeID string, events []string) error {
	if !subscribed(events) {
		return tx.Delete(&BranchSubscription{}, "endpoint_id = ?", e.ID).Error
	}
	if s.branchRead == nil || !hexValue(nativeID, 32) {
		return ErrBranchUnavailable
	}
	var old BranchSubscription
	err := tx.Where("endpoint_id = ?", e.ID).Take(&old).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	if old.ActorID == actor && old.NativeID == nativeID && old.RepositoryID == e.RepositoryID {
		return nil
	}
	row := BranchSubscription{EndpointID: e.ID, RepositoryID: e.RepositoryID, NativeID: nativeID, ActorID: actor, Epoch: uuid.NewString(), Baseline: "{}"}
	return tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "endpoint_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"repository_id", "native_id", "actor_id", "epoch", "lease", "next_scan", "baseline"})}).Create(&row).Error
}
func hexValue(s string, n int) bool {
	if len(s) != n || s != strings.ToLower(s) {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

// ScanBranchOnce admits one due endpoint using an epoch+lease CAS. No user
// request, checkout, history walk or fragment fetch drives this observer.
func (s *Service) ScanBranchOnce(ctx context.Context) (bool, error) {
	if s == nil || s.branchRead == nil || s.branchFence == nil {
		return false, nil
	}
	db := s.db.WithContext(ctx).Session(&gorm.Session{Logger: logger.Discard})
	now := s.now().Unix()
	var sub BranchSubscription
	err := db.Where("next_scan <= ?", now).Order("next_scan, endpoint_id").Take(&sub).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	key := uuid.NewString()
	claimed := db.Model(&BranchSubscription{}).Where("endpoint_id=? AND epoch=? AND next_scan <= ?", sub.EndpointID, sub.Epoch, now).
		Updates(map[string]any{"next_scan": now + int64(branchPollInterval/time.Second), "lease": key})
	if claimed.Error != nil || claimed.RowsAffected != 1 {
		return false, claimed.Error
	}
	sub.Lease = key
	allowed, err := s.branchFence(ctx, db, sub)
	if err != nil {
		return true, err
	}
	if !allowed {
		return true, s.resetBranch(db, sub)
	}
	op, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	heads, err := s.branchRead(op, sub)
	if err != nil || op.Err() != nil {
		// A partial or unauthorized snapshot cannot replace a good baseline.
		return true, ErrBranchUnavailable
	}
	next := make(map[string]string, len(heads))
	if len(heads) > maxBranches {
		return true, errors.New("branch snapshot exceeded limits")
	}
	for _, head := range heads {
		if !hexValue(head.ID, 32) || !hexValue(head.Revision, 64) || strings.Trim(head.Revision, "0") == "" || next[head.ID] != "" {
			return true, errors.New("invalid branch snapshot")
		}
		next[head.ID] = head.Revision
	}
	sort.Slice(heads, func(i, j int) bool { return heads[i].ID < heads[j].ID })
	return true, db.Transaction(func(tx *gorm.DB) error {
		// Establish a consistent order with administration: repo first, endpoint next.
		if r := tx.Exec("UPDATE repositories SET id=id WHERE id=?", sub.RepositoryID); r.Error != nil {
			return r.Error
		}
		var cur BranchSubscription
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("endpoint_id=? AND epoch=? AND lease=?", sub.EndpointID, sub.Epoch, sub.Lease).Take(&cur).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		allowed, err := s.branchFence(ctx, tx, cur)
		if err != nil {
			return err
		}
		if !allowed {
			return s.resetBranch(tx, cur)
		}
		var previous map[string]string
		if len(cur.Baseline) > maxBranches*110 || json.Unmarshal([]byte(cur.Baseline), &previous) != nil {
			return errors.New("invalid saved branch baseline")
		}
		accepted, full := 0, false
		for _, head := range heads {
			if from := previous[head.ID]; hexValue(from, 64) && from != head.Revision {
				if full || accepted >= 20 {
					next[head.ID] = from
					continue
				}
				p := Payload{Event: BranchTipChanged, RepositoryID: cur.RepositoryID, NativeRepositoryID: cur.NativeID,
					Branch: &BranchTip{ID: head.ID, Revision: head.Revision, PreviousRevision: from}, BranchEpoch: cur.Epoch}
				if err := s.Enqueue(tx, p, cur.EndpointID); err != nil {
					if errors.Is(err, ErrCapacity) { // Keep the older tip until outbox capacity becomes available.
						full = true
						next[head.ID] = from
						continue
					}
					return err
				}
				accepted++
			}
		}
		raw, err := json.Marshal(next)
		if err != nil {
			return err
		}
		updates := map[string]any{"baseline": string(raw)}
		// A successful scan is now idle. Errors, capacity exhaustion and
		// revoked access keep the ordinary retry deadline; a hint must not
		// replace the in-flight lease or accelerate retries.
		if !full {
			updates["lease"] = ""
		}
		return tx.Model(&cur).Updates(updates).Error
	})
}

func (s *Service) resetBranch(db *gorm.DB, sub BranchSubscription) error {
	if sub.Baseline == "{}" {
		return nil
	}
	return db.Model(&BranchSubscription{}).Where("endpoint_id=? AND epoch=? AND lease=?", sub.EndpointID, sub.Epoch, sub.Lease).
		Updates(map[string]any{"baseline": "{}", "epoch": uuid.NewString()}).Error
}
func (s *Service) branchDeliveryAllowed(ctx context.Context, db *gorm.DB, e Endpoint, d Delivery) (bool, error) {
	if s.branchFence == nil || d.BranchEpoch == "" || !subscribed(eventNames(e.Subscriptions)) {
		return false, nil
	}
	var sub BranchSubscription
	err := db.Where("endpoint_id=? AND repository_id=? AND epoch=?", e.ID, e.RepositoryID, d.BranchEpoch).Take(&sub).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return s.branchFence(ctx, db, sub)
}

// NotifyNativePush only advances the next authorized observation. It never
// establishes a baseline or enqueues a delivery from the hint. The reader's
// authoritative API lists all tips for the subscribed repository.
func (s *Service) NotifyNativePush(ctx context.Context, nativeID, branchID string) {
	if s == nil || s.branchRead == nil || s.branchFence == nil || !hexValue(nativeID, 32) || !hexValue(branchID, 32) {
		return
	}
	now := s.now().Unix()
	cooldown := int64(branchHintCooldown / time.Second)
	// An idle subscription's next_scan is normally lastClaim + pollInterval.
	// After this reduction its deadline is at most now + cooldown, so repeated
	// hints cannot shorten it again. A push while a scan is active may be
	// missed; ordinary polling remains the recovery mechanism.
	distance := int64(branchPollInterval/time.Second) - cooldown
	sub := s.db.WithContext(ctx).Model(&BranchSubscription{}).Where("native_id = ? AND lease = ''", nativeID)
	r := sub.Session(&gorm.Session{}).Where("next_scan > ? AND next_scan <= ?", now+cooldown, now+int64(branchPollInterval/time.Second)).
		UpdateColumn("next_scan", gorm.Expr("CASE WHEN next_scan > ? THEN next_scan - ? ELSE ? END", now+distance, distance, now))
	if r.Error != nil {
		return
	}
	if r.RowsAffected == 0 {
		// Newly created and already-due subscriptions still deserve a wake.
		// Do not wake the observer for arbitrary non-subscribed repositories.
		var idle []string
		if err := sub.Where("next_scan <= ?", now+cooldown).Limit(1).Pluck("endpoint_id", &idle).Error; err != nil || len(idle) == 0 {
			return
		}
	}
	select {
	case s.branchWake <- struct{}{}:
	default:
	}
}

func (s *Service) RunBranchObserver(ctx context.Context, onError func()) {
	if s == nil || s.branchRead == nil {
		return
	}
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		wait := 10 * time.Second
		select {
		case <-ctx.Done():
			return
		case <-s.branchWake:
			// A just-scanned subscription may still be coalescing a burst.
			wait = branchHintCooldown
		case <-timer.C:
		}
		for i := 0; i < 2 && ctx.Err() == nil; i++ {
			worked, err := s.ScanBranchOnce(ctx)
			if err != nil && !errors.Is(err, ErrCapacity) && ctx.Err() == nil && onError != nil {
				onError()
			}
			if !worked {
				break
			}
		}
		timer.Reset(wait)
	}
}
