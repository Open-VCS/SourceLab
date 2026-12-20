// Package mirrorjob owns durable scheduling and verified sync checkpoints.
// It deliberately stores credential references, not credential values.
package mirrorjob

import (
	"context"
	"errors"
	"time"

	"github.com/Open-VCS/SourceLab/internal/mirrorpolicy"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

const (
	MinInterval = time.Minute
	MaxInterval = 30 * 24 * time.Hour
	leaseTime   = 10 * time.Minute
)

var ErrLeaseLost = errors.New("mirror job lease no longer held")

type Job struct {
	ID           string `gorm:"size:36;primaryKey"`
	RepositoryID string `gorm:"size:36;not null;uniqueIndex:mirror_local_branch,priority:1"`
	LocalBranch  string `gorm:"size:255;not null;uniqueIndex:mirror_local_branch,priority:2"`
	Actor        string `gorm:"size:36;not null;default:''"`
	PeerKey      string `gorm:"size:64;not null;default:''"`
	// PeerRef identifies an operator-configured remote and credentials. No URL
	// or credential supplied by a repository user reaches this layer.
	PeerRef                  string                 `gorm:"size:128;not null"`
	PeerBranch               string                 `gorm:"size:255;not null"`
	Direction                mirrorpolicy.Direction `gorm:"size:16;not null"`
	Replay                   bool                   `gorm:"not null;default:false"`
	ReplayPeer               string                 `gorm:"size:128;not null;default:''"`
	ReplayCandidate          string                 `gorm:"size:128;not null;default:''"`
	ReplaySource             string                 `gorm:"size:128;not null;default:''"`
	ReplayDigest             string                 `gorm:"size:64;not null;default:''"`
	Overwrite                bool                   `gorm:"not null"`
	IntervalSeconds          int64                  `gorm:"not null"`
	Enabled                  bool                   `gorm:"not null;index:mirror_due,priority:1"`
	NextDue                  int64                  `gorm:"not null;index:mirror_due,priority:2"`
	LeaseUntil               int64                  `gorm:"not null;index:mirror_due,priority:3"`
	LeaseToken               string                 `gorm:"size:36;not null"`
	Status                   string                 `gorm:"size:48;not null"`
	LastRun                  int64                  `gorm:"not null"`
	Failures                 int                    `gorm:"not null"`
	CommonSnapshot           string                 `gorm:"size:64;not null"`
	AcceptedPullPeerSnapshot string                 `gorm:"size:64;not null;default:''"`
	CommonLocalRevision      string                 `gorm:"size:128;not null"`
	ReviewID                 string                 `gorm:"size:128;not null"`
	ReviewedPeerRevision     string                 `gorm:"size:128;not null"`
	IntentKey                string                 `gorm:"size:64;not null"`
	IntentLocal              string                 `gorm:"size:128;not null"`
	IntentPeerSnapshot       string                 `gorm:"size:64;not null;default:''"`
	IntentPeer               string                 `gorm:"size:128;not null"`

	// Separate review provenance from the last matching sync checkpoint.
	IntentPreviousReview       string `gorm:"size:36;not null;default:''"`
	IntentPreviousPeerSnapshot string `gorm:"size:64;not null;default:''"`
}

func (Job) TableName() string { return "repository_mirror_jobs" }

// Create registers a single branch pair. Callers must authorize repository
// administration and validate the peer reference before calling Create.
func Create(ctx context.Context, db *gorm.DB, job Job, now time.Time) (Job, error) {
	if job.RepositoryID == "" || job.LocalBranch == "" || job.PeerRef == "" || job.PeerBranch == "" ||
		len(job.RepositoryID) > 36 || len(job.LocalBranch) > 255 || len(job.PeerRef) > 128 || len(job.PeerBranch) > 255 ||
		job.IntervalSeconds < int64(MinInterval/time.Second) || job.IntervalSeconds > int64(MaxInterval/time.Second) {
		return Job{}, errors.New("invalid mirror job settings")
	}
	if _, err := mirrorpolicy.Plan(mirrorpolicy.Request{Direction: job.Direction, Overwrite: job.Overwrite}); err != nil {
		return Job{}, err
	}
	entry := Job{
		ID: uuid.NewString(), RepositoryID: job.RepositoryID, LocalBranch: job.LocalBranch, Actor: job.Actor, PeerKey: job.PeerKey,
		PeerRef: job.PeerRef, PeerBranch: job.PeerBranch, Direction: job.Direction, Replay: job.Replay, Overwrite: job.Overwrite,
		IntervalSeconds: job.IntervalSeconds, Enabled: job.Enabled, NextDue: now.Unix(), Status: "pending",
	}
	return entry, db.WithContext(ctx).Create(&entry).Error
}

// claim uses a conditional update as the lease boundary. Two workers may read
// the same due row, but only the winning worker receives its lease token.
func claim(ctx context.Context, db *gorm.DB, now time.Time, scopes ...func(*gorm.DB) *gorm.DB) (*Job, error) {
	q := db.WithContext(ctx)
	var job Job
	r := dueMirrors(q, now, scopes).Order("next_due, id").Limit(1).Find(&job)
	if r.Error != nil || r.RowsAffected == 0 {
		return nil, r.Error
	}
	return acquireDueMirror(q, job.ID, now, scopes)
}

func dueMirrors(db *gorm.DB, now time.Time, scopes []func(*gorm.DB) *gorm.DB) *gorm.DB {
	unix := now.Unix()
	return db.Where("enabled = ? AND next_due <= ? AND lease_until <= ?", true, unix, unix).Scopes(scopes...)
}

func acquireDueMirror(db *gorm.DB, id string, now time.Time, scopes []func(*gorm.DB) *gorm.DB) (*Job, error) {
	token := uuid.NewString()
	until := now.Add(leaseTime).Unix()
	r := dueMirrors(db.Model(&Job{}).Where("id = ?", id), now, scopes).
		Updates(map[string]any{"lease_until": until, "lease_token": token})
	if r.Error != nil || r.RowsAffected == 0 {
		return nil, r.Error
	}
	// Read the leased row again, so configuration or checkpoints changed
	// between selection and acquisition cannot be used for this run.
	var job Job
	if err := db.Where("id = ? AND lease_token = ?", id, token).Take(&job).Error; err != nil {
		return nil, err
	}
	return &job, nil
}

// mirrorRepositories resolves the current owning Team on every check. A
// personal repository (or a project with no Team) still has its own policy.
func mirrorRepositories(db *gorm.DB) *gorm.DB {
	return withMirrorTeam(db.Table("repositories r"))
}

func withMirrorTeam(db *gorm.DB) *gorm.DB {
	return db.Joins("LEFT JOIN projects p ON p.id = r.project_id").
		Joins("LEFT JOIN teams t ON t.id = p.team_id")
}

func withoutScopedPausedMirrors(db *gorm.DB) *gorm.DB {
	paused := mirrorRepositories(db.Session(&gorm.Session{NewDB: true})).Select("1").
		Where("r.id = repository_mirror_jobs.repository_id").
		Where("(r.pause_managed_mirrors = ? OR t.pause_managed_mirrors = ?)", true, true)
	return db.Where("NOT EXISTS (?)", paused)
}

// ScopedPause exposes the saved restrictions without interpreting instance
// policy, which is owned by the caller's authoritative configuration.
type ScopedPause struct {
	Team       bool
	Repository bool
}

func RepositoryPauseState(ctx context.Context, db *gorm.DB, repositoryID string) (ScopedPause, error) {
	var state ScopedPause
	err := mirrorRepositories(db.WithContext(ctx)).
		Select("COALESCE(t.pause_managed_mirrors, FALSE) AS team, r.pause_managed_mirrors AS repository").
		Where("r.id = ?", repositoryID).Take(&state).Error
	return state, err
}

func renewLease(ctx context.Context, db *gorm.DB, job Job, now time.Time) error {
	r := db.WithContext(ctx).Model(&Job{}).
		Where("id=? AND lease_token=? AND lease_until>?", job.ID, job.LeaseToken, now.Unix()).
		Update("lease_until", now.Add(leaseTime).Unix())
	if r.Error != nil {
		return r.Error
	}
	if r.RowsAffected != 1 {
		return ErrLeaseLost
	}
	return nil
}

// Release only this lease. If a worker already saved a recovery intent,
// leaving the row untouched preserves its proof for the next permitted run.
func releasePausedLease(ctx context.Context, db *gorm.DB, job Job) error {
	result := db.WithContext(ctx).Model(&Job{}).Where("id=? AND lease_token=?", job.ID, job.LeaseToken).
		Updates(map[string]any{"lease_token": "", "lease_until": 0})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrLeaseLost
	}
	return nil
}

