package repoapi

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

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
	Slug       string `json:"slug"`
	Visibility string `json:"visibility"`
}

type updateRepositoryRequest struct {
	Slug       string `json:"slug"`
	Visibility string `json:"visibility"`
}

type repositoryResponse struct {
	ID                string  `json:"id"`
	ProjectID         string  `json:"project_id"`
	Slug              string  `json:"slug"`
	Visibility        string  `json:"visibility"`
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
		Visibility:        repo.Visibility,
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
	if len(body.Slug) == 0 || len(body.Slug) > 255 {
		fail(w, r, http.StatusUnprocessableEntity, "slug must be between 1 and 255 characters")
		return
	}
	if !validVisibility(body.Visibility) {
		fail(w, r, http.StatusUnprocessableEntity, "invalid visibility")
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

	existing, err := s.getRepositoryByProjectSlug(r.Context(), projectID, body.Slug)
	if err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return
	}
	if existing != nil {
		switch existing.ProvisioningState {
		case "provisioning", "failed":
			// Retry an incomplete repository rather than creating a duplicate.
		default:
			fail(w, r, http.StatusConflict, "repository with slug '"+body.Slug+"' already exists in project")
			return
		}
	} else {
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
			Slug:              body.Slug,
			Visibility:        body.Visibility,
			LoreRepositoryID:  &loreID,
			LoreRemoteName:    owner + "/" + body.Slug,
			ProvisioningState: "provisioning",
			CreatedAt:         nowTimestamp(),
		}
		if err := s.insertRepository(r.Context(), *existing); err != nil {
			api := normalizeError(err)
			fail(w, r, api.status, api.message)
			return
		}
	}

	provisioned, err := s.provisionRepository(r.Context(), existing)
	if err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return
	}
	owner, err := s.usernameByID(r.Context(), callerID)
	if err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return
	}
	writeJSON(w, http.StatusCreated, s.repositoryResponseFor(provisioned, owner))
}

func (s *Server) provisionRepository(ctx context.Context, repo *repository) (*repository, error) {
	if repo.ProvisioningState == "active" && repo.LoreRepositoryID != nil {
		return repo, nil
	}

	switch repo.ProvisioningState {
	case "failed":
		if err := s.markProvisioning(ctx, repo.ID, "failed"); err != nil {
			return nil, err
		}
	case "provisioning":
		// Continue from the existing state. The immutable Lore ID was written
		// to the row before the previous attempt, so a retry is idempotent.
	default:
		return nil, &apiError{status: http.StatusConflict, message: "repository is not provisionable"}
	}

	workspace, err := s.workspacePath(repo.StorageID)
	if err != nil {
		s.markFailed(ctx, repo.ID)
		return nil, &apiError{status: http.StatusInternalServerError, message: "invalid repository storage path"}
	}
	if err := os.MkdirAll(workspace, 0o755); err != nil {
		s.markFailed(ctx, repo.ID)
		return nil, &apiError{status: http.StatusInternalServerError, message: "failed to create repository workspace"}
	}

	// Interrupted provisioning may already have initialized the workspace.
	if id, ok := s.workspaceLoreID(ctx, workspace); ok {
		if repo.LoreRepositoryID != nil && *repo.LoreRepositoryID != "" && id != *repo.LoreRepositoryID {
			s.markFailed(ctx, repo.ID)
			return nil, &apiError{status: http.StatusConflict, message: "repository workspace holds a different Lore identity"}
		}
		if repo.LoreRepositoryID == nil || *repo.LoreRepositoryID == "" {
			if err := s.setPendingLoreID(ctx, repo.ID, id); err != nil {
				s.markFailed(ctx, repo.ID)
				return nil, err
			}
		}
		if err := s.markActive(ctx, repo.ID, id); err != nil {
			s.markFailed(ctx, repo.ID)
			return nil, err
		}
		return s.findRepository(ctx, repo.ID)
	}

	loreID, err := s.pendingLoreID(ctx, repo)
	if err != nil {
		s.markFailed(ctx, repo.ID)
		return nil, err
	}

	if s.remote != "" {
		if err := s.provisionRemoteRepository(ctx, repo, workspace, loreID); err != nil {
			s.markFailed(ctx, repo.ID)
			return nil, err
		}
	} else {
		created, err := s.lore.Create(ctx, workspace, repo.Slug)
		if err != nil {
			s.markFailed(ctx, repo.ID)
			return nil, &apiError{status: http.StatusInternalServerError, message: "lore provisioning failed: " + err.Error()}
		}
		loreID = created
	}
	if err := s.markActive(ctx, repo.ID, loreID); err != nil {
		s.markFailed(ctx, repo.ID)
		return nil, err
	}
	return s.findRepository(ctx, repo.ID)
}

// pendingLoreID returns the immutable identifier persisted for the repository,
// allocating and storing one when the row predates identity-first
// provisioning. Persisting before the remote call is what makes an interrupted
// create safe to retry: stock Lore treats create with the same id and name as
// an idempotent success.
func (s *Server) pendingLoreID(ctx context.Context, repo *repository) (string, error) {
	if repo.LoreRepositoryID != nil && validLoreRepositoryID(*repo.LoreRepositoryID) {
		return *repo.LoreRepositoryID, nil
	}
	loreID, err := newLoreRepositoryID()
	if err != nil {
		return "", &apiError{status: http.StatusInternalServerError, message: "failed to allocate repository identity"}
	}
	if err := s.setPendingLoreID(ctx, repo.ID, loreID); err != nil {
		return "", err
	}
	repo.LoreRepositoryID = &loreID
	return loreID, nil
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
	if s.tokens == nil {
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
	if len(body.Slug) == 0 || len(body.Slug) > 255 {
		fail(w, r, http.StatusUnprocessableEntity, "slug must be between 1 and 255 characters")
		return
	}
	if !validVisibility(body.Visibility) {
		fail(w, r, http.StatusUnprocessableEntity, "invalid visibility")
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
	if err := s.updateRepositoryRow(r.Context(), repoID, body.Slug, body.Visibility); err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return
	}
	updated, err := s.findRepository(r.Context(), repoID)
	if err != nil || updated == nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return
	}
	s.respondRepository(r.Context(), w, http.StatusOK, updated, "")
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
	if err := s.deleteRepositoryRow(r.Context(), repoID); err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return
	}
	w.WriteHeader(http.StatusNoContent)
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
		if candidate.isPublic() {
			writeJSON(w, http.StatusOK, s.repositoryResponseFor(candidate, owner))
			return
		}
		allowed, err := s.canView(r.Context(), candidate, callerID)
		if err != nil {
			api := normalizeError(err)
			fail(w, r, api.status, api.message)
			return
		}
		if allowed {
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
			repos = append(repos, projectRepos...)
		}
	}

	responses := make([]repositoryResponse, 0, len(repos))
	for i := range repos {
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
