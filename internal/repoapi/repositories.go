package repoapi

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Open-VCS/SourceLab/internal/instance"
	"github.com/google/uuid"
)

// newLoreRepositoryID allocates the immutable 32-character lowercase
// hexadecimal identifier stock Lore requires. It is persisted before any
// remote call so an interrupted create can be retried idempotently with the
// same identity.
func newLoreRepositoryID() (string, error) {
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("generate Lore repository ID: %w", err)
	}
	return hex.EncodeToString(raw), nil
}

// validLoreRepositoryID reports whether value is the 32-character lowercase
// hexadecimal identifier stock Lore uses.
func validLoreRepositoryID(value string) bool {
	if len(value) != 32 {
		return false
	}
	for _, char := range value {
		if !strings.ContainsRune("0123456789abcdef", char) {
			return false
		}
	}
	return true
}

type createRepositoryRequest struct {
	Slug        string `json:"slug"`
	Description string `json:"description"`
	Visibility  string `json:"visibility"`
}

type updateRepositoryRequest struct {
	Slug          *string `json:"slug"`
	Description   *string `json:"description"`
	Visibility    *string `json:"visibility"`
	Archived      *bool   `json:"archived"`
	IssuesEnabled *bool   `json:"issues_enabled"`
	PullsEnabled  *bool   `json:"pulls_enabled"`
}

type repositoryResponse struct {
	ID                string  `json:"id"`
	ProjectID         string  `json:"project_id"`
	Slug              string  `json:"slug"`
	Description       string  `json:"description"`
	Visibility        string  `json:"visibility"`
	Archived          bool    `json:"archived"`
	IssuesEnabled     bool    `json:"issues_enabled"`
	PullsEnabled      bool    `json:"pulls_enabled"`
	ProvisioningState string  `json:"provisioning_state"`
	LoreRemoteName    string  `json:"lore_remote_name"`
	LoreRemoteURL     *string `json:"lore_remote_url"`
	CreatedAt         string  `json:"created_at"`
	Owner             string  `json:"owner"`
}

func (s *Server) repositoryResponseFor(repo *repository, owner string) repositoryResponse {
	response := repositoryResponse{
		ID:                repo.ID,
		ProjectID:         repo.ProjectID,
		Slug:              repo.Slug,
		Description:       repo.Description,
		Visibility:        repo.Visibility,
		Archived:          repo.Archived,
		IssuesEnabled:     repo.IssuesEnabled,
		PullsEnabled:      repo.PullsEnabled,
		ProvisioningState: repo.ProvisioningState,
		LoreRemoteName:    repo.LoreRemoteName,
		LoreRemoteURL:     nil,
		CreatedAt:         normalizeTimestamp(repo.CreatedAt),
		Owner:             owner,
	}
	// Only an active repository bound to the configured native remote exposes a
	// clone URL. Pending/failed and standalone local repositories keep the old
	// null contract, and the dial-time loopback address never leaks here.
	if s.remote != "" && s.publicRemote != "" &&
		repo.ProvisioningState == "active" && validLoreRemoteName(repo.LoreRemoteName) {
		url := s.publicRemote + "/" + repo.LoreRemoteName
		response.LoreRemoteURL = &url
	}
	return response
}

func (s *Server) respondRepository(ctx context.Context, w http.ResponseWriter, status int, repo *repository, owner string) {
	if owner == "" {
		resolved, err := s.ownerUsernameForRepository(ctx, repo.ID)
		if err != nil {
			fail(w, nil, normalizeError(err).status, normalizeError(err).message)
			return
		}
		owner = resolved
	}
	writeJSON(w, status, s.repositoryResponseFor(repo, owner))
}