func finish(ctx context.Context, db *gorm.DB, job Job, state checkpoint, now time.Time, failed bool) error {
	next := now.Add(time.Duration(job.IntervalSeconds) * time.Second)
	failures := 0
	if failed {
		failures = min(max(job.Failures, 0)+1, 10)
		delay := min(time.Minute<<(failures-1), time.Hour, time.Duration(job.IntervalSeconds)*time.Second)
		next = now.Add(delay)
	}
	r := db.WithContext(ctx).Model(&Job{}).
		Where("id = ? AND lease_token = ? AND lease_until > ?", job.ID, job.LeaseToken, now.Unix()).
		Updates(map[string]any{
			"lease_until": 0, "lease_token": "", "last_run": now.Unix(), "next_due": next.Unix(),
			"failures": failures, "status": state.status, "common_snapshot": state.commonSnapshot,
			"common_local_revision": state.commonLocal, "review_id": state.reviewID,
			"accepted_pull_peer_snapshot": state.acceptedPullPeer,
			"reviewed_peer_revision":      state.reviewedPeer,
			"intent_key":                  state.intentKey, "intent_local": state.intentLocal, "intent_peer": state.intentPeer,
			"intent_peer_snapshot":   state.intentPeerSnapshot,
			"intent_previous_review": state.previousReviewID, "intent_previous_peer_snapshot": state.previousPeerSnapshot,
			"replay_peer": state.replayPeer, "replay_candidate": state.replayCandidate, "replay_source": state.replaySource, "replay_digest": state.replayDigest,
		})
	if r.Error != nil {
		return r.Error
	}
	if r.RowsAffected != 1 {
		return ErrLeaseLost
	}
	return nil
}

