package repoapi

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

// A recursive native dump follows mounted repositories. Build one bounded,
// shared path index from verified single-directory reads instead. Never fetch a
// mounted tree, symlink target or file body. Exhausting any bound is an error,
// not a plausible but incomplete language breakdown or search result.
const (
	publicCodeIndexDirectories = 512
	publicCodeIndexNodes       = 20_000
	publicCodeIndexNames       = 1 << 20
)

type publicCodeIndex struct {
	Files     []string
	Languages repositoryLanguages
}

var errPublicCodeIndexLimit = &apiError{http.StatusRequestEntityTooLarge, "the repository tree exceeds the browser index limit"}

func indexPublicCode(ctx context.Context, revision string, children func(context.Context, string) ([]publicCodeNode, error)) (publicCodeIndex, error) {
	out := publicCodeIndex{Files: []string{}}
	languages, err := aggregateLanguages(revision, func(add func(string, uint64) error) error {
		dirs := []string{""}
		count, bytes := 0, 0
		for i := 0; i < len(dirs); i++ {
			if err := ctx.Err(); err != nil {
				return err
			}
			nodes, err := children(ctx, dirs[i])
			if err != nil {
				return err
			}
			for _, n := range nodes {
				count++
				bytes += len(n.Path)
				if count > publicCodeIndexNodes || bytes > publicCodeIndexNames {
					return errPublicCodeIndexLimit
				}
				if n.Kind == "dir" {
					if len(dirs) >= publicCodeIndexDirectories || strings.Count(n.Path, "/") >= maxPinnedPreviewDepth {
						return errPublicCodeIndexLimit
					}
					dirs = append(dirs, n.Path)
					continue
				}
				// The link's own label belongs to this repository; its target does not.
				out.Files = append(out.Files, n.Path)
				if n.Regular {
					if n.Size < 0 {
						return errTrackedTree
					}
					if err := add(n.Path, uint64(n.Size)); err != nil {
						return err
					}
				}
			}
		}
		return nil
	})
	if err != nil {
		return publicCodeIndex{}, err
	}
	slices.Sort(out.Files)
	out.Languages = languages
	return out, nil
}
func (s *Server) sharedPublicCodeIndex(ctx context.Context, v *publicCodeView) (publicCodeIndex, error) {
	b, err := s.publicCodeDerived(ctx, v.scope, v.branch, "path-index", "", func(ctx context.Context) ([]byte, error) {
		select {
		case repositoryLanguageSlot <- struct{}{}:
			defer func() { <-repositoryLanguageSlot }()
		default:
			return nil, errPublicCodeBusy
		}
		result, err := indexPublicCode(ctx, v.branch.Revision, func(ctx context.Context, dir string) ([]publicCodeNode, error) {
			return s.publicCodeDirectory(ctx, v, dir)
		})
		if err != nil {
			return nil, err
		}
		return json.Marshal(result)
	})
	if err != nil {
		return publicCodeIndex{}, err
	}
	var out publicCodeIndex
	err = json.Unmarshal(b, &out)
	return out, err
}

func (s *Server) servePublicLanguages(w http.ResponseWriter, r *http.Request, user string, v *publicCodeView) {
	index, err := s.sharedPublicCodeIndex(r.Context(), v)
	if err != nil {
		writePublicCodeError(w, r, err)
		return
	}
	data, err := json.Marshal(index.Languages)
	s.sendPublicCodeJSON(w, r, user, v, data, err)
}
func (s *Server) servePublicFinder(w http.ResponseWriter, r *http.Request, user string, v *publicCodeView, needle string) {
	index, err := s.sharedPublicCodeIndex(r.Context(), v)
	if err != nil {
		writePublicCodeError(w, r, err)
		return
	}
	result := struct {
		Items     []treeEntryResponse `json:"items"`
		Truncated bool                `json:"truncated"`
	}{Items: []treeEntryResponse{}}
	needle = strings.ToLower(needle)
	for _, name := range index.Files {
		if !strings.Contains(strings.ToLower(name), needle) {
			continue
		}
		if len(result.Items) == 100 {
			result.Truncated = true
			break
		}
		result.Items = append(result.Items, treeEntryResponse{Path: name, Kind: "file"})
	}
	data, err := json.Marshal(result)
	s.sendPublicCodeJSON(w, r, user, v, data, err)
}