func (s *Server) listProjectRepositories(w http.ResponseWriter, r *http.Request) {
	callerID, ok := s.caller(w, r, false)
	if !ok {
		return
	}
	projectID := r.PathValue("project_id")
	if !isUUID(projectID) {
		fail(w, r, http.StatusUnprocessableEntity, "invalid project ID")
		return
	}

	repos, err := s.listRepositoriesByProject(r.Context(), projectID)
	if err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return
	}

	showAll := false
	if callerID != "" {
		orgID, err := s.projectOrg(r.Context(), projectID)
		if err != nil {
			api := normalizeError(err)
			fail(w, r, api.status, api.message)
			return
		}
		role, found, err := s.membershipRole(r.Context(), orgID, callerID)
		if err != nil {
			api := normalizeError(err)
			fail(w, r, api.status, api.message)
			return
		}
		showAll = found && membershipAllows(role, permViewRepository)
	}

	responses := make([]repositoryResponse, 0, len(repos))
	for i := range repos {
		if !repos[i].isUserVisible() {
			continue
		}
		if !showAll && !repos[i].isPublic() {
			continue
		}
		owner, err := s.ownerUsernameForRepository(r.Context(), repos[i].ID)
		if err != nil {
			api := normalizeError(err)
			fail(w, r, api.status, api.message)
			return
		}
		responses = append(responses, s.repositoryResponseFor(&repos[i], owner))
	}
	writeJSON(w, http.StatusOK, responses)
}

func (s *Server) createRepository(w http.ResponseWriter, r *http.Request) {
	callerID, ok := s.caller(w, r, true)
	if !ok {
		return
	}
	projectID := r.PathValue("project_id")
	if !isUUID(projectID) {
		fail(w, r, http.StatusUnprocessableEntity, "invalid project ID")
		return
	}

	var body createRepositoryRequest
	if err := decodeJSON(r, &body); err != nil {
		fail(w, r, http.StatusBadRequest, "invalid request body")
		return
	}
	slug, err := normalizeRepositoryName(body.Slug)
	if err != nil {
		fail(w, r, http.StatusUnprocessableEntity, err.Error())
		return
	}
	if body.Visibility == "" {
		// The administrator-configurable instance default applies when a
		// client omits visibility; an explicit value always wins.
		if s.configuration == nil {
			body.Visibility = instance.DefaultRepositoryVisibility(r.Context(), s.orm)
		} else {
			settings, err := instance.Policy(r.Context(), s.orm, s.configuration)
			if err != nil {
				fail(w, r, http.StatusServiceUnavailable, "instance settings unavailable")
				return
			}
			body.Visibility = settings.DefaultRepositoryVisibility
		}
	}
	if !validVisibility(body.Visibility) {
		fail(w, r, http.StatusUnprocessableEntity, "invalid visibility")
		return
	}
	if len(strings.TrimSpace(body.Description)) > 350 {
		fail(w, r, http.StatusUnprocessableEntity, "description must be at most 350 characters")
		return
	}
	if s.lore == nil {
		fail(w, r, http.StatusServiceUnavailable, "lore adapter is not configured")
		return
	}

	orgID, err := s.projectOrg(r.Context(), projectID)
	if err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return
	}
	role, found, err := s.membershipRole(r.Context(), orgID, callerID)
	if err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return
	}
	if !found || !membershipAllows(role, "manage_project") {
		fail(w, r, http.StatusForbidden, "insufficient permissions to create repositories")
		return
	}

	existing, err := s.getRepositoryByProjectSlug(r.Context(), projectID, slug)
	if err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return
	}
	if existing != nil {
		switch existing.ProvisioningState {
		case "failed", "provisioning":
			// Reap a row left by an older provisioning attempt. New creates do
			// not insert until native provisioning succeeds.
			if err := s.discardFailedRepository(r.Context(), existing); err != nil {
				api := normalizeError(err)
				fail(w, r, api.status, api.message)
				return
			}
		default:
			fail(w, r, http.StatusConflict, "repository with slug '"+slug+"' already exists in project")
			return
		}
	}

	owned, err := s.repositorySlugOwnedBy(r.Context(), callerID, slug, "")
	if err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return
	}
	if owned {
		fail(w, r, http.StatusConflict, "you already have a repository named '"+slug+"'")
		return
	}
	owner, err := s.usernameByID(r.Context(), callerID)
	if err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return
	}
	loreID, err := newLoreRepositoryID()
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "failed to allocate repository identity")
		return
	}
	existing = &repository{
		ID:                uuid.NewString(),
		ProjectID:         projectID,
		StorageID:         uuid.NewString(),
		OwnerID:           callerID,
		Slug:              slug,
		Description:       strings.TrimSpace(body.Description),
		Visibility:        body.Visibility,
		Archived:          false,
		IssuesEnabled:     true,
		PullsEnabled:      true,
		LoreRepositoryID:  &loreID,
		LoreRemoteName:    owner + "/" + slug,
		ProvisioningState: "provisioning",
		CreatedAt:         nowTimestamp(),
	}
	provisioned, err := s.provisionRepository(r.Context(), existing)
	if err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return
	}
	owner, err = s.usernameByID(r.Context(), callerID)
	if err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return
	}
	writeJSON(w, http.StatusCreated, s.repositoryResponseFor(provisioned, owner))
}

