package repoapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/Open-VCS/SourceLab/internal/lore"
)

var emptyCommitParent = strings.Repeat("0", 64)

const maxInitialCommitPaths = 4096

type commitChanges struct {
	historyEntryResponse
	Parents        []string         `json:"parents"`
	SelectedParent int              `json:"selected_parent"`
	Comparison     *compareResponse `json:"comparison,omitempty"`
	InitialFiles   *[]string        `json:"initial_files,omitempty"`
	ExcludedLinks  int              `json:"excluded_links,omitempty"`
	ChangeError    string           `json:"change_error,omitempty"`
}

func (s *Server) getCommitChanges(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	user, ok := s.caller(w, r, false)
	if !ok {
		return
	}
	id := r.PathValue("repo_id")
	revision := strings.ToLower(r.URL.Query().Get("revision"))
	parent := r.URL.Query().Get("parent")
	if !isUUID(id) || !fullMergeHash(revision, 64) || (parent != "" && parent != "1" && parent != "2") {
		fail(w, r, http.StatusUnprocessableEntity, "provide an exact Lore revision and a valid parent")
		return
	}
	repo, err := s.repositoryForView(r.Context(), id, user)
	if err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return
	}
	if repo.ProvisioningState != "active" {
		fail(w, r, http.StatusNotFound, "commit not found")
		return
	}
	if !s.requireLore(w, r) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	if s.servePublishedCommit(ctx, w, r, repo, user, revision, parent) {
		return
	}
	dir, err := s.repositoryWorkspace(ctx, repo)
	if err != nil || !mergeCloneMatches(dir, repo) {
		fail(w, r, http.StatusServiceUnavailable, "repository history is unavailable")
		return
	}
	events, err := s.commitRead(ctx, dir, user, "revision", "info", revision)
	if err != nil {
		if ctx.Err() != nil {
			fail(w, r, http.StatusServiceUnavailable, "repository history is busy")
		} else {
			fail(w, r, http.StatusNotFound, "commit not found")
		}
		return
	}
	detail, ok := parseCommitDetail(events, *repo.LoreRepositoryID, revision)
	if !ok {
		fail(w, r, http.StatusNotFound, "commit not found")
		return
	}
	authors := []historyEntryResponse{detail.historyEntryResponse}
	s.attachHistoryAuthors(ctx, authors)
	detail.historyEntryResponse = authors[0]

	if parent == "2" && len(detail.Parents) != 2 {
		fail(w, r, http.StatusUnprocessableEntity, "commit has no second parent")
		return
	}
	if len(detail.Parents) == 0 {
		events, err = s.commitRead(ctx, dir, user, "repository", "dump", "--revision", revision)
		if err == nil {
			var files []string
			files, detail.ExcludedLinks, err = initialCommitFiles(events, *repo.LoreRepositoryID, revision)
			if err == nil {
				detail.InitialFiles = &files
			}
		}
	} else {
		detail.SelectedParent = 1
		if parent == "2" {
			detail.SelectedParent = 2
		}
		base := detail.Parents[detail.SelectedParent-1]
		events, err = s.diffEvents(ctx, dir, user, base, revision)
		if err == nil {
			comparison := s.comparison(ctx, dir, user, id, base, revision, events, false)
			detail.Comparison = &comparison
		}
	}
	if err != nil {
		detail.ChangeError = "Changes could not be loaded. Try again or browse files at this revision."
		if errors.Is(err, lore.ErrOutputLimit) {
			detail.ChangeError = "This commit is too large to display all changes here. Browse files at this revision instead."
		}
	}
	writeJSON(w, http.StatusOK, detail)
}

func (s *Server) commitRead(ctx context.Context, dir, user string, args ...string) ([]loreEvent, error) {
	events, err := s.runLoreLimited(ctx, dir, user, true, args...)
	if err != nil && s.remote != "" && ctx.Err() == nil && !errors.Is(err, lore.ErrOutputLimit) {
		return s.runLoreLimited(ctx, dir, user, false, append([]string{"--remote"}, args...)...)
	}
	return events, err
}

func parseCommitDetail(events []loreEvent, repo, revision string) (commitChanges, bool) {
	detail := commitChanges{
		historyEntryResponse: historyEntryResponse{Revision: revision, Summary: "No message"},
		Parents:              []string{},
	}
	found, complete := false, false
	for _, event := range events {
		if complete {
			break // Lore can append unrelated background logs after the command completes.
		}
		switch event.TagName {
		case "revisionInfo":
			var row struct {
				Repository, Revision string
				Parent               []string
			}
			if found || json.Unmarshal(event.Data, &row) != nil || !strings.EqualFold(row.Repository, repo) ||
				!strings.EqualFold(row.Revision, revision) || len(row.Parent) != 2 {
				return detail, false
			}
			for i, parent := range row.Parent {
				parent = strings.ToLower(parent)
				if parent == emptyCommitParent {
					continue
				}
				if !fullMergeHash(parent, 64) || parent == revision || (i == 1 && (len(detail.Parents) != 1 || parent == detail.Parents[0])) {
					return detail, false
				}
				detail.Parents = append(detail.Parents, parent)
			}
			found = true
		case "metadata":
			var field loreMetadata
			if !found || json.Unmarshal(event.Data, &field) != nil {
				continue
			}
			switch field.Key {
			case "message":
				var message string
				if json.Unmarshal(field.Value.Data, &message) == nil && strings.TrimSpace(message) != "" {
					detail.Summary = message
				}
			case "timestamp":
				var millis int64
				if json.Unmarshal(field.Value.Data, &millis) == nil && millis > 0 && millis < 253402300800000 {
					detail.CommittedAt = time.UnixMilli(millis).UTC().Format(time.RFC3339)
				}
			case "created-by":
				var user string
				if json.Unmarshal(field.Value.Data, &user) == nil && isUUID(user) {
					detail.authorID = user
				}
			}
		case "complete":
			var result struct{ Status *int }
			if !found || json.Unmarshal(event.Data, &result) != nil || result.Status == nil || *result.Status != 0 {
				return detail, false
			}
			complete = true
		}
	}
	return detail, found && complete
}

// The zero parent is a sentinel and the native patch command cannot compare
// against it. Enumerate the files added to an empty tree without reading
// their contents or treating repository links as ordinary added files.
func initialCommitFiles(events []loreEvent, repo, revision string) ([]string, int, error) {
	for _, event := range events {
		if event.TagName == "repositoryDumpBegin" {
			var header struct{ Repository string }
			if json.Unmarshal(event.Data, &header) != nil || !strings.EqualFold(header.Repository, repo) {
				return nil, 0, errTrackedTree
			}
		}
	}
	files := []string{}
	excluded, err := walkTrackedFiles(events, revision, func(name string, _ uint64) error {
		if len(files) >= maxInitialCommitPaths {
			return lore.ErrOutputLimit
		}
		files = append(files, name)
		return nil
	})
	if err != nil {
		return nil, 0, err
	}
	sort.Strings(files)
	return files, excluded, nil
}
