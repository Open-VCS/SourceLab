package mirrorjob

import (
	"context"
	"errors"

	"github.com/Open-VCS/SourceLab/internal/mirrorbridge"
	"github.com/Open-VCS/SourceLab/internal/mirrorpolicy"
)

const ReplayCommitLimit = mirrorbridge.MaxLinearReplayCommits

var ErrReplayDisabled = errors.New("experimental commit replay is disabled in instance Labs settings")

var ErrReplayAncestry = errors.New("commit replay requires a verified linear common history of at most 64 pending commits")

type ReplayRevision struct{ ID, Message string }
type ReplaySnapshot func(context.Context, string) (mirrorbridge.Snapshot, func(), error)

// ReplayPipeline is only wired for operator-enabled Lore-to-Git push maps.
type ReplayPipeline struct {
	Range   func(context.Context, string, string) ([]ReplayRevision, error)
	Prepare func(context.Context, string, []ReplayRevision) (candidate, digest string, err error)
	Publish func(context.Context, string, string, int) error
}

func replayCommits(ctx context.Context, job Job, s Session, state checkpoint, local, peer mirrorpolicy.Tip, mark func(checkpoint) error) (checkpoint, error) {
	if !job.Replay || job.Direction != mirrorpolicy.Push || job.Overwrite || s.Replay == nil || state.reviewID != "" || state.intentKey != "" {
		state.status = "replay_unavailable"
		return state, nil
	}
	if state.replayCandidate != "" {
		switch peer.Revision {
		case state.replayCandidate:
			if peer.Snapshot != state.replayDigest {
				state.status = "replay_target_diverged"
				return state, nil
			}
			state = checkpoint{status: "synced", commonLocal: state.replaySource, commonSnapshot: state.replayDigest, replayPeer: peer.Revision}
		case state.replayPeer:
			// CAS never happened; keep the durable intent until a replacement
			// candidate is ready or the old candidate is observed remotely.
		default:
			state.status = "replay_target_diverged"
			return state, nil
		}
	}
	if state.replayPeer == "" && state.commonLocal != "" && state.replayCandidate == "" {
		// Snapshot settings have no durable peer revision; only an identical
		// current pair can become a replay anchor without rewriting Git.
		state.commonLocal, state.commonSnapshot = "", ""
	}
	if state.replayPeer == "" && state.replayCandidate == "" && peer.Revision != "" {
		if local.Snapshot != "" && local.Snapshot == peer.Snapshot {
			return checkpoint{status: "replay_baseline_saved", commonLocal: local.Revision, commonSnapshot: local.Snapshot, replayPeer: peer.Revision}, nil
		}
		state.status = "replay_baseline_required"
		return state, nil
	}
	if peer.Revision != state.replayPeer || state.replayPeer != "" && peer.Snapshot != state.commonSnapshot {
		state.status = "replay_target_diverged"
		return state, nil
	}
	if local.Revision == "" {
		state.status = "replay_ancestry_unavailable"
		return state, nil
	}
	if local.Revision == state.commonLocal && state.replayCandidate == "" {
		state.status = "synced"
		return state, nil
	}
	revisions, err := s.Replay.Range(ctx, state.commonLocal, local.Revision)
	if err != nil {
		state.status = "replay_ancestry_unavailable"
		if errors.Is(err, ErrReplayAncestry) {
			return state, nil
		}
		return state, err
	}
	if len(revisions) == 0 || len(revisions) > ReplayCommitLimit || revisions[len(revisions)-1].ID != local.Revision {
		state.status = "replay_ancestry_unavailable"
		return state, nil
	}
	state.status = "replay_prepare_failed"
	candidate, digest, err := s.Replay.Prepare(ctx, peer.Revision, revisions)
	if err != nil {
		return state, err
	}
	if candidate == "" || candidate == peer.Revision || digest == "" || digest != local.Snapshot {
		return state, errors.New("Git replay does not match the source snapshot")
	}
	_, before, err := read(ctx, s.Local)
	if err != nil {
		return state, err
	}
	if before != local {
		state.status = "source_moved"
		return state, nil
	}
	state.replayCandidate, state.replaySource, state.replayDigest = candidate, local.Revision, digest
	if err := mark(state); err != nil {
		return state, err
	}
	state.status = "replay_publish_unconfirmed"
	if err := s.Replay.Publish(ctx, peer.Revision, candidate, len(revisions)); err != nil {
		return state, err
	}
	_, after, err := read(ctx, s.Peer)
	if err != nil {
		return state, err
	}
	if after.Revision != candidate || after.Snapshot != digest {
		return state, nil
	}
	return checkpoint{status: "synced", commonLocal: local.Revision, commonSnapshot: digest, replayPeer: candidate}, nil
}
