package mirrorjob

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"syscall"
	"time"

	"github.com/Open-VCS/SourceLab/internal/mirrorbridge"
	"github.com/Open-VCS/SourceLab/internal/mirrorpolicy"
	"gorm.io/gorm"
)

var (
	ErrReviewCommitPolicy     = errors.New("mirror resolution pull request blocked by pull request commit policy")
	ErrLocalTipUnavailable    = errors.New("SourceLab mirror branch tip unavailable")
	ErrLocalCheckoutFailed    = errors.New("SourceLab mirror checkout could not be opened")
	ErrLocalManifestFailed    = errors.New("SourceLab mirror could not verify pinned tree metadata")
	ErrLocalSnapshotFailed    = errors.New("SourceLab mirror could not read pinned snapshot")
	ErrLocalCandidateFailed   = errors.New("SourceLab mirror could not prepare a verified candidate")
	ErrLocalPushUnconfirmed   = errors.New("SourceLab mirror push did not confirm success")
	ErrLocalPublishUnverified = errors.New("SourceLab mirror could not verify the candidate on the branch")
	ErrLocalTargetMoved       = errors.New("SourceLab mirror target changed before push")
)

// Endpoint binds one configured branch to scoped credentials. A nil snapshot
// denotes a confirmed absent branch, not an authorization or transport error.
type Endpoint interface {
	Read(context.Context) (*mirrorbridge.Snapshot, error)
	// Publish must honor the exact target tip (empty means absent), respect
	// branch permissions, and never rewrite history, even with overwrite enabled.
	Publish(ctx context.Context, expected string, source mirrorbridge.Snapshot) (publishedRevision string, err error)
}

// Reviews must use the durable key for idempotent branch/PR creation, including
// a crash between creating the PR and recording it in the job. The adapter must
// verify the target still equals Local before creating a branch from CommonLocal.
type Reviews interface {
	Ensure(ctx context.Context, conflict Conflict) (review Review, err error)
	// Find returns a zero Review if the keyed PR does not already exist.
	Find(ctx context.Context, key string) (Review, error)
	// MergedRevision returns only a trusted merge result for this job's
	// resolution PR and its original target. An open or closed-unmerged PR
	// returns an empty revision.
	MergedRevision(ctx context.Context, reviewID string) (string, error)
	CanCreate(ctx context.Context) (bool, error)
	// SettleNative closes a review if the pinned files already match, or
	// records a proven native merge of the reviewed head when allowed.
	SettleNative(ctx context.Context, reviewID, localRevision string, match, allowNativeMerge bool) (bool, error)
}

type Review struct {
	ID string
	// PeerRevision is the tip the actual PR covers, even if Ensure reused one.
	PeerRevision string
}

type Conflict struct {
	Key                  string
	CommonLocal          string
	PreviousReviewID     string
	PreviousPeerSnapshot string
	Local, Peer          mirrorpolicy.Tip
	Incoming             mirrorbridge.Snapshot
	Direction            mirrorpolicy.Direction
}

type Session struct {
	Local, Peer Endpoint
	Reviews     Reviews
	Replay      *ReplayPipeline
	// ReplaceClosedReview confirms closure and returns an optional verified
	// imported baseline to carry forward. The closed review is never mutated.
	ReplaceClosedReview func(context.Context, Job, string) (closed bool, ancestorReview, ancestorSnapshot string, err error)
}

// ErrInstancePaused indicates that mirroring is paused by instance policy.
var ErrInstancePaused = errors.New("managed repository mirroring is paused by an instance administrator")

// ErrTeamPaused is independent of the instance policy and does not mutate jobs.
var ErrTeamPaused = errors.New("managed repository mirroring is paused by the owning Team")

var ErrRepositoryPaused = errors.New("managed mirroring is paused for this repository")

