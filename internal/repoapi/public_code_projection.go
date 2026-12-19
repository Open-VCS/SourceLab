package repoapi

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
)

type publicCodeCatalog struct {
	Branches  []workbenchBranch
	DefaultID string
}
type publicCodeReader struct{ Workdir, Token, Native string }

// This data plane has no caller credential. It operates only on repositories
// that an anonymous request could view, through the existing 20-second
// repository-bound, read-only service lease. It never lends the lease to a
// browser. Callers' actions, linked repositories and explicit history are not
// eligible for this projection.
func (s *Server) publicCodeScope(ctx context.Context, repoID, actor string) (publicCodeScope, bool, error) {
	var zero publicCodeScope
	if s.publicCode == nil {
		return zero, false, nil
	}
	repo, err := s.repositoryForView(ctx, repoID, actor)
	if err != nil {
		return zero, false, err
	}
	if !repo.isPublic() || !repo.isUserVisible() || repo.LoreRepositoryID == nil {
		return zero, false, nil
	}
	native := *repo.LoreRepositoryID
	if !fullMergeHash(native, 32) || !validLoreRemoteName(repo.LoreRemoteName) {
		return zero, false, errPublicCodeUnavailable
	}
	return publicCodeScope{Repo: repo.ID, Native: strings.ToLower(native), Owner: repo.OwnerID, Storage: repo.StorageID, Remote: repo.LoreRemoteName, Archived: repo.Archived}, true, nil
}

// Match both identities and owner again before publishing or serving. A hot
// in-memory entry must not survive a private/archive switch or reassignment.
func (s *Server) currentPublicCode(ctx context.Context, scope publicCodeScope) error {
	current, ok, err := s.publicCodeScope(ctx, scope.Repo, "")
	if err != nil {
		return err
	}
	if !ok || current != scope {
		return errPublicCodeGone
	}
	var count int64
	err = s.orm.WithContext(ctx).Table("users").Where("id = ? AND suspended = FALSE", scope.Owner).Count(&count).Error
	if err != nil {
		return err
	}
	if count != 1 {
		return errPublicCodeGone
	}
	return nil
}
func (s *Server) withPublicCodeReader(ctx context.Context, scope publicCodeScope, load func(context.Context, publicCodeReader) error) error {
	if err := s.currentPublicCode(ctx, scope); err != nil {
		return err
	}
	// Cap waiting work too; concurrent requests for a page's different
	// projections may wait briefly without launching one process per visitor.
	select {
	case s.publicCode.readQueue <- struct{}{}:
		defer func() { <-s.publicCode.readQueue }()
	default:
		return errPublicCodeBusy
	}
	select {
	case s.publicCode.readers <- struct{}{}:
		defer func() { <-s.publicCode.readers }()
	case <-ctx.Done():
		return ctx.Err()
	case <-s.publicCode.ctx.Done():
		return s.publicCode.ctx.Err()
	}
	repo := &repository{ID: scope.Repo, StorageID: scope.Storage, LoreRepositoryID: &scope.Native, LoreRemoteName: scope.Remote}
	dir, err := s.repositoryWorkspace(ctx, repo)
	if err != nil || !mergeCloneMatches(dir, repo) {
		return errPublicCodeUnavailable
	}
	ctx, cancel := context.WithTimeout(ctx, publicCodeReadLimit)
	defer cancel()
	token, release, err := s.tokens.(branchReadTokens).LoreBranchReadToken(ctx, scope.Owner, scope.Repo, scope.Native)
	if release != nil {
		defer release()
	}
	if err != nil || token == "" || release == nil {
		return errPublicCodeUnavailable
	}
	if err := load(ctx, publicCodeReader{dir, token, scope.Native}); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return s.currentPublicCode(ctx, scope)
}

