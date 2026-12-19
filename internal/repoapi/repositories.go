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

	"github.com/Open-VCS/SourceLab/internal/repositoryacl"
	"github.com/Open-VCS/SourceLab/internal/repositorywiki"
	"github.com/Open-VCS/SourceLab/internal/teamcreation"
	"github.com/Open-VCS/SourceLab/internal/teamprofile"
	"github.com/Open-VCS/SourceLab/internal/timeutil"
	"github.com/google/uuid"
	"gorm.io/gorm"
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
	Template               *repositoryTemplatePin `json:"template,omitempty"`
	GoverningAccessGroupID string                 `json:"governing_access_group_id"`
	Slug                   string                 `json:"slug"`
	Description            string                 `json:"description"`
	Visibility             string                 `json:"visibility"`
	InitializeReadme       bool                   `json:"initialize_readme"`
	License                string                 `json:"license"`
}

type updateRepositoryRequest struct {
	Slug           *string   `json:"slug"`
	Description    *string   `json:"description"`
	Website        *string   `json:"website"`
	Topics         *[]string `json:"topics"`
	Visibility     *string   `json:"visibility"`
	Archived       *bool     `json:"archived"`
	PauseNewIssues *bool     `json:"pause_new_issues"`
	IssuesEnabled  *bool     `json:"issues_enabled"`
	PullsEnabled   *bool     `json:"pulls_enabled"`
}

type repositoryResponse struct {
	PublicCodeCache   bool     `json:"public_code_cache,omitempty"`
	TemplateAvailable bool     `json:"template_available,omitempty"`
	ID                string   `json:"id"`
	ProjectID         string   `json:"project_id"`
	Slug              string   `json:"slug"`
	Description       string   `json:"description"`
	Website           string   `json:"website"`
	Topics            []string `json:"topics"`
	Visibility        string   `json:"visibility"`
	Archived          bool     `json:"archived"`
	IssuesEnabled     bool     `json:"issues_enabled"`
	PullsEnabled      bool     `json:"pulls_enabled"`
	ProvisioningState string   `json:"provisioning_state"`
	LoreRemoteName    string   `json:"lore_remote_name"`
	LoreRemoteURL     *string  `json:"lore_remote_url"`
	CreatedAt         string   `json:"created_at"`
	Owner             string   `json:"owner"`
	IconVersion       string   `json:"icon_version,omitempty"`
}