// ScheduleNow makes an enabled job due. An active job already satisfies the
// request; do not clear its lease or start concurrent work.
func ScheduleNow(ctx context.Context, db *gorm.DB, repoID, id string, now time.Time) (bool, error) {
	unix := now.Unix()
	r := db.WithContext(ctx).Model(&Job{}).Where(
		"repository_id = ? AND id = ? AND enabled = ? AND lease_until <= ? AND next_due > ?",
		repoID, id, true, unix, unix,
	).Update("next_due", unix)
	return r.RowsAffected == 1, r.Error
}

func saveIntent(ctx context.Context, db *gorm.DB, job Job, state checkpoint, now time.Time) error {
	res := db.WithContext(ctx).Model(&Job{}).
		Where("id = ? AND lease_token = ? AND lease_until > ? AND intent_key = ? AND review_id = ?",
			job.ID, job.LeaseToken, now.Unix(), job.IntentKey, job.ReviewID).
		Updates(map[string]any{"intent_key": state.intentKey, "intent_local": state.intentLocal, "intent_peer": state.intentPeer, "intent_peer_snapshot": state.intentPeerSnapshot,
			"review_id": state.reviewID, "reviewed_peer_revision": state.reviewedPeer,
			"intent_previous_review": state.previousReviewID, "intent_previous_peer_snapshot": state.previousPeerSnapshot,
			"replay_peer": state.replayPeer, "replay_candidate": state.replayCandidate, "replay_source": state.replaySource, "replay_digest": state.replayDigest})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != 1 {
		return ErrLeaseLost
	}
	return nil
}

// ResolutionRecord is committed in the same transaction as the SourceLab PR.
// It ensures a normal pull request cannot be substituted for a mirror review.
type ResolutionRecord struct {
	PullID       string `gorm:"size:36;primaryKey"`
	PeerRevision string `gorm:"size:128;not null"`
}

func (ResolutionRecord) TableName() string { return "mirror_resolution_reviews" }