// The stock managed server authenticates BranchList at the repository (not
// user/branch) read scope; the unfiltered list enumerates live branches.
// Never use an event-named branch, an archived entry or a foreign native ID
// as a grant. On stock, the list's "latest" may lag a completed push; it is
// only a catalog, never the authority for a selected branch's current tip.
func (s *Server) publicCodeCatalog(ctx context.Context, scope publicCodeScope) (publicCodeCatalog, error) {
	var out publicCodeCatalog
	data, err := s.publicCode.get(ctx, publicCodeCacheKey{Scope: scope, Kind: "catalog"}, publicCodeFresh, func(ctx context.Context) ([]byte, error) {
		var value publicCodeCatalog
		err := s.withPublicCodeReader(ctx, scope, func(ctx context.Context, r publicCodeReader) error {
			info, e := s.publicCodeRun(ctx, r, "repository", "info")
			if e != nil {
				return e
			}
			value.DefaultID = verifiedArchiveDefault(info, scope.Native)
			if value.DefaultID == "" {
				return errPublicCodeUnavailable
			}
			list, e := s.publicCodeRun(ctx, r, "branch", "list")
			if e != nil {
				return e
			}
			if _, e = confirmedRemoteBranchesLimited(list, true, maxCompareOutputBytes); e != nil {
				return errPublicCodeUnavailable
			}
			value.Branches = parseWorkbenchBranches(list)
			for _, event := range list {
				if event.TagName != "branchListEntry" {
					continue
				}
				var row pullBranch
				if json.Unmarshal(event.Data, &row) == nil && !row.Archived && row.Name != "" && row.Latest == strings.Repeat("0", 64) {
					value.Branches = append(value.Branches, workbenchBranch{ID: row.ID, Name: row.Name, Category: row.Category})
				}
			}
			// "current" is normally the server workspace's selected branch.
			// Public Code has no personal workspace: mark the native default.
			for i := range value.Branches {
				value.Branches[i].Current = value.Branches[i].ID == value.DefaultID
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
		return json.Marshal(value)
	})
	if err != nil {
		return out, err
	}
	if err = s.currentPublicCode(ctx, scope); err != nil {
		return out, err
	}
	if err = json.Unmarshal(data, &out); err != nil {
		return out, errPublicCodeUnavailable
	}
	return out, nil
}
func (s *Server) publicCodeBranch(ctx context.Context, scope publicCodeScope, selector string) (workbenchBranch, error) {
	var out workbenchBranch
	if selector != "default" && !fullMergeHash(selector, 32) {
		return out, &apiError{422, "invalid public Code branch"}
	}
	catalog, err := s.publicCodeCatalog(ctx, scope)
	if err != nil {
		return out, err
	}
	id := strings.ToLower(selector)
	if id == "default" {
		id = catalog.DefaultID
	}
	if !slices.ContainsFunc(catalog.Branches, func(row workbenchBranch) bool { return row.ID == id }) {
		return out, errPublicCodeGone
	}
	data, err := s.publicCode.get(ctx, publicCodeCacheKey{Scope: scope, Branch: id, Kind: "tip"}, publicCodeFresh, func(ctx context.Context) ([]byte, error) {
		var value workbenchBranch
		err := s.withPublicCodeReader(ctx, scope, func(ctx context.Context, r publicCodeReader) error {
			events, e := s.publicCodeRun(ctx, r, "branch", "info", id)
			if e != nil {
				return e
			}
			head, e := confirmedBranchTip(events, id)
			if e != nil {
				return errPublicCodeUnavailable
			}
			if head.ID != id {
				// confirmedBranchTip accepted a complete exact response but
				// found an archived or unborn branch. Only an explicitly live
				// branch with the native zero revision is a verified empty view.
				for _, event := range events {
					if event.TagName != "branchInfo" {
						continue
					}
					var row struct {
						pullBranch
						LatestRemote string
					}
					if json.Unmarshal(event.Data, &row) == nil && row.ID == id && row.Name != "" && !row.Archived && row.LatestRemote == strings.Repeat("0", 64) {
						value = workbenchBranch{ID: id, Name: row.Name, Category: row.Category}
						return nil
					}
				}
				return errPublicCodeGone
			}
			var ok bool
			value, ok = branchFromInfo(events, id)
			if !ok || !strings.EqualFold(value.Revision, head.Revision) {
				return errPublicCodeUnavailable
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
		return json.Marshal(value)
	})
	if err != nil {
		return out, err
	}
	if err = s.currentPublicCode(ctx, scope); err != nil {
		return out, err
	}
	if json.Unmarshal(data, &out) != nil {
		return out, errPublicCodeUnavailable
	}
	out.Current = id == catalog.DefaultID
	return out, nil
}
func (s *Server) publicCodeBytes(ctx context.Context, scope publicCodeScope, branch workbenchBranch, kind, key string, load func(context.Context, publicCodeReader) ([]byte, error)) ([]byte, error) {
	return s.publicCodeDerived(ctx, scope, branch, kind, key, func(ctx context.Context) ([]byte, error) {
		var data []byte
		err := s.withPublicCodeReader(ctx, scope, func(ctx context.Context, r publicCodeReader) error {
			var err error
			data, err = load(ctx, r)
			return err
		})
		return data, err
	})
}

// A derived result can share narrower cached inputs (directory entries, for
// example) without reserving a nested native reader or leaking its lease.
func (s *Server) publicCodeDerived(ctx context.Context, scope publicCodeScope, branch workbenchBranch, kind, key string, load func(context.Context) ([]byte, error)) ([]byte, error) {
	if len(key) > 8192 || len(kind) > 64 {
		return nil, &apiError{422, "public Code cache key is too long"}
	}
	check := func(ctx context.Context) error {
		fresh, err := s.publicCodeBranch(ctx, scope, branch.ID)
		if err != nil {
			return err
		}
		if fresh.Revision != branch.Revision {
			return errPublicCodeChanged
		}
		return nil
	}
	if err := check(ctx); err != nil {
		return nil, err
	}
	k := publicCodeCacheKey{Scope: scope, Branch: branch.ID, Revision: branch.Revision, Kind: kind, Path: key}
	data, err := s.publicCode.get(ctx, k, publicCodeBytesTTL, func(ctx context.Context) ([]byte, error) {
		data, err := load(ctx)
		if err != nil {
			return nil, err
		}
		if len(data) > publicCodeItemLimit(kind) {
			return nil, &apiError{413, "public Code response exceeds its browser cache limit"}
		}
		return data, nil
	})
	if err != nil {
		return nil, err
	}
	if err = check(ctx); err != nil {
		return nil, err
	}
	return data, nil
}
func (s *Server) warmPublicCodeBranch(ctx context.Context, key branchUpdateKey) {
	var repoID string
	result := s.orm.WithContext(ctx).Table("repositories").Select("id").Where("lore_repository_id=? AND visibility='public' AND provisioning_state='active' AND archived=FALSE", key.native).Limit(1).Scan(&repoID)
	if result.Error != nil || result.RowsAffected != 1 {
		return
	}
	scope, ok, err := s.publicCodeScope(ctx, repoID, "")
	if err != nil || !ok || scope.Native != key.native {
		return
	}
	branch, err := s.publicCodeBranch(ctx, scope, key.branch)
	if errors.Is(err, errPublicCodeChanged) && ctx.Err() == nil {
		branch, err = s.publicCodeBranch(ctx, scope, key.branch)
	}
	if err == nil && branch.Revision != "" {
		s.warmPublicCodeRoot(ctx, scope, branch)
	}
}
