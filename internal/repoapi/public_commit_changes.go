package repoapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/Open-VCS/SourceLab/internal/lore"
)

// Public commit links carry a branch as a lookup hint, never a grant. Start
// at its verified public tip, not the hash from the URL. Verify parent edges
// before using them as the next read. Cache pages by their proven starting
// revision so visits to different commits share work even on a cold checkout.
func (s *Server) publishedCommitAncestor(ctx context.Context, scope publicCodeScope, b workbenchBranch, want string) (bool, error) {
	if b.Revision == "" {
		return false, nil
	}
	graph := make(map[string]branchParents)
	visited := make(map[string]bool)
	pending := []string{b.Revision}
	calls := 0
	for len(pending) > 0 {
		pin := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		if pin == emptyCommitParent || visited[pin] {
			continue
		}
		if pin == want {
			return true, nil
		}
		visited[pin] = true
		if _, ok := graph[pin]; !ok {
			if calls >= branchHistoryCalls || len(graph) >= branchHistoryLimit {
				return false, errBranchHistory
			}
			calls++
			raw, err := s.publicCodeBytes(ctx, scope, b, "commit-ancestry", pin, func(ctx context.Context, reader publicCodeReader) ([]byte, error) {
				events, err := s.publicCodeRun(ctx, reader, "history", "--oneline", "--revision", b.ID+"@"+pin, strconv.Itoa(branchHistoryBatch))
				if err != nil {
					return nil, err
				}
				page := map[string]branchParents{}
				if !verifiedPublicCommitHistory(page, scope.Native, pin, events) {
					return nil, errBranchHistory
				}
				return json.Marshal(page)
			})
			if err != nil {
				return false, err
			}
			if err = json.Unmarshal(raw, &graph); err != nil {
				return false, err
			}
			if _, ok := graph[pin]; !ok || len(graph) > branchHistoryLimit {
				return false, errBranchHistory
			}
		}
		parents := graph[pin]
		if parents[0] == want || parents[1] == want {
			return true, nil
		}
		// Walk first-parent history first, as shown in the Commits list.
		pending = append(pending, parents[1], parents[0])
	}
	return false, nil
}

// A stock history page contains one native repository header. The following
// first-parent chain must start at the requested, previously proven pin.
func verifiedPublicCommitHistory(page map[string]branchParents, native, pin string, events []loreEvent) bool {
	seen := false
	for _, event := range events {
		switch event.TagName {
		case "revisionHistory":
			var header struct{ Repository string }
			if seen || json.Unmarshal(event.Data, &header) != nil || !strings.EqualFold(header.Repository, native) {
				return false
			}
			seen = true
		case "revisionHistoryEntry":
			if !seen {
				return false
			}
		}
	}
	return seen && addBranchHistory(page, pin, events, branchHistoryBatch)
}

func (s *Server) servePublishedCommit(ctx context.Context, w http.ResponseWriter, r *http.Request, repo *repository, user, revision, parent string) bool {
	if s.publicCode == nil || !repo.isPublic() || repo.Archived {
		return false
	}
	scope, eligible, err := s.publicCodeScope(ctx, repo.ID, user)
	if err != nil {
		writePublicCodeError(w, r, err)
		return true
	}
	if !eligible || scope.Archived {
		return false
	}
	selector := r.URL.Query().Get("branch")
	if selector == "" {
		selector = "default"
	}
	// An obsolete optional branch hint or unavailable shared reader must not
	// take away a signed-in caller's independent native read authorization.
	// Recheck the unchanged public scope first; never fall back on a changed
	// audience, invalid selector, exhausted capacity or failed pin validation.
	failShared := func(err error, obsoleteHint bool) bool {
		if user != "" && (errors.Is(err, errPublicCodeUnavailable) || (obsoleteHint && errors.Is(err, errPublicCodeGone))) {
			if scopeErr := s.currentPublicCode(ctx, scope); scopeErr == nil {
				return false
			} else {
				err = scopeErr
			}
		}
		writePublicCodeError(w, r, err)
		return true
	}
	branch, err := s.publicCodeBranch(ctx, scope, selector)
	if err != nil {
		return failShared(err, selector != "default")
	}
	ok, err := s.publishedCommitAncestor(ctx, scope, branch, revision)
	if err != nil && !errors.Is(err, errBranchHistory) {
		return failShared(err, false)
	}
	if !ok {
		// A bounded proof cannot authorize unlisted or arbitrarily deep pins.
		// Preserve the old caller-scoped exact-revision path for such links;
		// it never receives a public service credential.
		if err := s.currentPublicCode(ctx, scope); err != nil {
			writePublicCodeError(w, r, err)
			return true
		}
		return false
	}
	limits := s.configuration.DiffDisplayLimits()
	key, _ := json.Marshal([]any{revision, parent, limits})
	data, err := s.publicCode.get(ctx, publicCodeCacheKey{Scope: scope, Branch: branch.ID, Revision: branch.Revision, Kind: "commit-changes", Path: string(key)}, publicCodeBytesTTL, func(ctx context.Context) ([]byte, error) {
		var detail commitChanges
		err := s.withPublicCodeReader(ctx, scope, func(ctx context.Context, reader publicCodeReader) error {
			pin := branch.ID + "@" + revision
			info, err := s.publicCodeRun(ctx, reader, "revision", "info", pin)
			if err != nil {
				return err
			}
			var valid bool
			detail, valid = parseCommitDetail(info, scope.Native, revision)
			if !valid {
				return errPinnedRootUnverified
			}
			if parent == "2" && len(detail.Parents) != 2 {
				return &apiError{422, "commit has no second parent"}
			}
			authors := []historyEntryResponse{detail.historyEntryResponse}
			s.attachHistoryAuthors(ctx, authors)
			detail.historyEntryResponse = authors[0]
			if len(detail.Parents) == 0 {
				events, err := s.publicCodeRun(ctx, reader, "repository", "dump", "--revision", pin)
				if err != nil {
					return err
				}
				files, links, err := initialCommitFiles(events, scope.Native, revision)
				if err != nil {
					return err
				}
				detail.InitialFiles = &files
				detail.ExcludedLinks = links
			} else {
				detail.SelectedParent = 1
				if parent == "2" {
					detail.SelectedParent = 2
				}
				base := detail.Parents[detail.SelectedParent-1]
				result, err := s.comparePublicPins(ctx, reader, repo.ID, publicComparisonPins{branch.ID, branch.ID, base, revision}, limits)
				if err != nil {
					return err
				}
				detail.Comparison = &result
			}
			return nil
		})
		if errors.Is(err, lore.ErrOutputLimit) && detail.Revision != "" {
			detail.ChangeError = "This commit is too large to display all changes here. Browse files at this revision instead."
			return json.Marshal(detail)
		}
		if err != nil {
			return nil, err
		}
		return json.Marshal(detail)
	})
	if err == nil {
		var current workbenchBranch
		current, err = s.publicCodeBranch(ctx, scope, branch.ID)
		if err == nil && !strings.EqualFold(current.Revision, branch.Revision) {
			err = errPublicCodeChanged
		}
	}
	if err != nil {
		return failShared(err, false)
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(data)
	return true
}