func (s *Server) provisionRepository(ctx context.Context, repo *repository) (*repository, error) {
	if repo.ProvisioningState != "provisioning" {
		return nil, &apiError{status: http.StatusConflict, message: "repository is not provisionable"}
	}

	loreID := ""
	if repo.LoreRepositoryID != nil {
		loreID = *repo.LoreRepositoryID
	}
	if !validLoreRepositoryID(loreID) {
		generated, err := newLoreRepositoryID()
		if err != nil {
			return nil, &apiError{status: http.StatusInternalServerError, message: "failed to allocate repository identity"}
		}
		loreID = generated
		repo.LoreRepositoryID = &loreID
	}

	workspace, err := s.workspacePath(repo.StorageID)
	if err != nil {
		return nil, &apiError{status: http.StatusInternalServerError, message: "invalid repository storage path"}
	}
	discard := func() { s.discardProvisionedRepository(ctx, repo, workspace) }
	if err := os.MkdirAll(workspace, 0o755); err != nil {
		discard()
		return nil, &apiError{status: http.StatusInternalServerError, message: "failed to create repository workspace"}
	}

	if id, ok := s.workspaceLoreID(ctx, workspace); ok {
		if id != loreID {
			discard()
			return nil, &apiError{status: http.StatusConflict, message: "repository workspace holds a different Lore identity"}
		}
		loreID = id
	} else {
		if s.remote != "" {
			if err := s.provisionRemoteRepository(ctx, repo, workspace, loreID); err != nil {
				discard()
				return nil, err
			}
		} else {
			created, err := s.lore.Create(ctx, workspace, repo.Slug)
			if err != nil {
				discard()
				return nil, &apiError{status: http.StatusInternalServerError, message: "lore provisioning failed: " + err.Error()}
			}
			loreID = created
		}
	}

	repo.LoreRepositoryID = &loreID
	repo.ProvisioningState = "active"
	if err := s.insertRepository(ctx, *repo); err != nil {
		// The native repository exists, but SourceLab could not record it. Do
		// not leave a half-created row; return the failure to the caller.
		return nil, err
	}
	return repo, nil
}

// discardFailedRepository reaps a repository row left by an older interrupted
// provisioning attempt so the same slug can be created again. The native
// repository is removed only when the workspace proves it was created.
func (s *Server) discardFailedRepository(ctx context.Context, repo *repository) error {
	workspace, _ := s.workspacePath(repo.StorageID)
	if _, initialized := s.workspaceLoreID(ctx, workspace); initialized &&
		s.remote != "" && s.lore != nil && validLoreRemoteName(repo.LoreRemoteName) {
		_ = s.deleteRemoteRepository(ctx, repo, true)
	}
	if err := s.deleteRepositoryMetadata(ctx, repo.ID); err != nil {
		return err
	}
	if workspace != "" {
		_ = os.RemoveAll(workspace)
	}
	return nil
}

