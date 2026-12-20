package repoapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/lore"
)

type publicComparisonPins struct{ Source, Target, Base, Head string }

func (s *Server) publicPullPins(ctx context.Context, repoID, pullID string) (publicComparisonPins, error) {
	var pins publicComparisonPins
	res := s.orm.WithContext(ctx).Raw(`SELECT COALESCE(p.source_branch_id,'') AS source, COALESCE(p.target_branch_id,'') AS target,
		COALESCE(p.base_revision,'') AS base, COALESCE(p.head_revision,'') AS head FROM pull_requests p
		JOIN repositories r ON r.id=p.repository_id WHERE r.id=? AND p.id=? AND p.state<>'deleted'
		AND r.visibility='public' AND r.pulls_enabled=TRUE AND r.provisioning_state='active'`, repoID, pullID).Scan(&pins)
	if res.Error != nil {
		return pins, res.Error
	}
	if res.RowsAffected != 1 {
		return pins, &apiError{404, "pull request not found"}
	}
	if !fullMergeHash(pins.Source, 32) || !fullMergeHash(pins.Target, 32) || !fullMergeHash(pins.Base, 64) || !fullMergeHash(pins.Head, 64) {
		return pins, &apiError{409, "this pull request does not have a pinned native comparison"}
	}
	return pins, nil
}

func (s *Server) publicPullCompare(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	id, pull := r.PathValue("repo_id"), r.PathValue("id")
	if !isUUID(id) || !isUUID(pull) {
		fail(w, r, 404, "pull request not found")
		return
	}
	p, err := s.publicPullPins(r.Context(), id, pull)
	if err != nil {
		writePublicCodeError(w, r, err)
		return
	}
	if r.URL.RawQuery != "" {
		fail(w, r, 422, "this comparison uses the revisions pinned to the pull request")
		return
	}
	scope, eligible, err := s.publicCodeScope(r.Context(), id, "")
	if err != nil {
		writePublicCodeError(w, r, err)
		return
	}
	if !eligible {
		writePublicCodeError(w, r, errPublicCodeUnavailable)
		return
	}

	// Cache the bounded, credential-free projection, not a branch tip. Each
	// request, including a cache hit, rechecks repository visibility, feature
	// availability and both saved PR pins. Browser input never grants a read.
	limits := s.configuration.DiffDisplayLimits()
	pinKey, _ := json.Marshal([]any{pull, p.Source, p.Target, p.Base, p.Head, limits})
	data, err := s.publicCode.get(r.Context(), publicCodeCacheKey{Scope: scope, Kind: "pull-compare", Path: string(pinKey)}, publicCodeBytesTTL, func(ctx context.Context) ([]byte, error) {
		var result compareResponse
		err := s.withPublicCodeReader(ctx, scope, func(ctx context.Context, reader publicCodeReader) error {
			var err error
			result, err = s.comparePublicPins(ctx, reader, id, p, limits)
			return err
		})
		if err != nil {
			return nil, err
		}
		return json.Marshal(result)
	})
	if errors.Is(err, lore.ErrOutputLimit) {
		err = &apiError{413, "comparison is too large to render"}
	}
	if err == nil {
		err = s.currentPublicCode(r.Context(), scope)
	}
	if err == nil {
		var current publicComparisonPins
		current, err = s.publicPullPins(r.Context(), id, pull)
		if err == nil && current != p {
			err = &apiError{409, "pull request changed; refresh the comparison"}
		}
	}
	if err != nil {
		writePublicCodeError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(data)
}

// The caller proves both immutable pins before opening the repository-only
// reader. The same own-tree and configured display limits apply to PRs and
// individual commits; repository links never grant access to another tree.
func (s *Server) comparePublicPins(ctx context.Context, reader publicCodeReader, id string, p publicComparisonPins, limits instanceconfig.DiffDisplayLimits) (compareResponse, error) {
	events, err := s.publicCodeRun(ctx, reader, "revision", "diff", p.Target+"@"+p.Base, "--target", p.Source+"@"+p.Head, "--file-diff")
	if err != nil {
		return compareResponse{}, err
	}
	events, moves, err := s.ownedComparisonPatches(ctx, reader, p, events)
	if err != nil {
		return compareResponse{}, err
	}
	return s.buildComparison(limits, "", id, p.Base, p.Head, events, false, func() map[string]string { return moves }), nil
}

// A repository link may appear as a directory if Lore starts a dump inside
// it. Walk from the root instead. Sibling changes reuse each directory proof;
// file contents from a link are never admitted into the public response/cache.
func (s *Server) ownedComparisonPatches(ctx context.Context, reader publicCodeReader, p publicComparisonPins, events []loreEvent) ([]loreEvent, map[string]string, error) {
	type directory struct{ pin, path string }
	dirs := map[directory]map[string]publicCodeNode{}
	nodeCount := 0
	safe := func(branch, rev, name string) (present, allowed bool, err error) {
		if name == "" || !publicCodePath(name) {
			return false, false, errPinnedRootUnverified
		}
		dir := ""
		parts := strings.Split(name, "/")
		for i := range parts {
			k := directory{branch + "@" + rev, dir}
			nodes, ok := dirs[k]
			if !ok {
				if len(dirs) >= publicCodeIndexDirectories {
					return false, false, lore.ErrOutputLimit
				}
				items, e := s.readPublicDirectory(ctx, reader, branch, rev, dir)
				if e != nil {
					return false, false, e
				}
				nodeCount += len(items)
				if nodeCount > publicCodeIndexNodes {
					return false, false, lore.ErrOutputLimit
				}
				nodes = map[string]publicCodeNode{}
				for _, n := range items {
					nodes[n.Path] = n
				}
				dirs[k] = nodes
			}
			name := strings.Join(parts[:i+1], "/")
			n, found := nodes[name]
			if !found {
				return false, true, nil
			}
			if i == len(parts)-1 {
				return n.Regular, n.Regular || n.Kind == "dir", nil
			}
			if n.Kind != "dir" {
				return false, n.Regular, nil
			}
			dir = name
		}
		return false, false, errPinnedRootUnverified
	}
	moves := map[string]string{}
	for _, e := range events {
		if e.TagName != "revisionDiffFile" {
			continue
		}
		var row struct{ Action, Path, FromPath string }
		if json.Unmarshal(e.Data, &row) != nil {
			return nil, nil, errPinnedRootUnverified
		}
		if row.Action == "move" {
			if !publicCodePath(row.FromPath) || row.FromPath == "" || moves[row.Path] != "" {
				return nil, nil, errPinnedRootUnverified
			}
			moves[row.Path] = row.FromPath
		}
	}
	out := make([]loreEvent, 0)
	publicMoves := map[string]string{}
	for _, e := range events {
		if e.TagName != "fileDiff" {
			continue
		}
		var f loreFileDiff
		if json.Unmarshal(e.Data, &f) != nil {
			return nil, nil, errPinnedRootUnverified
		}
		from := f.Path
		if f.Action == "move" {
			from = moves[f.Path]
		}
		old, ok, err := safe(p.Target, p.Base, from)
		if err != nil {
			return nil, nil, err
		}
		if !ok {
			continue
		}
		new, ok, err := safe(p.Source, p.Head, f.Path)
		if err != nil {
			return nil, nil, err
		}
		if ok && (old || new) {
			out = append(out, e)
			if f.Action == "move" {
				publicMoves[f.Path] = from
			}
		}
	}
	return out, publicMoves, nil
}
