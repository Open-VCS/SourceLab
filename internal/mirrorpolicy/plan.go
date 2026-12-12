// Package mirrorpolicy decides which snapshot-mirror operations are safe to
// try. Adapters still must compare-and-swap the observed destination tip.
package mirrorpolicy

import "errors"

type Direction string

const (
	Push   Direction = "push"
	Pull   Direction = "pull"
	TwoWay Direction = "two_way"
)

type Action string

const (
	Unchanged Action = "unchanged"
	CopyLocal Action = "copy_to_local"
	CopyPeer  Action = "copy_to_peer"
	Pause     Action = "pause"
	Reviewed  Action = "reviewed_without_push"
	Review    Action = "open_or_reuse_resolution_pr"
)

// Tip identifies an independently pinned revision and the canonical digest of
// its representable file snapshot. An absent branch has neither.
type Tip struct{ Revision, Snapshot string }

type State struct {
	// CommonSnapshot is the last content verified on both sides, not a
	// commit ID: Git and Lore revisions represent different objects.
	CommonSnapshot string
	// ReviewOpen holds the mirror until a provider verifies manual resolution.
	ReviewOpen bool
	// AcceptedPullPeerSnapshot is the last incoming tree reviewed without
	// making both branches match. It is never a safe overwrite baseline.
	AcceptedPullPeerSnapshot string
}

type Request struct {
	Direction Direction
	Overwrite bool
	Local     Tip
	Peer      Tip
	State     State
}

type Decision struct {
	Action Action
	Reason string
	// ExpectedTargetRevision is a required precondition even for overwrite.
	// An empty value for a Copy action means the branch must not exist.
	ExpectedTargetRevision string
}

func Plan(req Request) (Decision, error) {
	if req.Direction != Push && req.Direction != Pull && req.Direction != TwoWay {
		return Decision{}, errors.New("unknown mirror direction")
	}
	if req.Direction == TwoWay && req.Overwrite {
		return Decision{}, errors.New("overwrite is not permitted for two-way mirrors")
	}
	for _, tip := range []Tip{req.Local, req.Peer} {
		if (tip.Revision == "") != (tip.Snapshot == "") {
			return Decision{}, errors.New("mirror tip requires both a revision and a snapshot")
		}
	}
	pause := func(reason string) Decision { return Decision{Action: Pause, Reason: reason} }
	if req.State.ReviewOpen {
		return pause("awaiting_resolution"), nil
	}
	local, peer := req.Local, req.Peer
	base := req.State.CommonSnapshot
	if base != "" && (local.Revision == "" || peer.Revision == "") {
		// Absence is a branch deletion, not the same as a commit with an
		// empty tree. Neither overwrite nor a timer propagates deletion.
		return pause("branch_missing_since_last_sync"), nil
	}
	if local.Snapshot == peer.Snapshot {
		return Decision{Action: Unchanged, Reason: "snapshots_match"}, nil
	}

	copyDecision := func(action Action, target Tip) Decision {
		return Decision{Action: action, ExpectedTargetRevision: target.Revision}
	}
	if req.Direction == TwoWay {
		switch {
		case peer.Revision == "", base != "" && peer.Snapshot == base:
			return copyDecision(CopyPeer, peer), nil
		case local.Revision == "", base != "" && local.Snapshot == base:
			return copyDecision(CopyLocal, local), nil
		default:
			return Decision{Action: Review, Reason: "both_sides_differ"}, nil
		}
	}
	source, target, action := local, peer, CopyPeer
	if req.Direction == Pull {
		source, target, action = peer, local, CopyLocal
	}
	if source.Revision == "" {
		return pause("source_branch_missing"), nil
	}
	if !req.Overwrite && target.Revision != "" {
		if req.Direction == Pull {
			accepted := req.State.AcceptedPullPeerSnapshot
			switch {
			case accepted != "" && source.Snapshot == accepted:
				return Decision{Action: Reviewed}, nil
			case accepted != "" || base == "" || target.Snapshot != base:
				return Decision{Action: Review, Reason: "destination_changed"}, nil
			}
		} else if base == "" || target.Snapshot != base {
			return pause("destination_changed"), nil
		}
	}
	return copyDecision(action, target), nil
}

// Resolution is trusted evidence obtained from VersionLab's pull request
// records, not user input. MergedRevision is empty for an unmerged review.
type Resolution struct {
	MergedRevision       string
	ReviewedPeerRevision string
}

// AfterReview allows the resolved VersionLab snapshot to travel to the peer.
// A merge alone is insufficient: neither tip may have moved past the review.
func AfterReview(review Resolution, local, peer Tip) Decision {
	switch {
	case review.MergedRevision == "":
		return Decision{Action: Pause, Reason: "awaiting_resolution"}
	case local.Revision != review.MergedRevision || local.Snapshot == "":
		return Decision{Action: Pause, Reason: "resolved_branch_moved"}
	case review.ReviewedPeerRevision == "" || peer.Revision != review.ReviewedPeerRevision || peer.Snapshot == "":
		return Decision{Action: Pause, Reason: "reviewed_peer_moved"}
	case local.Snapshot == peer.Snapshot:
		return Decision{Action: Unchanged, Reason: "snapshots_match"}
	default:
		return Decision{Action: CopyPeer, ExpectedTargetRevision: review.ReviewedPeerRevision}
	}
}