// discardProvisionedRepository removes native and workspace artifacts from a
// failed create. No repository row exists at this point, so there is nothing
// left to browse or retry.
func (s *Server) discardProvisionedRepository(ctx context.Context, repo *repository, workspace string) {
	// Only attempt native cleanup when the workspace proves a Lore instance was
	// created. A failed connection or validation attempt has no native state to
	// remove and must not wait on another remote call.
	if _, initialized := s.workspaceLoreID(ctx, workspace); initialized &&
		s.remote != "" && s.lore != nil && validLoreRemoteName(repo.LoreRemoteName) {
		_ = s.deleteRemoteRepository(ctx, repo, true)
	}
	_ = os.RemoveAll(workspace)
}

// provisionRemoteRepository creates the repository on the supervised native
// Lore server and binds the workspace to that remote. Web commits and native
// clients therefore share one repository rather than independent copies.
func (s *Server) provisionRemoteRepository(ctx context.Context, repo *repository, workspace, loreID string) error {
	if !validLoreRemoteName(repo.LoreRemoteName) {
		return &apiError{status: http.StatusUnprocessableEntity, message: "invalid Lore remote name"}
	}
	args := []string{"repository", "create", "--id", loreID}
	token, err := s.accessToken(ctx, repo.OwnerID)
	if err != nil {
		return &apiError{status: http.StatusServiceUnavailable, message: "native Lore credential unavailable"}
	}
	if token != "" {
		args = append([]string{"--access-token", token}, args...)
	}
	remoteURL := s.remoteURL(repo)
	args = append(args, remoteURL)

	if _, err := s.runLore(ctx, workspace, false, args...); err != nil {
		// A crash can leave the remote created but the workspace unwritten. The
		// retry uses the same id, so stock Lore answers idempotently; only a
		// matching local instance proves the bind completed.
		if id, ok := s.workspaceLoreID(ctx, workspace); ok && id == loreID {
			return nil
		}
		return &apiError{status: http.StatusInternalServerError, message: "lore remote provisioning failed: " + err.Error()}
	}
	if id, ok := s.workspaceLoreID(ctx, workspace); ok {
		if id != loreID {
			return &apiError{status: http.StatusInternalServerError, message: "lore remote provisioning returned a different repository identity"}
		}
	}
	return nil
}

// workspaceLoreID reads the identity of an initialized workspace. It reports
// false when the workspace holds no Lore instance yet.
func (s *Server) workspaceLoreID(ctx context.Context, workspace string) (string, bool) {
	if _, err := os.Stat(filepath.Join(workspace, ".lore")); err != nil {
		return "", false
	}
	id, err := s.lore.ID(ctx, workspace)
	if err != nil || id == "" {
		return "", false
	}
	return id, true
}

// accessToken resolves the caller's native credential, if the deployment
// requires one. An empty token is useful for loopback tests that run without
// authentication; production must configure a TokenProvider.
func (s *Server) accessToken(ctx context.Context, userID string) (string, error) {
	if s.tokens == nil || userID == "" {
		return "", nil
	}
	return s.tokens.LoreAccessToken(ctx, userID)
}

func (s *Server) remoteURL(repo *repository) string {
	return s.remote + "/" + repo.LoreRemoteName
}

// validLoreRemoteName mirrors Lore's name shape closely enough to prevent a
// user-controlled slug from changing the remote URL's path or escaping the
// repository namespace.
func validLoreRemoteName(name string) bool {
	if name == "" || strings.HasPrefix(name, "/") || strings.Contains(name, "\\") {
		return false
	}
	parts := strings.Split(name, "/")
	if len(parts) != 2 {
		return false
	}
	for _, part := range parts {
		if part == "" || part == "." || part == ".." || strings.ContainsAny(part, " \t\r\n?#") {
			return false
		}
	}
	return true
}

