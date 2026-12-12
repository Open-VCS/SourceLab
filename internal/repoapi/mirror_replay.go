package repoapi

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"

	"github.com/Open-VCS/VersionLab/internal/instanceconfig"
	"github.com/Open-VCS/VersionLab/internal/mirrorbridge"
	"github.com/Open-VCS/VersionLab/internal/mirrorconfig"
	"github.com/Open-VCS/VersionLab/internal/mirrorjob"
	"github.com/Open-VCS/VersionLab/internal/mirrorpolicy"
)

func (s *Server) mirrorReplayAllowed() bool {
	if s.configuration == nil {
		return false
	}
	enabled, _ := s.configuration.Value(instanceconfig.MirrorCommitReplayKey).(bool)
	return enabled
}

func (s *Server) validateMirrorReplay(job mirrorjob.Job, peer mirrorconfig.Peer) error {
	if !job.Replay {
		return nil
	}
	if peer.Kind != "git" || job.Direction != mirrorpolicy.Push && job.Direction != mirrorpolicy.Pull || job.Overwrite {
		return errors.New("experimental commit replay only supports one-way Git mappings without overwrite")
	}
	if !s.mirrorReplayAllowed() {
		return mirrorjob.ErrReplayDisabled
	}
	return nil
}

func (e localMirrorEndpoint) replayRange(ctx context.Context, base, tip string) ([]mirrorjob.ReplayRevision, error) {
	repo, dir, token, err := e.access(ctx, false)
	if err != nil || !mergeCloneMatches(dir, repo) {
		return nil, mirrorjob.ErrReplayAncestry
	}
	if base == tip || !fullMergeHash(tip, 64) || base != "" && !fullMergeHash(base, 64) {
		return nil, mirrorjob.ErrReplayAncestry
	}
	rows, err := e.server.runMirrorLore(ctx, dir, token, false, "--remote", "history", "--revision", e.branch+"@"+tip, strconv.Itoa(mirrorjob.ReplayCommitLimit+1))
	if err != nil {
		return nil, err
	}
	return parseMirrorReplayRange(rows, *repo.LoreRepositoryID, e.branch, base, tip)
}

func parseMirrorReplayRange(rows []loreEvent, repository, branch, base, tip string) ([]mirrorjob.ReplayRevision, error) {
	zero := strings.Repeat("0", 64)
	if base == "" {
		base = zero
	}
	list := make([]mirrorjob.ReplayRevision, 0)
	expected := strings.ToLower(tip)
	haveRepository, haveMessage, verified := false, false, false
	for _, event := range rows {
		switch event.TagName {
		case "revisionHistory":
			var header struct{ Repository, Branch string }
			if haveRepository || json.Unmarshal(event.Data, &header) != nil || !strings.EqualFold(header.Repository, repository) || !strings.EqualFold(header.Branch, branch) {
				return nil, mirrorjob.ErrReplayAncestry
			}
			haveRepository = true
		case "revisionHistoryEntry":
			if len(list) > 0 && !haveMessage {
				return nil, mirrorjob.ErrReplayAncestry
			}
			var row struct {
				Revision string
				Parent   []string
			}
			if !haveRepository || json.Unmarshal(event.Data, &row) != nil || !strings.EqualFold(row.Revision, expected) {
				return nil, mirrorjob.ErrReplayAncestry
			}
			if strings.EqualFold(expected, base) {
				verified = true
				break
			}
			if len(list) >= mirrorjob.ReplayCommitLimit || len(row.Parent) != 2 || row.Parent[1] != zero ||
				(row.Parent[0] != zero && !fullMergeHash(row.Parent[0], 64)) || strings.EqualFold(row.Parent[0], expected) {
				return nil, mirrorjob.ErrReplayAncestry
			}
			list = append(list, mirrorjob.ReplayRevision{ID: expected})
			haveMessage = false
			expected = strings.ToLower(row.Parent[0])
		case "metadata":
			if len(list) == 0 {
				continue
			}
			var row loreMetadata
			if json.Unmarshal(event.Data, &row) == nil && row.Key == "message" {
				var value string
				if haveMessage || json.Unmarshal(row.Value.Data, &value) != nil || len(value) > 64<<10 || strings.ContainsRune(value, 0) {
					return nil, mirrorjob.ErrReplayAncestry
				}
				list[len(list)-1].Message = value
				haveMessage = true
			}
		case "complete":
			var c struct{ Status *int }
			verified = haveRepository && haveMessage && expected == base && json.Unmarshal(event.Data, &c) == nil && c.Status != nil && *c.Status == 0
		}
		if verified {
			break
		}
	}
	if !verified || len(list) == 0 {
		return nil, mirrorjob.ErrReplayAncestry
	}
	for i, j := 0, len(list)-1; i < j; i, j = i+1, j-1 {
		list[i], list[j] = list[j], list[i]
	}
	return list, nil
}

func (e localMirrorEndpoint) replaySnapshot(ctx context.Context, revision string) (mirrorbridge.Snapshot, func(), error) {
	repo, _, _, err := e.access(ctx, false)
	if err != nil {
		return mirrorbridge.Snapshot{}, nil, err
	}
	return e.pinnedReadWithCleanup(ctx, repo, revision)
}
