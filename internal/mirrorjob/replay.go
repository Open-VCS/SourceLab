package mirrorjob

import (
	"context"
	"errors"

	"github.com/Open-VCS/VersionLab/internal/mirrorbridge"
	"github.com/Open-VCS/VersionLab/internal/mirrorpolicy"
)

const ReplayCommitLimit = mirrorbridge.MaxLinearReplayCommits

var ErrReplayDisabled = errors.New("experimental commit replay is disabled in instance Labs settings")

var ErrReplayAncestry = errors.New("commit replay requires a verified linear common history of at most 64 pending commits")

type ReplayRevision struct{ ID, Message string }
type ReplaySnapshot func(context.Context, string) (mirrorbridge.Snapshot, func(), error)

// ReplayPipeline is only wired for operator-enabled one-way Git/Lore mappings.
type ReplayPipeline struct {
	Range   func(context.Context, string, string) ([]ReplayRevision, error)
	Prepare func(context.Context, string, []ReplayRevision) (candidate, digest string, err error)
	Publish func(context.Context, string, string, int) error
}

func replayCommits(ctx context.Context, job Job, s Session, state checkpoint, local, peer mirrorpolicy.Tip, mark func(checkpoint) error) (checkpoint, error) {
	if !job.Replay || job.Direction != mirrorpolicy.Push && job.Direction != mirrorpolicy.Pull ||
		job.Overwrite || s.Replay == nil || state.reviewID != "" || state.intentKey != "" {
		state.status = "replay_unavailable"
		return state, nil
	}
	from, to, source, target := local, peer, s.Local, s.Peer
	history := func(state checkpoint) (from, to string) { return state.commonLocal, state.replayPeer }
	ready := func(source, target, digest, status string) checkpoint {
		return checkpoint{status: status, commonLocal: source, replayPeer: target, commonSnapshot: digest}
	}
	reverse := job.Direction == mirrorpolicy.Pull
	if reverse {
		from, to, source, target = peer, local, s.Peer, s.Local
		history = func(state checkpoint) (from, to string) { return state.replayPeer, state.commonLocal }
		ready = func(source, target, digest, status string) checkpoint {
			return checkpoint{status: status, commonLocal: target, replayPeer: source, commonSnapshot: digest}
		}
	}
	if state.replayCandidate != "" {
		_, anchor := history(state)
		switch to.Revision {
		case state.replayCandidate:
			if to.Snapshot != state.replayDigest {
				state.status = "replay_target_diverged"
				return state, nil
			}
			state = ready(state.replaySource, to.Revision, state.replayDigest, "synced")
		case anchor:
			// CAS never happened; keep the durable intent until a replacement
			// candidate is ready or the old candidate is observed remotely.
		default:
			state.status = "replay_target_diverged"
			return state, nil
		}
	}
	if state.replayPeer == "" && state.replayCandidate == "" {
		// A snapshot job's baseline has no exact Git revision. Only an
		// identical current pair can become a replay anchor without rewriting.
		state.commonLocal, state.commonSnapshot = "", ""
		if to.Revision != "" || reverse {
			if to.Revision != "" && from.Revision != "" && from.Snapshot != "" && from.Snapshot == to.Snapshot {
				return ready(from.Revision, to.Revision, from.Snapshot, "replay_baseline_saved"), nil
			}
			state.status = "replay_baseline_required"
			return state, nil
		}
	}
	fromAnchor, toAnchor := history(state)
	if to.Revision != toAnchor || toAnchor != "" && to.Snapshot != state.commonSnapshot {
		state.status = "replay_target_diverged"
		return state, nil
	}
	if from.Revision == "" {
		state.status = "replay_ancestry_unavailable"
		return state, nil
	}
	if from.Revision == fromAnchor && state.replayCandidate == "" {
		state.status = "synced"
		return state, nil
	}
	revisions, err := s.Replay.Range(ctx, fromAnchor, from.Revision)
	if err != nil {
		state.status = "replay_ancestry_unavailable"
		if errors.Is(err, ErrReplayAncestry) {
			return state, nil
		}
		return state, err
	}
	if len(revisions) == 0 || len(revisions) > ReplayCommitLimit || revisions[len(revisions)-1].ID != from.Revision {
		state.status = "replay_ancestry_unavailable"
		return state, nil
	}
	state.status = "replay_prepare_failed"
	candidate, digest, err := s.Replay.Prepare(ctx, to.Revision, revisions)
	if err != nil {
		return state, err
	}
	if candidate == "" || candidate == to.Revision || digest == "" || digest != from.Snapshot {
		return state, errors.New("replay candidate does not match the source snapshot")
	}
	_, before, err := read(ctx, source)
	if err != nil {
		return state, err
	}
	if before != from {
		state.status = "source_moved"
		return state, nil
	}
	state.replayCandidate, state.replaySource, state.replayDigest = candidate, from.Revision, digest
	if err := mark(state); err != nil {
		return state, err
	}
	state.status = "replay_publish_unconfirmed"
	if err := s.Replay.Publish(ctx, to.Revision, candidate, len(revisions)); err != nil {
		return state, err
	}
	_, after, err := read(ctx, target)
	if err != nil {
		return state, err
	}
	if after.Revision != candidate || after.Snapshot != digest {
		return state, nil
	}
	return ready(from.Revision, candidate, digest, "synced"), nil
}