func (s *Server) getRepository(w http.ResponseWriter, r *http.Request) {
	callerID, ok := s.caller(w, r, false)
	if !ok {
		return
	}
	repoID := r.PathValue("repo_id")
	if !isUUID(repoID) {
		fail(w, r, http.StatusUnprocessableEntity, "invalid repository ID")
		return
	}
	repo, err := s.repositoryForView(r.Context(), repoID, callerID)
	if err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return
	}
	s.respondRepository(r.Context(), w, http.StatusOK, repo, "")
}

func (s *Server) updateRepository(w http.ResponseWriter, r *http.Request) {
	callerID, ok := s.caller(w, r, true)
	if !ok {
		return
	}
	repoID := r.PathValue("repo_id")
	if !isUUID(repoID) {
		fail(w, r, http.StatusUnprocessableEntity, "invalid repository ID")
		return
	}
	var body updateRepositoryRequest
	if err := decodeJSON(r, &body); err != nil {
		fail(w, r, http.StatusBadRequest, "invalid request body")
		return
	}

	repo, err := s.findRepository(r.Context(), repoID)
	if err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return
	}
	if repo == nil {
		fail(w, r, http.StatusNotFound, "repository not found")
		return
	}
	allowed, err := s.canAdmin(r.Context(), repo, callerID)
	if err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return
	}
	if !allowed {
		fail(w, r, http.StatusForbidden, "insufficient permissions to update repository")
		return
	}

	updates, err := s.repositoryUpdates(r, repo, body)
	if err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return
	}
	if len(updates) == 0 {
		fail(w, r, http.StatusUnprocessableEntity, "no repository settings supplied")
		return
	}
	if err := s.updateRepositorySettings(r.Context(), repoID, updates); err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return
	}
	s.audit(r.Context(), callerID, repoID, "update_settings")
	updated, err := s.findRepository(r.Context(), repoID)
	if err != nil || updated == nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return
	}
	s.respondRepository(r.Context(), w, http.StatusOK, updated, "")
}

// repositoryUpdates validates the supplied settings and builds the row update.
// A rename must not collide with another repository in the project or with
// another repository addressed by the same owner/name path.
func (s *Server) repositoryUpdates(
	r *http.Request,
	repo *repository,
	body updateRepositoryRequest,
) (map[string]any, error) {
	updates := make(map[string]any)
	if body.Slug != nil {
		slug, err := normalizeRepositoryName(*body.Slug)
		if err != nil {
			return nil, &apiError{status: http.StatusUnprocessableEntity, message: err.Error()}
		}
		if slug != repo.Slug {
			conflict, err := s.getRepositoryByProjectSlug(r.Context(), repo.ProjectID, slug)
			if err != nil {
				return nil, err
			}
			if conflict != nil && conflict.ID != repo.ID {
				return nil, &apiError{
					status:  http.StatusConflict,
					message: "repository with slug '" + slug + "' already exists in project",
				}
			}
			owned, err := s.repositorySlugOwnedBy(r.Context(), repo.OwnerID, slug, repo.ID)
			if err != nil {
				return nil, err
			}
			if owned {
				return nil, &apiError{
					status:  http.StatusConflict,
					message: "owner already has a repository named '" + slug + "'",
				}
			}
		}
		updates["slug"] = slug
	}
	if body.Description != nil {
		description := strings.TrimSpace(*body.Description)
		if len(description) > 350 {
			return nil, &apiError{status: http.StatusUnprocessableEntity, message: "description must be at most 350 characters"}
		}
		updates["description"] = description
	}
	if body.Visibility != nil {
		if !validVisibility(*body.Visibility) {
			return nil, &apiError{status: http.StatusUnprocessableEntity, message: "invalid visibility"}
		}
		updates["visibility"] = *body.Visibility
	}
	if body.Archived != nil {
		updates["archived"] = *body.Archived
	}
	if body.IssuesEnabled != nil {
		updates["issues_enabled"] = *body.IssuesEnabled
	}
	if body.PullsEnabled != nil {
		updates["pulls_enabled"] = *body.PullsEnabled
	}
	return updates, nil
}