type Runner struct {
	DB   *gorm.DB
	Wake <-chan struct{}
	// Paused prevents due jobs being claimed without rewriting their schedules.
	Paused func() bool
	// RespectScopedPause checks restrictions in the application repository and Team schema.
	RespectScopedPause bool
	// Open must resolve a configured peer and recheck current repo/branch
	// permissions. The returned cleanup removes job-private workspaces.
	Open func(context.Context, Job) (session Session, cleanup func(), err error)
	// ReportFailure receives only a generated job ID, a fixed status, and an optional native staging error code.
	ReportFailure func(jobID, status string, nativeStage mirrorbridge.LoreStageDiagnostic)
	clock         func() time.Time
	heartbeat     time.Duration
}

type checkpoint struct {
	status, commonSnapshot, commonLocal, reviewID, reviewedPeer string
	intentKey, intentLocal, intentPeer, intentPeerSnapshot      string
	acceptedPullPeer                                            string
	previousReviewID, previousPeerSnapshot                      string
	replayPeer, replayCandidate, replaySource, replayDigest     string
}

func (r Runner) now() time.Time {
	if r.clock != nil {
		return r.clock()
	}
	return time.Now()
}

// ProcessDue runs one due job. Callers may run this on a timer, and an operator
// can request earlier scheduling without needing to execute it in an HTTP handler.
// Transport errors are stored as a fixed status, not as credential-bearing text.
func (r Runner) ProcessDue(ctx context.Context) (bool, error) {
	if r.DB == nil || r.Open == nil {
		return false, errors.New("mirror worker not configured")
	}
	if r.Paused != nil && r.Paused() {
		return false, nil
	}
	started := r.now()
	var scopes []func(*gorm.DB) *gorm.DB
	if r.RespectScopedPause {
		scopes = append(scopes, withoutScopedPausedMirrors)
	}
	job, err := claim(ctx, r.DB, started, scopes...)
	if err != nil || job == nil {
		return false, err
	}
	work, cancel := context.WithCancelCause(ctx)
	leaseDone := make(chan struct{})
	go func() {
		defer close(leaseDone)
		interval := r.heartbeat
		if interval <= 0 {
			interval = time.Minute
		}
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-work.Done():
				return
			case <-ticker.C:
				renewCtx, stop := context.WithTimeout(work, 5*time.Second)
				err := renewLease(renewCtx, r.DB, *job, r.now())
				stop()
				if err != nil && work.Err() == nil {
					cancel(ErrLeaseLost)
					return
				}
			}
		}
	}()
	state := checkpoint{
		status: "sync_failed", commonSnapshot: job.CommonSnapshot, commonLocal: job.CommonLocalRevision,
		reviewID: job.ReviewID, reviewedPeer: job.ReviewedPeerRevision,
		replayPeer: job.ReplayPeer, replayCandidate: job.ReplayCandidate, replaySource: job.ReplaySource, replayDigest: job.ReplayDigest,
		previousReviewID: job.IntentPreviousReview, previousPeerSnapshot: job.IntentPreviousPeerSnapshot,
		acceptedPullPeer: job.AcceptedPullPeerSnapshot, intentKey: job.IntentKey, intentLocal: job.IntentLocal, intentPeer: job.IntentPeer, intentPeerSnapshot: job.IntentPeerSnapshot,
	}
	mark := func(state checkpoint) error { return saveIntent(work, r.DB, *job, state, r.now()) }
	session, cleanup, runErr := r.Open(work, *job)
	if runErr == nil {
		state, runErr = execute(work, *job, session, state, mark)
	} else {
		state.status = "mirror_setup_failed"
	}
	switch {
	case errors.Is(runErr, ErrReviewCommitPolicy):
		state.status = "resolution_commit_policy"
	case errors.Is(runErr, ErrReplayDisabled):
		state.status = "replay_unavailable"
	case errors.Is(runErr, mirrorbridge.ErrLoreReplayEmpty):
		state.status = "replay_no_file_changes"
	case errors.Is(runErr, mirrorbridge.ErrPublicMirror):
		state.status = "network_policy_blocked"
	case errors.Is(runErr, mirrorbridge.ErrLFSOrigin):
		state.status = "lfs_origin_required"
		if phase, ok := errors.AsType[mirrorbridge.LFSOriginPhase](runErr); ok {
			switch phase {
			case mirrorbridge.LFSEndpointOrigin:
				state.status = "lfs_endpoint_origin_required"
			case mirrorbridge.LFSDownloadOrigin:
				state.status = "lfs_download_origin_required"
			case mirrorbridge.LFSUploadOrigin:
				state.status = "lfs_upload_origin_required"
			case mirrorbridge.LFSVerifyOrigin:
				state.status = "lfs_verify_origin_required"
			}
		}
	case errors.Is(runErr, mirrorbridge.ErrLFSTrackingRemoved):
		state.status = "lfs_tracking_removed"
	case errors.Is(runErr, mirrorbridge.ErrLFSPointer), errors.Is(runErr, mirrorbridge.ErrLFSMismatch), errors.Is(runErr, mirrorbridge.ErrLFSIntegrity):
		state.status = "lfs_object_invalid"
	case errors.Is(runErr, mirrorbridge.ErrLFSDNS):
		state.status = "lfs_dns_failed"
	case errors.Is(runErr, mirrorbridge.ErrLFSRemote):
		state.status = "lfs_transfer_failed"
	case errors.Is(runErr, mirrorbridge.ErrGitDNS):
		state.status = "git_dns_failed"
	case errors.Is(runErr, mirrorbridge.ErrGitTLS):
		state.status = "git_tls_failed"
	case errors.Is(runErr, mirrorbridge.ErrGitHTTPRejected):
		state.status = "git_http_rejected"
	case errors.Is(runErr, mirrorbridge.ErrGitRemoteTransfer):
		state.status = "git_https_failed"
	case errors.Is(runErr, mirrorbridge.ErrGitTreeUnsupported):
		state.status = "git_tree_unsupported"
	case errors.Is(runErr, ErrLocalTipUnavailable):
		state.status = "local_tip_unavailable"
	case errors.Is(runErr, ErrLocalCheckoutFailed):
		state.status = "local_checkout_failed"
	case errors.Is(runErr, mirrorbridge.ErrLoreDirectoryConflict):
		state.status = "local_empty_directory_conflict"
	case errors.Is(runErr, ErrLocalManifestFailed):
		switch {
		case errors.Is(runErr, mirrorbridge.ErrLoreManifestNode):
			state.status = "local_manifest_unsupported_node"
		case errors.Is(runErr, mirrorbridge.ErrLoreManifestPaths):
			state.status = "local_manifest_path_conflict"
		default:
			state.status = "local_manifest_failed"
		}
	case errors.Is(runErr, ErrLocalSnapshotFailed):
		state.status = "local_snapshot_failed"
	case errors.Is(runErr, ErrLocalCandidateFailed):
		switch {
		case errors.Is(runErr, mirrorbridge.ErrLoreCandidatePinned):
			state.status = "local_publish_candidate_pin_failed"
		case errors.Is(runErr, mirrorbridge.ErrLoreCandidateFiles):
			switch {
			case errors.Is(runErr, syscall.ENOSPC), errors.Is(runErr, syscall.EDQUOT):
				state.status = "local_publish_candidate_fs_full"
			case errors.Is(runErr, fs.ErrPermission), errors.Is(runErr, syscall.EROFS):
				state.status = "local_publish_candidate_fs_denied"
			default:
				state.status = "local_publish_candidate_fs_failed"
			}
		case errors.Is(runErr, mirrorbridge.ErrLoreCandidateStage):
			state.status = "local_publish_candidate_lore_stage_failed"
		case errors.Is(runErr, mirrorbridge.ErrLoreCandidateCommit):
			state.status = "local_publish_candidate_commit_failed"
		case errors.Is(runErr, mirrorbridge.ErrLoreCandidateVerify):
			state.status = "local_publish_candidate_verify_failed"
		default:
			state.status = "local_publish_candidate_failed"
		}
	case errors.Is(runErr, ErrLocalPushUnconfirmed):
		state.status = "local_publish_push_unconfirmed"
	case errors.Is(runErr, ErrLocalPublishUnverified):
		state.status = "local_publish_unverified"
	case errors.Is(runErr, ErrLocalTargetMoved):
		state.status = "tips_changed_during_sync"
	}
	if cleanup != nil {
		cleanup()
	}
	cancel(nil)
	<-leaseDone
	if errors.Is(context.Cause(work), ErrLeaseLost) {
		return true, ErrLeaseLost
	}
	// A service cancellation still releases the lease if the database is
	// reachable. If the process crashed, lease expiry makes the job recoverable.
	save, cancelSave := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancelSave()
	if errors.Is(runErr, ErrInstancePaused) || errors.Is(runErr, ErrTeamPaused) || errors.Is(runErr, ErrRepositoryPaused) {
		return true, releasePausedLease(save, r.DB, *job)
	}
	err = finish(save, r.DB, *job, state, r.now(), runErr != nil)
	if err == nil && runErr != nil && !errors.Is(runErr, context.Canceled) && r.ReportFailure != nil {
		r.ReportFailure(job.ID, state.status, mirrorbridge.StageDiagnostic(runErr))
	}
	return true, err
}