func (s *Server) servePublicLastChanges(w http.ResponseWriter, r *http.Request, user string, v *publicCodeView, dir, cursor string, offset int) {
	if cursor != "" && !isUUID(cursor) {
		fail(w, r, 422, "invalid last-change cursor")
		return
	}
	key := dir + "\x00" + cursor + "\x00" + strconv.Itoa(offset)
	page, err := s.publicCodeDerived(r.Context(), v.scope, v.branch, "last-changes", key, func(ctx context.Context) ([]byte, error) {
		return s.publicLastChangePage(ctx, v, dir, cursor, offset)
	})
	s.sendPublicCodeJSON(w, r, user, v, page, err)
}

func (s *Server) publicLastChangePage(ctx context.Context, v *publicCodeView, dir, cursor string, offset int) ([]byte, error) {
	// Use the established process-wide budget; a public scan never shares
	// mutable progress with the legacy caller-authenticated scan.
	select {
	case lastChangeSlot <- struct{}{}:
		defer func() { <-lastChangeSlot }()
	case <-time.After(150 * time.Millisecond):
		return nil, errPublicCodeBusy
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	sk := lastChangeKey{storage: "public:" + v.scope.Repo + ":" + v.scope.Native + ":" + v.scope.Storage + ":" + v.branch.ID, revision: v.branch.Revision, path: dir}
	scan, ok := s.lastChangeCache.find(sk, cursor)
	if !ok || cursor != "" && len(scan.changes) != offset {
		return nil, &apiError{410, "The last-change scan expired."}
	}
	if cursor == "" {
		nodes, err := s.publicCodeDirectory(ctx, v, dir)
		if err != nil {
			return nil, err
		}
		targets := make([]string, 0, min(len(nodes), lastChangeRowLimit))
		for _, n := range nodes {
			if len(targets) == lastChangeRowLimit {
				break
			}
			targets = append(targets, n.Path)
		}
		if len(targets) == 0 {
			return json.Marshal(lastChanges{Revision: v.branch.Revision, Changes: []lastChangeEntry{}, Complete: true})
		}
		scan = s.lastChangeCache.start(sk, targets, len(nodes) > len(targets))
	}
	// Advance transactionally: a timeout or revoked service lease after a
	// successful prefix must not consume the caller's page or strand its cursor.
	next := *scan
	next.pending = maps.Clone(scan.pending)
	next.changes = slices.Clone(scan.changes)
	prior := next.examined
	// Every position originates in the validated native first-parent history,
	// never in an arbitrary query parameter. Never request diff/file contents.
	err := s.withPublicCodeReader(ctx, v.scope, func(ctx context.Context, reader publicCodeReader) error {
		pin := func(rev string) string { return v.branch.ID + "@" + rev }
		events, err := s.publicCodeRun(ctx, reader, "history", "--oneline", "--revision", pin(next.position), strconv.Itoa(lastChangeBatch))
		if err != nil {
			return err
		}
		commits, err := lastChangeHistory(events, next.position)
		if err != nil {
			return err
		}
		next.advance(commits, func(parent, child string) ([]loreEvent, error) {
			// Leave time for the final authorization check and publishing a
			// valid partial page on slower instances.
			if deadline, ok := ctx.Deadline(); ok && next.examined > prior && time.Until(deadline) < time.Second {
				return nil, context.DeadlineExceeded
			}
			return s.publicCodeRun(ctx, reader, "revision", "diff", pin(parent), "--target", pin(child))
		})
		if prior == next.examined {
			return errLastChangeHistory
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	// Give each page its own continuation, even when it found no matching row.
	// Guests and members replay identical pages without advancing twice.
	next.cursor = uuid.NewString()
	*scan = next
	result := scan.result()
	result.Changes = result.Changes[offset:]
	if scan.done {
		delete(s.lastChangeCache.scans, sk)
	}
	return json.Marshal(result)
}