func (s *Server) deleteRepository(w http.ResponseWriter, r *http.Request) {
	callerID, ok := s.caller(w, r, true)
	if !ok {
		return
	}
	repoID := r.PathValue("repo_id")
	if !isUUID(repoID) {
		fail(w, r, http.StatusUnprocessableEntity, "invalid repository ID")
		return
	}
	repo, err := s.findRepository(r.Context(), repoID)
	if err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return
	}
	if repo == nil {
		fail(w, r, http.StatusNotFound, "repository not found")
		return
	}
	allowed, err := s.canAdmin(r.Context(), repo, callerID)
	if err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return
	}
	if !allowed {
		fail(w, r, http.StatusForbidden, "insufficient permissions to delete repository")
		return
	}
	var body deleteRepositoryRequest
	if err := decodeJSON(r, &body); err != nil && !errors.Is(err, io.EOF) {
		fail(w, r, http.StatusBadRequest, "invalid request body")
		return
	}
	confirm := strings.TrimSpace(body.Confirm)
	if confirm == "" {
		confirm = strings.TrimSpace(r.URL.Query().Get("confirm"))
	}
	if confirm == "" {
		confirm = strings.TrimSpace(r.Header.Get("X-Confirm-Repository-Name"))
	}
	if confirm != repo.Slug {
		fail(w, r, http.StatusUnprocessableEntity, "enter the full repository name to confirm deletion")
		return
	}
	if err := s.deleteRepositoryEverywhere(r.Context(), repo); err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return
	}
	s.audit(r.Context(), callerID, repoID, "delete")
	w.WriteHeader(http.StatusNoContent)
}

type deleteRepositoryRequest struct {
	Confirm string `json:"confirm"`
}

// deleteRepositoryEverywhere removes native storage first, then the SourceLab
// row and its dependent metadata. The row is marked deleting first so a crash
// after the remote call can be retried without losing the operation.
func (s *Server) deleteRepositoryEverywhere(ctx context.Context, repo *repository) error {
	wasDeleting := repo.ProvisioningState == "deleting"
	if !wasDeleting {
		if err := s.setProvisioningState(ctx, repo.ID, "deleting"); err != nil {
			return err
		}
	}
	if s.remote != "" && validLoreRemoteName(repo.LoreRemoteName) {
		if s.lore == nil {
			s.restoreProvisioningState(ctx, repo, wasDeleting)
			return &apiError{status: http.StatusServiceUnavailable, message: "lore integration is not available"}
		}
		tolerateMissing := wasDeleting || repo.ProvisioningState != "active"
		if err := s.deleteRemoteRepository(ctx, repo, tolerateMissing); err != nil {
			s.restoreProvisioningState(ctx, repo, wasDeleting)
			return err
		}
	}
	if err := s.deleteRepositoryMetadata(ctx, repo.ID); err != nil {
		return err
	}
	if workspace, err := s.workspacePath(repo.StorageID); err == nil {
		if removeErr := os.RemoveAll(workspace); removeErr != nil {
			log.Printf("sourcelab: repository_cleanup repository=%s error=%v", repo.ID, removeErr)
		}
	}
	return nil
}

func (s *Server) restoreProvisioningState(ctx context.Context, repo *repository, wasDeleting bool) {
	if wasDeleting {
		return
	}
	_ = s.setProvisioningState(ctx, repo.ID, repo.ProvisioningState)
}

// deleteRemoteRepository deletes the repository from the native Lore server
// using the repository owner's credential. Lore is the authority for its own
// storage; SourceLab never removes native files directly.
func (s *Server) deleteRemoteRepository(ctx context.Context, repo *repository, tolerateMissing bool) error {
	token, err := s.accessToken(ctx, repo.OwnerID)
	if err != nil {
		return &apiError{status: http.StatusServiceUnavailable, message: "native Lore credential unavailable"}
	}
	args := []string{"--non-interactive", "--no-pager"}
	if token != "" {
		args = append(args, "--access-token", token)
	}
	args = append(args, "repository", "delete", s.remote+"/"+repo.LoreRemoteName)
	if _, err := s.lore.Run(ctx, "", false, args...); err != nil {
		if !tolerateMissing || s.remoteRepositoryExists(ctx, repo, token) {
			return &apiError{status: http.StatusBadGateway, message: "native Lore repository deletion failed"}
		}
		return nil
	}
	return nil
}

