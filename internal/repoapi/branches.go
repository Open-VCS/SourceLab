package repoapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
)

func loreMillis(value int64) string {
	if value <= 0 || value >= 253402300800000 {
		return ""
	}
	return time.UnixMilli(value).UTC().Format(time.RFC3339)
}

func (s *Server) branchCatalog(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	user, repo, ok := s.workbenchRepo(w, r)
	if !ok || !s.requireLore(w, r) {
		return
	}
	if s.publicWorkbenchCatalog(w, r, user, repo, true) {
		return
	}
	dir, err := s.repositoryWorkspace(r.Context(), repo)
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "repository storage is unavailable")
		return
	}
	list, err := s.readWorkbenchBranches(r.Context(), dir, user)
	if err != nil {
		fail(w, r, http.StatusServiceUnavailable, "unable to list readable Lore branches")
		return
	}
	// A targeted list refresh may follow a publish or archive. Native list
	// responses can lag in either direction; an exact lookup always takes
	// precedence for the requested ID, even if the list already includes it.
	if include := r.URL.Query().Get("include"); s.remote != "" && fullMergeHash(include, 32) {
		events, lookupErr := s.runLoreLimited(r.Context(), dir, user, false, "--remote", "branch", "info", strings.ToLower(include))
		if lookupErr != nil {
			// Leave the rest of the catalog useful but don't show an active
			// row (or destructive action) for the branch we couldn't verify.
			events = nil
		}
		list = reconcileCatalogBranch(list, include, events)
	}
	args := []string{"repository", "info"}
	if s.remote != "" {
		args = append([]string{"--remote"}, args...)
	}
	events, _ := s.runLoreLimited(r.Context(), dir, user, s.remote == "", args...)
	defaultID := readDefaultBranch(events)
	writeJSON(w, http.StatusOK, map[string]any{
		"branches": list, "default_id": defaultID, "can_publish": s.remote != "",
	})
}

func reconcileCatalogBranch(list []workbenchBranch, id string, events []loreEvent) []workbenchBranch {
	position := slices.IndexFunc(list, func(row workbenchBranch) bool { return strings.EqualFold(row.ID, id) })
	// The exact lookup does not report the local current-branch flag.
	wasCurrent := position >= 0 && list[position].Current
	list = slices.DeleteFunc(list, func(row workbenchBranch) bool { return strings.EqualFold(row.ID, id) })
	if exact, live := branchFromInfo(events, id); live {
		exact.Current = wasCurrent
		if position < 0 {
			position = len(list)
		}
		return slices.Insert(list, position, exact)
	}
	return list
}

func branchFromInfo(events []loreEvent, id string) (workbenchBranch, bool) {
	for _, event := range events {
		if event.TagName != "branchInfo" {
			continue
		}
		var row struct {
			pullBranch
			LatestRemote string `json:"latestRemote"`
			Created      int64  `json:"created"`
		}
		if json.Unmarshal(event.Data, &row) == nil && strings.EqualFold(row.ID, id) &&
			row.Name != "" && !row.Archived && fullMergeHash(row.LatestRemote, 64) {
			return workbenchBranch{ID: row.ID, Name: row.Name, Category: row.Category,
				Revision: row.LatestRemote, CreatedAt: loreMillis(row.Created)}, true
		}
	}
	return workbenchBranch{}, false
}

type branchTipMetadata struct {
	Revision    string `json:"revision"`
	Summary     string `json:"summary"`
	CommittedAt string `json:"committed_at"`
}

func parseBranchTip(events []loreEvent, revision string) (branchTipMetadata, bool) {
	result := branchTipMetadata{Revision: revision}
	found := false
	for _, event := range events {
		switch event.TagName {
		case "revisionHistoryEntry":
			if found {
				return result, true
			}
			var row loreHistoryEntry
			if json.Unmarshal(event.Data, &row) != nil || !strings.EqualFold(row.Revision, revision) {
				return result, false
			}
			found = true
		case "metadata":
			if !found {
				continue
			}
			var row loreMetadata
			if json.Unmarshal(event.Data, &row) != nil {
				continue
			}
			switch row.Key {
			case "message":
				var summary string
				if json.Unmarshal(row.Value.Data, &summary) == nil {
					line, _, _ := strings.Cut(summary, "\n")
					text := []rune(strings.TrimSpace(line))
					if len(text) > 240 {
						text = append(text[:239], '…')
					}
					result.Summary = string(text)
				}
			case "timestamp":
				var millis int64
				if json.Unmarshal(row.Value.Data, &millis) == nil {
					result.CommittedAt = loreMillis(millis)
				}
			}
		}
	}
	return result, found
}

func (s *Server) branchTip(w http.ResponseWriter, r *http.Request) {
	user, repo, ok := s.workbenchRepo(w, r)
	if !ok || !s.requireLore(w, r) {
		return
	}
	id, revision := r.PathValue("branch_id"), r.URL.Query().Get("revision")
	if !fullMergeHash(id, 32) || !fullMergeHash(revision, 64) {
		fail(w, r, http.StatusUnprocessableEntity, "invalid Lore branch or revision")
		return
	}
	dir, err := s.repositoryWorkspace(r.Context(), repo)
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "repository storage is unavailable")
		return
	}
	args := []string{"history", "--revision", id + "@" + revision, "1"}
	if s.remote != "" {
		args = append([]string{"--remote"}, args...)
	}
	ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
	defer cancel()
	token, err := s.accessToken(ctx, user)
	if err != nil && s.remote != "" {
		fail(w, r, http.StatusServiceUnavailable, "native Lore credential unavailable")
		return
	}
	if s.remote != "" && token != "" {
		args = append([]string{"--access-token", token}, args...)
	}
	events, err := s.runLore(ctx, dir, s.remote == "", args...)
	// Stock Lore may emit useful verified history before reporting a later
	// metadata error. Our CLI adapter discards failed output; don't guess.
	if err == nil {
		if value, ok := parseBranchTip(events, revision); ok {
			writeJSON(w, http.StatusOK, value)
			return
		}
	}
	fail(w, r, http.StatusServiceUnavailable, "branch tip metadata is unavailable")
}