func read(ctx context.Context, endpoint Endpoint) (*mirrorbridge.Snapshot, mirrorpolicy.Tip, error) {
	snap, err := endpoint.Read(ctx)
	if err != nil || snap == nil {
		return nil, mirrorpolicy.Tip{}, err
	}
	if snap.Revision == "" || len(snap.Revision) > 128 {
		return nil, mirrorpolicy.Tip{}, errors.New("invalid mirror revision")
	}
	digest, err := snap.DigestContext(ctx)
	return snap, mirrorpolicy.Tip{Revision: snap.Revision, Snapshot: digest}, err
}

func execute(ctx context.Context, job Job, s Session, state checkpoint, mark func(checkpoint) error) (checkpoint, error) {
	if s.Local == nil || s.Peer == nil {
		return state, errors.New("mirror endpoints unavailable")
	}
	localSnap, local, err := read(ctx, s.Local)
	if err != nil {
		state.status = "local_read_failed"
		return state, err
	}
	peerSnap, peer, err := read(ctx, s.Peer)
	if err != nil {
		state.status = "remote_read_failed"
		return state, err
	}
	if job.Replay || state.replayCandidate != "" {
		return replayCommits(ctx, job, s, state, local, peer, mark)
	}
	// Recover an interrupted external PR creation before planning new work.
	// An intent is saved before calling Ensure, so a crash cannot silently
	// resume ordinary sync or create a second PR for different tips.
	if state.reviewID == "" && state.intentKey != "" {
		if s.Reviews == nil {
			return state, errors.New("mirror reviewer unavailable")
		}
		review, err := s.Reviews.Find(ctx, state.intentKey)
		if err != nil {
			return state, err
		}
		if review.ID != "" {
			return recordReview(state, review)
		}
		if local.Revision != state.intentLocal || peer.Revision != state.intentPeer || peerSnap == nil {
			state.status = "review_intent_tips_moved"
			return state, nil
		}
		return createReview(ctx, s.Reviews, state, local, peer, *peerSnap, job.Direction)
	}
	var plan mirrorpolicy.Decision
	var previousReviewID, previousPeerSnapshot, replacementKey string
	if state.reviewID != "" {
		if s.Reviews == nil {
			return state, errors.New("mirror reviewer unavailable")
		}
		merged, err := s.Reviews.MergedRevision(ctx, state.reviewID)
		if err != nil {
			return state, err
		}
		match := local.Snapshot != "" && local.Snapshot == peer.Snapshot
		pull := job.Direction == mirrorpolicy.Pull
		native := pull && local.Revision != "" && local.Revision != state.intentLocal && peer.Revision != "" &&
			(state.intentPeerSnapshot != "" || peer.Revision == state.reviewedPeer)
		if (match && merged != local.Revision) || (native && merged == "") {
			// Recheck both pins before marking external work as resolved.
			_, localNow, err := read(ctx, s.Local)
			if err != nil {
				state.status = "local_read_failed"
				return state, err
			}
			_, peerNow, err := read(ctx, s.Peer)
			if err != nil {
				state.status = "remote_read_failed"
				return state, err
			}
			if localNow != local || peerNow != peer {
				state.status = "tips_changed_during_sync"
				return state, nil
			}
			settled, err := s.Reviews.SettleNative(ctx, state.reviewID, local.Revision, match, native)
			if err != nil {
				return state, err
			}
			if settled {
				// The provider checked that this target contains the resolution.
				merged = local.Revision
			}
		}
		if match && merged == local.Revision {
			return checkpoint{status: "synced", commonSnapshot: local.Snapshot, commonLocal: local.Revision}, nil
		}
		if pull && merged != "" && merged == local.Revision && peer.Snapshot != "" {
			// A merge settles only the incoming contents recorded when the PR
			// was created. A newer upstream tree goes through review on the
			// next run. Never write to the peer or treat the local result as a
			// safe overwrite baseline.
			accepted := state.intentPeerSnapshot
			if accepted == "" && peer.Revision == state.reviewedPeer {
				accepted = peer.Snapshot
			}
			if accepted != "" {
				return checkpoint{status: "reviewed", commonSnapshot: state.commonSnapshot,
					commonLocal: state.commonLocal, acceptedPullPeer: accepted}, nil
			}
		}
		plan = mirrorpolicy.AfterReview(mirrorpolicy.Resolution{MergedRevision: merged, ReviewedPeerRevision: state.reviewedPeer}, local, peer)
		if job.Direction == mirrorpolicy.TwoWay && merged == "" && !match && localSnap != nil && peerSnap != nil && s.ReplaceClosedReview != nil {
			var closed bool
			closed, previousReviewID, previousPeerSnapshot, err = s.ReplaceClosedReview(ctx, job, local.Revision)
			if err != nil {
				return state, err
			}
			if closed {
				replacementKey = state.reviewID
				plan = mirrorpolicy.Decision{Action: mirrorpolicy.Review}
			}
		}
		if job.Direction == mirrorpolicy.TwoWay && merged != "" && localSnap != nil && peerSnap != nil &&
			plan.Action == mirrorpolicy.Pause {
			// A merged PR cannot review any later tree. Open a fresh PR on
			// the current pins rather than re-planning a potentially unsafe
			// automatic copy against the older common snapshot.
			if merged == local.Revision && state.intentPeerSnapshot != "" {
				previousReviewID, previousPeerSnapshot = state.reviewID, state.intentPeerSnapshot
			}
			plan = mirrorpolicy.Decision{Action: mirrorpolicy.Review, Reason: plan.Reason}
		}
		if pull && plan.Action == mirrorpolicy.CopyPeer {
			return state, errors.New("pull mirror cannot publish to its source")
		}
	} else {
		plan, err = mirrorpolicy.Plan(mirrorpolicy.Request{
			Local: local, Peer: peer, Direction: job.Direction, Overwrite: job.Overwrite,
			State: mirrorpolicy.State{CommonSnapshot: state.commonSnapshot, AcceptedPullPeerSnapshot: state.acceptedPullPeer},
		})
		if err != nil {
			return state, err
		}
	}
	switch plan.Action {
	case mirrorpolicy.Pause:
		state.status = plan.Reason
		return state, nil
	case mirrorpolicy.Review:
		if s.Reviews == nil {
			return state, errors.New("mirror reviewer unavailable")
		}
		allowed, err := s.Reviews.CanCreate(ctx)
		if err != nil {
			return state, err
		}
		if !allowed {
			state.status = "review_disabled"
			return state, nil
		}
		next := state
		// Swap the old review and new intent together before external
		// work. The old PR remains closed or merged.
		next.reviewID, next.reviewedPeer = "", ""
		next.previousReviewID, next.previousPeerSnapshot = previousReviewID, previousPeerSnapshot
		if replacementKey == "" {
			replacementKey = previousReviewID
		}
		next.intentKey = ReviewIntentKey(job.ID, state.commonLocal, local.Revision, peer.Revision, replacementKey)
		next.intentLocal, next.intentPeer, next.intentPeerSnapshot = local.Revision, peer.Revision, peer.Snapshot
		if err := mark(next); err != nil {
			return state, err
		}
		state = next
		return createReview(ctx, s.Reviews, state, local, peer, *peerSnap, job.Direction)
	case mirrorpolicy.CopyLocal, mirrorpolicy.CopyPeer:
		src, target, source, wanted := s.Local, s.Peer, localSnap, local
		sourceFailure, targetFailure := "local_read_failed", "remote_publish_failed"
		if plan.Action == mirrorpolicy.CopyLocal {
			src, target, source, wanted = s.Peer, s.Local, peerSnap, peer
			sourceFailure, targetFailure = "remote_read_failed", "local_publish_failed"
		}
		// Refuse to publish from a source that moved even before the write;
		// the destination's own CAS is still required to close its race.
		_, before, err := read(ctx, src)
		if err != nil {
			state.status = sourceFailure
			return state, err
		}
		if before != wanted {
			state.status = "source_moved"
			return state, nil
		}
		revision, err := target.Publish(ctx, plan.ExpectedTargetRevision, *source)
		if err != nil {
			state.status = targetFailure
			return state, err
		}
		_, nowTarget, err := read(ctx, target)
		if err != nil {
			state.status = "publication_verification_failed"
			return state, err
		}
		_, nowSource, err := read(ctx, src)
		if err != nil {
			state.status = sourceFailure
			return state, err
		}
		if revision == "" || nowTarget.Revision != revision || nowTarget.Snapshot != wanted.Snapshot || nowSource != wanted {
			state.status = "tips_changed_during_sync"
			return state, nil
		}
		if plan.Action == mirrorpolicy.CopyLocal {
			local = nowTarget
		}
	case mirrorpolicy.Reviewed:
		state.status = "reviewed"
		return state, nil
	case mirrorpolicy.Unchanged:
	default:
		return state, errors.New("unhandled mirror decision")
	}
	return checkpoint{status: "synced", commonSnapshot: local.Snapshot, commonLocal: local.Revision}, nil
}