func (s *Server) repositoryResponseFor(repo *repository, owner string) repositoryResponse {
	response := repositoryResponse{
		PublicCodeCache:   s.publicCode != nil && repo.isPublic() && !repo.Archived && repo.isUserVisible() && repo.LoreRepositoryID != nil && validLoreRepositoryID(*repo.LoreRepositoryID),
		TemplateAvailable: repo.TemplateSharingGeneration != "" && repo.isPublic() && s.validStatusRepository(repo),
		ID:                repo.ID,
		ProjectID:         repo.ProjectID,
		Slug:              repo.Slug,
		Description:       repo.Description,
		Website:           repo.Website,
		Topics:            append([]string{}, repo.Topics...),
		Visibility:        repo.Visibility,
		Archived:          repo.Archived,
		IssuesEnabled:     repo.IssuesEnabled,
		PullsEnabled:      repo.PullsEnabled,
		ProvisioningState: publicRepositoryProvisioningState(repo.ProvisioningState),
		LoreRemoteName:    repo.LoreRemoteName,
		LoreRemoteURL:     nil,
		IconVersion:       repo.IconVersion,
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
		resolved, err := s.repositoryRouteNamespace(ctx, repo)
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
		showAll = found && repositoryacl.MembershipAllows(role, permViewRepository)
	}

	responses := make([]repositoryResponse, 0, len(repos))
	for i := range repos {
		if !repos[i].isUserVisible() {
			continue
		}
		if !showAll && !repos[i].isPublic() {
			continue
		}
		owner, err := s.repositoryRouteNamespace(r.Context(), &repos[i])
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
	if repositorywiki.IsCompanionName(slug) {
		fail(w, r, http.StatusUnprocessableEntity, "the .wiki suffix is reserved for repository wikis")
		return
	}
	requiredVisibility, special := teamprofile.RequiredVisibility(slug)
	if special && body.Visibility == "" {
		body.Visibility = requiredVisibility
	}
	if special && body.Visibility != requiredVisibility {
		fail(w, r, http.StatusUnprocessableEntity, "team profile repositories require "+requiredVisibility+" visibility")
		return
	}
	if body.Visibility != "" && !validVisibility(body.Visibility) {
		fail(w, r, http.StatusUnprocessableEntity, "invalid visibility")
		return
	}
	if len(strings.TrimSpace(body.Description)) > 350 {
		fail(w, r, http.StatusUnprocessableEntity, "description must be at most 350 characters")
		return
	}
	if !supportedInitialLicense(body.License) {
		fail(w, r, http.StatusUnprocessableEntity, "unsupported repository license")
		return
	}

	if body.Template != nil {
		if !body.Template.valid() || special || body.InitializeReadme || body.License != "" {
			fail(w, r, http.StatusUnprocessableEntity, "choose an exact template without separate README or license options")
			return
		}
		if s.configuration.ReadOnlyMode() {
			fail(w, r, http.StatusForbidden, "this SourceLab instance is read-only")
			return
		}
	}

	orgID, err := s.projectOrg(r.Context(), projectID)
	if err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return
	}
	if body.GoverningAccessGroupID != "" && !isUUID(body.GoverningAccessGroupID) {
		fail(w, r, 422, "invalid governing team ID")
		return
	}
	scope := teamcreation.Scope{TeamID: orgID, ProjectID: projectID, AccessGroupID: body.GoverningAccessGroupID}
	if err := s.checkTeamCreation(s.orm.WithContext(r.Context()), scope, callerID, slug); err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return
	}

	if s.lore == nil {
		fail(w, r, http.StatusServiceUnavailable, "lore adapter is not configured")
		return
	}

	existing, err := s.getRepositoryByProjectSlug(r.Context(), projectID, slug)
	if err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return
	}
	legacyID := ""
	if existing != nil {
		if !retryableRepositoryState(existing.ProvisioningState) || existing.OwnerID != callerID {
			fail(w, r, http.StatusConflict, "repository with slug '"+slug+"' already exists in project")
			return
		}
		if scope.AccessGroupID != "" {
			fail(w, r, 409, "a legacy repository cannot be adopted in the create workflow")
			return
		}
		legacyID = existing.ID
	}
	owned, err := s.repositorySlugOwnedBy(r.Context(), callerID, slug, legacyID)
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
	if special {
		owner, err = s.teamNamespaceSlugByID(r.Context(), orgID)
	}
	if err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return
	}

	repo := repository{
		ID: uuid.NewString(), ProjectID: projectID, StorageID: uuid.NewString(), OwnerID: callerID, Slug: slug,
		Description: strings.TrimSpace(body.Description), Visibility: body.Visibility,
		PullsEnabled: true, LoreRemoteName: owner + "/" + slug, CreatedAt: nowTimestamp(),
	}
	if special {
		repo.LoreRemoteName = teamprofile.RemoteName(orgID, slug)
	}
	if existing != nil {
		// Keep history and the original workspace for an interrupted legacy
		// repository. Only a verified native bind can make it visible again.
		repo = *existing
	}
	if repo.Visibility == "public" {
		if err := s.checkPublicVisibility(s.orm.WithContext(r.Context()), callerID); err != nil {
			api := normalizeError(err)
			fail(w, r, api.status, api.message)
			return
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), repositoryCreationTimeout)
	defer cancel()
	holder := owner
	if !special {
		holder, _, _ = strings.Cut(repo.LoreRemoteName, "/")
	}
	initial, err := makeRepositoryInitialFiles(body.InitializeReadme, body.License, repo, holder)
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "could not load repository initial files")
		return
	}
	if legacyID != "" && len(initial) != 0 {
		fail(w, r, http.StatusConflict, "initialize options cannot modify an existing repository")
		return
	}
	var previous []repositoryInitialFile
	if special && body.License == "MIT" {
		// A retained pre-upgrade receipt may already have staged the old
		// notice. Only that exact fingerprint can select the old bytes.
		nativeOwner, _, _ := strings.Cut(repo.LoreRemoteName, "/")
		previous, err = makeRepositoryInitialFiles(body.InitializeReadme, body.License, repo, nativeOwner)
		if err != nil {
			fail(w, r, http.StatusInternalServerError, "could not load previous repository initial files")
			return
		}
	}
	if body.Template != nil {
		if legacyID != "" || s.remote == "" {
			fail(w, r, http.StatusConflict, "templates require a new managed Lore repository")
			return
		}
		initial, err = s.prepareRepositoryTemplate(ctx, *body.Template, callerID)
		if err != nil {
			api := normalizeError(err)
			fail(w, r, api.status, api.message)
			return
		}
	}
	provisioned, err := s.createRepositorySafely(ctx, repo, legacyID != "", initial, scope, previous, body.Template)
	if err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return
	}
	writeJSON(w, http.StatusCreated, s.repositoryResponseFor(provisioned, owner))
}

// provisionRemoteRepository creates the repository on the supervised native
// Lore server and binds the workspace to that remote. Web commits and native
// clients therefore share one repository rather than independent copies.
func (s *Server) provisionRemoteRepository(ctx context.Context, repo *repository, workspace, loreID string) error {
	token, err := s.remoteRepositoryCreationToken(ctx, repo.OwnerID)
	if err != nil {
		return err
	}
	return s.provisionRemoteRepositoryWithToken(ctx, repo, workspace, loreID, token)
}

