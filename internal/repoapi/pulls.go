package repoapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
)

type pullBranch struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Category string `json:"category"`
	Latest   string `json:"latest"`
	Archived bool   `json:"archived"`
}

func (b pullBranch) label() string {
	if b.Category == "" {
		return b.Name
	}
	return b.Category + "/" + b.Name
}

func pullBranches(events []loreEvent) []pullBranch {
	branches := make([]pullBranch, 0)
	for _, event := range events {
		if event.TagName != "branchListEntry" {
			continue
		}
		var branch pullBranch
		if json.Unmarshal(event.Data, &branch) != nil || branch.Archived ||
			branch.ID == "" || branch.Name == "" || len(branch.label()) > 255 ||
			len(branch.Latest) != 64 || !isRevisionHash(branch.Latest) ||
			strings.Trim(branch.Latest, "0") == "" {
			continue
		}
		branches = append(branches, branch)
	}
	return branches
}

func (s *Server) branchesForPull(w http.ResponseWriter, r *http.Request) (string, *repository, []pullBranch, bool) {
	w.Header().Set("Cache-Control", "private, no-store")
	id, ok := s.caller(w, r, true)
	if !ok {
		return "", nil, nil, false
	}
	if repoID := r.PathValue("repo_id"); !isUUID(repoID) {
		fail(w, r, http.StatusUnprocessableEntity, "invalid repository ID")
		return "", nil, nil, false
	}
	repo, err := s.repositoryForView(r.Context(), r.PathValue("repo_id"), id)
	if err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return "", nil, nil, false
	}
	canPush, err := s.hasRepositoryPermission(r.Context(), repo, id, permPushRepository)
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "unable to check repository permissions")
		return "", nil, nil, false
	}
	if !canPush || !repo.PullsEnabled || repo.Archived || repo.ProvisioningState != "active" {
		fail(w, r, http.StatusForbidden, "pull requests cannot be created for this repository by this account")
		return "", nil, nil, false
	}
	path, err := s.repositoryWorkspace(r.Context(), repo)
	if err != nil || !s.requireLore(w, r) {
		if err != nil {
			fail(w, r, http.StatusInternalServerError, "unable to open repository storage")
		}
		return "", nil, nil, false
	}
	args := []string{"branch", "list"}
	offline := s.remote == ""
	if !offline {
		token, err := s.accessToken(r.Context(), id)
		if err != nil {
			fail(w, r, http.StatusServiceUnavailable, "native Lore credential unavailable")
			return "", nil, nil, false
		}
		args = []string{"--remote", "branch", "list"}
		if token != "" {
			args = append([]string{"--access-token", token}, args...)
		}
	}
	events, err := s.runLore(r.Context(), path, offline, args...)
	if err != nil {
		fail(w, r, http.StatusServiceUnavailable, "unable to read the repository's Lore branches")
		return "", nil, nil, false
	}
	return id, repo, pullBranches(events), true
}

func (s *Server) listPullBranches(w http.ResponseWriter, r *http.Request) {
	_, _, branches, ok := s.branchesForPull(w, r)
	if ok {
		writeJSON(w, http.StatusOK, branches)
	}
}

func (s *Server) createPull(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Title       string `json:"title"`
		Description string `json:"description"`
		Source      string `json:"source"`
		Target      string `json:"target"`
		Draft       bool   `json:"draft"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 80<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&request); err != nil || !errors.Is(dec.Decode(new(any)), io.EOF) {
		fail(w, r, http.StatusBadRequest, "invalid pull request payload")
		return
	}
	request.Title = strings.TrimSpace(request.Title)
	if request.Title == "" || utf8.RuneCountInString(request.Title) > 255 ||
		len(request.Description) > 32000 || request.Source == "" || request.Target == "" || request.Source == request.Target {
		fail(w, r, http.StatusUnprocessableEntity, "provide a title and two different Lore branches")
		return
	}
	id, repo, branches, ok := s.branchesForPull(w, r)
	if !ok {
		return
	}
	var source, target pullBranch
	for _, branch := range branches {
		if branch.ID == request.Source {
			source = branch
		}
		if branch.ID == request.Target {
			target = branch
		}
	}
	if source.ID == "" || target.ID == "" || strings.EqualFold(source.Latest, target.Latest) {
		fail(w, r, http.StatusUnprocessableEntity, "pick two available Lore branches with different revisions")
		return
	}
	pullID, now := uuid.NewString(), nowTimestamp()
	// Recheck current permission and repository state inside the insert.
	// Lore branch enumeration may have taken time; its result cannot authorize
	// a write after archive, deletion, or a collaborator revocation.
	result := s.orm.WithContext(r.Context()).Exec(`
		INSERT INTO pull_requests
			(id, repository_id, author_id, title, description, state, source_branch, target_branch, created_at, updated_at, base_revision, head_revision, source_branch_id, target_branch_id, draft)
		SELECT ?, r.id, ?, ?, ?, 'open', ?, ?, ?, ?, ?, ?, ?, ?, ?
		FROM repositories r
		WHERE r.id = ? AND r.archived = FALSE AND r.pulls_enabled = TRUE AND r.provisioning_state = 'active'
			AND (r.owner_id = ?
			  OR EXISTS (SELECT 1 FROM repository_collaborators c WHERE c.repository_id = r.id AND c.user_id = ? AND c.role IN ('write','admin'))
			  OR EXISTS (SELECT 1 FROM projects p JOIN memberships m ON m.organisation_id = p.organisation_id
			             WHERE p.id = r.project_id AND m.user_id = ? AND m.role IN ('developer','maintainer','owner')))
	`, pullID, id, request.Title, request.Description, source.label(), target.label(), now, now, target.Latest, source.Latest, source.ID, target.ID, request.Draft, repo.ID, id, id, id)
	if result.Error != nil {
		fail(w, r, http.StatusInternalServerError, "unable to create the pull request")
		return
	}
	if result.RowsAffected != 1 {
		fail(w, r, http.StatusForbidden, "repository permissions or settings changed")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"id": pullID})
}
