package mirrorbridge

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"
)

var ErrGitReplayRange = errors.New("Git replay needs a verified linear range of at most 64 pending commits")

type GitReplayRevision struct{ ID, Message string }

// ReplayRange first confirms the exact configured ref, then fetches bounded
// first-parent ancestry via the same guarded HTTPS adapter as snapshots. Raw
// commit headers prove real parents even where Git records a shallow boundary.
func (r GitHTTPSRemote) ReplayRange(ctx context.Context, dir, base, pin string) ([]GitReplayRevision, error) {
	if !validRevision(base, 40) || !validRevision(pin, 40) || base == pin {
		return nil, ErrGitReplayRange
	}
	tip, _, err := r.fetchPinDepth(ctx, dir, MaxLinearReplayCommits+1)
	if err != nil {
		return nil, err
	}
	if tip != pin {
		return nil, ErrGitRemoteConflict
	}
	var rows []GitReplayRevision
	for current := pin; current != base; {
		if len(rows) == MaxLinearReplayCommits || !validRevision(current, 40) {
			return nil, ErrGitReplayRange
		}
		raw, err := git(ctx, dir, "", maxMetadata, nil, "cat-file", "commit", current)
		if err != nil {
			return nil, ErrGitReplayRange
		}
		header, body, complete := strings.Cut(string(raw), "\n\n")
		if !complete || len(body) > 64<<10 || !utf8.ValidString(body) || strings.ContainsRune(body, 0) {
			return nil, ErrGitReplayRange
		}
		// Git's serialized terminal newline is not part of the visible title.
		message := strings.TrimSuffix(body, "\n")
		if strings.TrimSpace(message) == "" {
			return nil, ErrGitReplayRange
		}
		parent := ""
		for line := range strings.SplitSeq(header, "\n") {
			if value, ok := strings.CutPrefix(line, "parent "); ok {
				if parent != "" || !validRevision(value, 40) || value == current {
					return nil, ErrGitReplayRange
				}
				parent = value
			}
		}
		rows = append(rows, GitReplayRevision{ID: current, Message: message})
		current = parent
	}
	for i, j := 0, len(rows)-1; i < j; i, j = i+1, j-1 {
		rows[i], rows[j] = rows[j], rows[i]
	}
	return rows, nil
}

// ReplaySnapshot reads a revision whose linear range was verified by the job
// from its private bare workspace. No other remote or ref is discovered here.
func (r GitHTTPSRemote) ReplaySnapshot(ctx context.Context, dir, scratch, revision string) (Snapshot, error) {
	if !privateGitDirectory(dir) || !validRevision(revision, 40) {
		return Snapshot{}, ErrGitReplayRange
	}
	ep, err := r.endpoint(ctx, dir)
	if err != nil {
		return Snapshot{}, err
	}
	lfs, err := newLFSHTTP(r, ep)
	if err != nil {
		return Snapshot{}, err
	}
	defer lfs.close()
	return GitSnapshotWithLFS(ctx, dir, revision, scratch, lfs.download)
}