func (s *Server) remoteRepositoryCreationToken(ctx context.Context, actor string) (string, error) {
	token, err := s.accessToken(ctx, actor)
	if err != nil {
		return "", &apiError{status: http.StatusServiceUnavailable, message: "native Lore credential unavailable"}
	}
	return token, nil
}

func (s *Server) provisionRemoteRepositoryWithToken(ctx context.Context, repo *repository, workspace, loreID, token string) error {
	if !validLoreRemoteName(repo.LoreRemoteName) {
		return &apiError{status: http.StatusUnprocessableEntity, message: "invalid Lore remote name"}
	}
	args := []string{"repository", "create", "--id", loreID}
	if token != "" {
		args = append([]string{"--access-token", token}, args...)
	}
	remoteURL := s.remoteURL(repo)
	args = append(args, remoteURL)

	if _, err := s.runLore(ctx, workspace, false, args...); err != nil {
		return &apiError{status: http.StatusInternalServerError, message: "lore remote provisioning failed: " + err.Error()}
	}
	if id, ok := s.workspaceLoreID(ctx, workspace); ok {
		if id == loreID {
			return nil
		}
		return &apiError{status: http.StatusConflict, message: "repository workspace holds a different Lore identity"}
	}
	return &apiError{status: http.StatusBadGateway, message: "native Lore did not confirm the repository workspace identity"}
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
	s.readRepositoryOverview(w, r, callerID)
}