var webBranchName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*(/[A-Za-z0-9][A-Za-z0-9._-]*)*$`)

type createBranchInput struct {
	Name     string `json:"name"`
	From     string `json:"from"`
	Revision string `json:"revision"`
}

func (s *Server) createWorkbenchBranch(w http.ResponseWriter, r *http.Request) {
	user, repo, ok := s.workbenchRepo(w, r)
	if !ok || !s.requireLore(w, r) {
		return
	}
	if user == "" {
		fail(w, r, http.StatusUnauthorized, "sign in to create a branch")
		return
	}
	allowed, err := s.hasRepositoryPermission(r.Context(), repo, user, permPushRepository)
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "unable to check repository permissions")
		return
	}
	if !allowed || repo.Archived || repo.ProvisioningState != "active" || s.remote == "" {
		fail(w, r, http.StatusForbidden, "branches cannot be created for this repository")
		return
	}
	var input createBranchInput
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&input) != nil || decoder.Decode(new(any)) != io.EOF || len(input.Name) > 128 ||
		!webBranchName.MatchString(input.Name) || fullMergeHash(input.Name, 32) ||
		!fullMergeHash(input.From, 32) || !fullMergeHash(input.Revision, 64) {
		fail(w, r, http.StatusUnprocessableEntity, "provide a valid branch name, source branch, and source revision")
		return
	}
	dir, err := s.repositoryWorkspace(r.Context(), repo)
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "repository storage is unavailable")
		return
	}
	token, err := s.accessToken(r.Context(), user)
	if err != nil {
		fail(w, r, http.StatusServiceUnavailable, "native Lore credential unavailable")
		return
	}
	tip, err := s.actualMergeBranch(r.Context(), dir, token, input.From)
	if err != nil || !strings.EqualFold(tip, input.Revision) {
		fail(w, r, http.StatusConflict, "the source branch changed or is no longer available; refresh and try again")
		return
	}
	list, err := s.readWorkbenchBranches(r.Context(), dir, user)
	if err != nil {
		fail(w, r, http.StatusServiceUnavailable, "unable to check existing Lore branches")
		return
	}
	for _, row := range list {
		if strings.EqualFold((pullBranch{Name: row.Name, Category: row.Category}).label(), input.Name) {
			fail(w, r, http.StatusConflict, "a branch with that name already exists")
			return
		}
	}
	branch, err := s.publishBranch(r.Context(), repo, token, input)
	if err != nil {
		fail(w, r, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, branch)
}

func (s *Server) publishBranch(ctx context.Context, repo *repository, token string, in createBranchInput) (workbenchBranch, error) {
	parent := filepath.Join(s.root, ".sourcelab-branches")
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return workbenchBranch{}, errors.New("unable to open isolated branch storage")
	}
	stage, err := os.MkdirTemp(parent, "create-")
	if err != nil {
		return workbenchBranch{}, errors.New("unable to open isolated branch storage")
	}
	defer os.RemoveAll(stage)
	dir := filepath.Join(stage, "clone")
	_, err = s.mergeLore(ctx, stage, token, false, "clone", "--revision", in.From+"@"+in.Revision,
		"--max-size", fmt.Sprint(mergeMaxBytes), s.remoteURL(repo), dir)
	if err != nil || !mergeCloneMatches(dir, repo) {
		return workbenchBranch{}, errors.New("unable to open the pinned source in an isolated Lore workspace")
	}
	rows, err := s.mergeLore(ctx, dir, "", true, "branch", "list")
	if err != nil || !hasMergeBranch(rows, in.From, in.Revision) {
		return workbenchBranch{}, errors.New("the isolated source did not match the selected branch")
	}
	newID := strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err := s.mergeLore(ctx, dir, token, false, "branch", "create", "--id", newID, in.Name); err != nil {
		return workbenchBranch{}, errors.New("Lore did not accept that branch name or source")
	}
	rows, err = s.mergeLore(ctx, dir, "", true, "branch", "list")
	verified := false
	for _, row := range rows {
		var data struct {
			pullBranch
			Current bool `json:"isCurrent"`
		}
		if row.TagName == "branchListEntry" && json.Unmarshal(row.Data, &data) == nil && data.Current &&
			data.ID == newID && data.label() == in.Name && data.Latest == in.Revision {
			verified = true
		}
	}
	if err != nil || !verified {
		return workbenchBranch{}, errors.New("Lore did not prepare the requested branch")
	}
	// Plain push on the verified newly-created branch. The source is never
	// switched or advanced in the shared workspace and force is never used.
	_, _ = s.mergeLore(ctx, dir, token, false, "push")
	tip, err := s.actualMergeBranch(ctx, dir, token, newID)
	if err != nil || !strings.EqualFold(tip, in.Revision) {
		return workbenchBranch{}, errors.New("Lore did not confirm publication; refresh the list before retrying")
	}
	return workbenchBranch{ID: newID, Name: in.Name, Revision: in.Revision, CreatedAt: time.Now().UTC().Format(time.RFC3339)}, nil
}