func (s *Server) remoteRepositoryExists(ctx context.Context, repo *repository, token string) bool {
	args := []string{"--non-interactive", "--no-pager"}
	if token != "" {
		args = append(args, "--access-token", token)
	}
	args = append(args, "repository", "info", s.remote+"/"+repo.LoreRemoteName)
	_, err := s.lore.Run(ctx, "", false, args...)
	return err == nil
}

func (s *Server) getRepositoryByPath(w http.ResponseWriter, r *http.Request) {
	callerID, ok := s.caller(w, r, false)
	if !ok {
		return
	}
	owner := r.PathValue("owner")
	slug := r.PathValue("slug")
	if owner == "" || slug == "" {
		fail(w, r, http.StatusNotFound, "repository not found")
		return
	}
	if _, err := s.userIDByUsername(r.Context(), owner); err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return
	}

	candidates, err := s.candidatesForOwnerSlug(r.Context(), owner, slug)
	if err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return
	}
	seen := make(map[string]bool)
	for i := range candidates {
		candidate := &candidates[i]
		if seen[candidate.ID] {
			continue
		}
		seen[candidate.ID] = true
		readable, err := s.repositoryReadableBy(r.Context(), candidate, callerID)
		if err != nil {
			api := normalizeError(err)
			fail(w, r, api.status, api.message)
			return
		}
		if readable {
			writeJSON(w, http.StatusOK, s.repositoryResponseFor(candidate, owner))
			return
		}
	}
	fail(w, r, http.StatusNotFound, "repository '"+slug+"' not found for user '"+owner+"'")
}

func (s *Server) listUserRepositories(w http.ResponseWriter, r *http.Request) {
	callerID, ok := s.caller(w, r, true)
	if !ok {
		return
	}
	orgIDs, err := s.membershipOrgIDs(r.Context(), callerID)
	if err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return
	}

	var repos []repository
	seen := make(map[string]bool)
	for _, orgID := range orgIDs {
		projectIDs, err := s.projectIDsForOrg(r.Context(), orgID)
		if err != nil {
			api := normalizeError(err)
			fail(w, r, api.status, api.message)
			return
		}
		for _, projectID := range projectIDs {
			projectRepos, err := s.listRepositoriesByProject(r.Context(), projectID)
			if err != nil {
				api := normalizeError(err)
				fail(w, r, api.status, api.message)
				return
			}
			for _, repo := range projectRepos {
				if seen[repo.ID] {
					continue
				}
				seen[repo.ID] = true
				repos = append(repos, repo)
			}
		}
	}
	owned, err := s.listRepositoriesByOwner(r.Context(), callerID)
	if err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return
	}
	for _, repo := range owned {
		if seen[repo.ID] {
			continue
		}
		seen[repo.ID] = true
		repos = append(repos, repo)
	}

	responses := make([]repositoryResponse, 0, len(repos))
	for i := range repos {
		if !repos[i].isUserVisible() {
			continue
		}
		owner, err := s.ownerUsernameForRepository(r.Context(), repos[i].ID)
		if err != nil {
			api := normalizeError(err)
			fail(w, r, api.status, api.message)
			return
		}
		responses = append(responses, s.repositoryResponseFor(&repos[i], owner))
	}
	writeJSON(w, http.StatusOK, responses)
}

func (s *Server) workspacePath(storageID string) (string, error) {
	if !isUUID(storageID) {
		return "", errors.New("storage ID is not a UUID")
	}
	root, err := filepath.Abs(s.root)
	if err != nil {
		return "", err
	}
	return filepath.Join(root, storageID), nil
}

func nowTimestamp() string {
	return time.Now().UTC().Format(time.RFC3339Nano)
}