func (s *Server) readRepositoryOverview(w http.ResponseWriter, r *http.Request, callerID string) {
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
	r.Body = http.MaxBytesReader(w, r.Body, 32<<10)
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
	if repo == nil || !repo.isUserVisible() {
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
	ctx := r.Context()
	if err := s.auditRepositoryMutation(ctx, callerID, repoID, "update_settings",
		func(tx *Server, current *repository) (bool, error) {
			allowed, err := tx.canAdmin(ctx, current, callerID)
			if err != nil || !allowed {
				return allowed, err
			}
			if updates["visibility"] == "public" && current.Visibility != "public" {
				teamID, err := tx.projectOrg(ctx, current.ProjectID)
				if err != nil {
					return false, err
				}
				policy, err := teamcreation.LockRepositoryVisibility(tx.orm, teamID)
				if err != nil {
					return false, err
				}
				return true, s.checkTeamPublicVisibility(tx.orm, policy, callerID)
			}
			return true, nil
		},
		func(tx *Server) error { return tx.updateAuditedRepositorySettings(ctx, repoID, updates) },
	); err != nil {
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
			if repositorywiki.IsCompanionName(slug) {
				return nil, &apiError{status: http.StatusUnprocessableEntity, message: "the .wiki suffix is reserved for repository wikis"}
			}
			_, fromSpecial := teamprofile.RequiredVisibility(repo.Slug)
			_, toSpecial := teamprofile.RequiredVisibility(slug)
			if fromSpecial || toSpecial {
				return nil, &apiError{status: http.StatusUnprocessableEntity, message: "profile repository names are reserved and cannot be renamed"}
			}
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
	if body.Website != nil {
		website, err := repositoryWebsite(*body.Website)
		if err != nil {
			return nil, &apiError{status: http.StatusUnprocessableEntity, message: err.Error()}
		}
		updates["website"] = website
	}
	if body.Topics != nil {
		topics, err := repositoryTopics(*body.Topics)
		if err != nil {
			return nil, &apiError{status: http.StatusUnprocessableEntity, message: err.Error()}
		}
		updates["topics_data"] = topics
	}
	if body.Visibility != nil {
		if required, special := teamprofile.RequiredVisibility(repo.Slug); special && required != *body.Visibility {
			return nil, &apiError{status: http.StatusUnprocessableEntity, message: "team profile repositories require " + required + " visibility"}
		}
		if !validVisibility(*body.Visibility) {
			return nil, &apiError{status: http.StatusUnprocessableEntity, message: "invalid visibility"}
		}
		updates["visibility"] = *body.Visibility
	}
	if body.Archived != nil {
		updates["archived"] = *body.Archived
	}
	if body.PauseNewIssues != nil {
		updates["pause_new_issues"] = *body.PauseNewIssues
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
	if repo == nil || (!repo.isUserVisible() && !pendingRepositoryDeletion(repo.ProvisioningState)) {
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
	scope, err := s.managedDeletionScope(s.orm.WithContext(r.Context()), repo.ID)
	if err == nil {
		err = deletionPauseError(scope)
	}
	if err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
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
	if err := s.deleteRepositoryEverywhere(r.Context(), repo, managedDeleteConfirmation{actor: callerID, slug: confirm}); err != nil {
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
// row and its dependent metadata. Ordinary managed repositories record an
// exact native acknowledgement before beginning local cleanup.
func (s *Server) deleteRepositoryEverywhere(ctx context.Context, repo *repository, confirmation managedDeleteConfirmation) error {
	var hasWiki bool
	if err := s.orm.WithContext(ctx).Raw("SELECT EXISTS(SELECT 1 FROM repository_wikis WHERE repository_id=?)", repo.ID).Row().Scan(&hasWiki); err != nil {
		return err
	}
	if hasWiki {
		return &apiError{status: http.StatusConflict, message: "repository has a bound native wiki; remove the wiki before deleting its parent"}
	}
	var governed bool
	if err := s.orm.WithContext(ctx).Raw("SELECT EXISTS(SELECT 1 FROM access_group_repository_lineage WHERE repository_id=?)", repo.ID).Row().Scan(&governed); err != nil {
		return err
	}
	if governed && s.remote != "" && repo.Archived {
		return &apiError{status: http.StatusConflict, message: "unarchive this governed repository before deleting it in Lore"}
	}
	if managedRepositoryDeletionState(repo.ProvisioningState) || !governed && s.remote != "" {
		if governed {
			return &apiError{status: http.StatusConflict, message: "repository governance changed; deletion was not completed"}
		}
		if err := s.deleteOrdinaryManagedRepository(ctx, repo, confirmation); err != nil {
			return err
		}
		s.removeDeletedRepositoryWorkspace(repo)
		return nil
	}
	wasDeleting := repo.ProvisioningState == "deleting"
	// Fence both initial and retry admissions; do not lock Team rows while holding
	// the repository fence. Already-admitted cleanup below is allowed to complete.
	if err := s.orm.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("UPDATE repositories SET id=id WHERE id=?", repo.ID).Error; err != nil {
			return err
		}
		scope, err := s.managedDeletionScope(tx, repo.ID)
		if err != nil {
			return err
		}
		if err := deletionPauseError(scope); err != nil {
			return err
		}
		if wasDeleting {
			var n int64
			if err := tx.Model(&repositoryRow{}).Where("id=? AND provisioning_state='deleting' AND NOT EXISTS (SELECT 1 FROM repository_wikis WHERE repository_id=?)", repo.ID, repo.ID).Count(&n).Error; err != nil {
				return err
			}
			if n != 1 {
				return &apiError{http.StatusConflict, "repository changed or gained a bound wiki; reload before deleting"}
			}
			return nil
		}
		result := tx.Model(&repositoryRow{}).
			Where("id=? AND provisioning_state=? AND NOT EXISTS (SELECT 1 FROM repository_wikis WHERE repository_id=?)",
				repo.ID, repo.ProvisioningState, repo.ID).Update("provisioning_state", "deleting")
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return &apiError{http.StatusConflict, "repository changed or gained a bound wiki; reload before deleting"}
		}
		return nil
	}, managedDeletionTxOptions(s.orm)...); err != nil {
		return err
	}
	if s.remote != "" && validLoreRemoteName(repo.LoreRemoteName) {
		if s.lore == nil {
			s.restoreProvisioningState(ctx, repo, wasDeleting)
			return &apiError{status: http.StatusServiceUnavailable, message: "lore integration is not available"}
		}
		if err := s.deleteGovernedNativeRepository(ctx, repo); err != nil {
			s.restoreProvisioningState(ctx, repo, wasDeleting)
			return err
		}
	}
	if err := s.deleteRepositoryMetadata(ctx, repo.ID); err != nil {
		return err
	}
	s.removeDeletedRepositoryWorkspace(repo)
	return nil
}

func (s *Server) removeDeletedRepositoryWorkspace(repo *repository) {
	if workspace, err := s.workspacePath(repo.StorageID); err == nil {
		if removeErr := os.RemoveAll(workspace); removeErr != nil {
			log.Printf("sourcelab: repository_cleanup repository=%s error=%v", repo.ID, removeErr)
		}
	}
}

func (s *Server) restoreProvisioningState(ctx context.Context, repo *repository, wasDeleting bool) {
	if wasDeleting {
		return
	}
	_ = s.setProvisioningState(ctx, repo.ID, repo.ProvisioningState)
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
			resolved, err := s.repositoryRouteNamespace(r.Context(), candidate)
			if err != nil {
				api := normalizeError(err)
				fail(w, r, api.status, api.message)
				return
			}
			writeJSON(w, http.StatusOK, s.repositoryResponseFor(candidate, resolved))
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
	orgIDs, err := s.membershipTeamNamespaceIDs(r.Context(), callerID)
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
		owner, err := s.repositoryRouteNamespace(r.Context(), &repos[i])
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
	return timeutil.FormatTimestamp(time.Now())
}