// ReviewIntentKey keeps existing first-review keys stable. A verified
// rollover has a distinct key even if it replaces a closed legacy review
// for the very same local and remote revisions.
func ReviewIntentKey(job, common, local, peer, distinctFromReview string) string {
	parts := []string{job, common, local, peer}
	if distinctFromReview != "" {
		parts = append(parts, distinctFromReview)
	}
	input, _ := json.Marshal(parts)
	return fmt.Sprintf("%x", sha256.Sum256(input))
}

func createReview(ctx context.Context, provider Reviews, state checkpoint, local, peer mirrorpolicy.Tip, snap mirrorbridge.Snapshot, direction mirrorpolicy.Direction) (checkpoint, error) {
	review, err := provider.Ensure(ctx, Conflict{
		Key: state.intentKey, CommonLocal: state.commonLocal,
		PreviousReviewID: state.previousReviewID, PreviousPeerSnapshot: state.previousPeerSnapshot,
		Local: local, Peer: peer, Incoming: snap, Direction: direction,
	})
	if err != nil {
		return state, err
	}
	return recordReview(state, review)
}

func recordReview(state checkpoint, review Review) (checkpoint, error) {
	if review.ID == "" || len(review.ID) > 128 || review.PeerRevision != state.intentPeer {
		return state, errors.New("resolution PR does not match the recorded conflict")
	}
	state.reviewID, state.reviewedPeer, state.status = review.ID, review.PeerRevision, "awaiting_resolution"
	return state, nil
}
