package repoapi

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Open-VCS/SourceLab/internal/issueintake"
	"github.com/Open-VCS/SourceLab/internal/repositoryacl"
	"github.com/Open-VCS/SourceLab/internal/store"
	"github.com/Open-VCS/SourceLab/internal/teamcreation"
	"github.com/Open-VCS/SourceLab/internal/teamprofile"
)

// userSummary is the minimal user projection exposed by collaborator and
// settings responses. It never carries credentials or email addresses.
type userSummary struct {
	ID       string `json:"id"`
	Username string `json:"username"`
}

type repositorySettingsDetail struct {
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
	IconVersion       string   `json:"icon_version,omitempty"`
}

type repositoryStorageResponse struct {
	StorageBytes   int64  `json:"storage_bytes"`
	RevisionCount  int    `json:"revision_count"`
	LatestRevision string `json:"latest_revision"`
	StatsAvailable bool   `json:"stats_available"`
}

type repositorySettingsResponse struct {
	Repository    repositorySettingsDetail   `json:"repository"`
	Owner         userSummary                `json:"owner"`
	Collaborators []collaboratorUserResponse `json:"collaborators"`
	Storage       repositoryStorageResponse  `json:"storage"`
	// DefaultBranchSupported records the upstream Lore limitation: stock
	// Lore v0.15.0 exposes no supported API for configuring a repository's
	// default branch. The field is false so the UI never offers a dead control.
	DefaultBranchSupported    bool               `json:"default_branch_supported"`
	ManagedDeletionPauseScope string             `json:"managed_deletion_pause_scope,omitempty"`
	ManagedDeletionAllowed    bool               `json:"managed_deletion_allowed"`
	IssueIntake               issueintake.Policy `json:"issue_intake"`
	TeamRequiresPrivate       bool               `json:"team_requires_private,omitempty"`
}

type repositoryPermissionsResponse struct {
	CanView                  bool   `json:"can_view"`
	CanWrite                 bool   `json:"can_write"`
	CanAdmin                 bool   `json:"can_admin"`
	CanCreateIssue           bool   `json:"can_create_issue"`
	CanCommentOnIssue        bool   `json:"can_comment_on_issue"`
	IssueCreationRestriction string `json:"issue_creation_restriction,omitempty"`
	Archived                 bool   `json:"archived"`
	IssuesEnabled            bool   `json:"issues_enabled"`
	PullsEnabled             bool   `json:"pulls_enabled"`
}

type transferRepositoryRequest struct {
	UserID   string `json:"user_id"`
	Username string `json:"username"`
}

// loadAdminRepository resolves the caller and the repository, then requires
// repository administration rights. Private repositories the caller cannot
// see stay concealed as 404; visible but unauthorised repositories return 403.
func (s *Server) loadAdminRepository(w http.ResponseWriter, r *http.Request) (*repository, string, bool) {
	callerID, ok := s.caller(w, r, true)
	if !ok {
		return nil, "", false
	}
	repoID := r.PathValue("repo_id")
	if !isUUID(repoID) {
		fail(w, r, http.StatusUnprocessableEntity, "invalid repository ID")
		return nil, "", false
	}
	repo, err := s.findRepository(r.Context(), repoID)
	if err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return nil, "", false
	}
	if repo == nil || !repo.isUserVisible() {
		fail(w, r, http.StatusNotFound, "repository not found")
		return nil, "", false
	}
	allowed, err := s.canAdmin(r.Context(), repo, callerID)
	if err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return nil, "", false
	}
	if !allowed {
		fail(w, r, http.StatusForbidden, "insufficient permissions to administer repository")
		return nil, "", false
	}
	return repo, callerID, true
}

func (s *Server) getRepositoryPermissions(w http.ResponseWriter, r *http.Request) {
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
	permissions := repositoryPermissionsResponse{
		CanView:       true,
		Archived:      repo.Archived,
		IssuesEnabled: repo.IssuesEnabled,
		PullsEnabled:  repo.PullsEnabled,
	}
	permissions.IssueCreationRestriction, err = issueintake.Restriction(s.orm.WithContext(r.Context()), repo.ID, s.configuration.NewIssueRestriction())
	if err != nil {
		fail(w, r, http.StatusServiceUnavailable, "could not verify issue intake policy")
		return
	}
	if callerID != "" {
		if allowed, err := s.hasRepositoryPermission(r.Context(), repo, callerID, permPushRepository); err == nil {
			permissions.CanWrite = allowed && !repo.Archived
		}
		if repo.IssuesEnabled && !repo.Archived {
			// Match the issue handlers' interpretation of historical roles,
			// not the stricter role set used for repository writes and admin.
			if permissions.IssueCreationRestriction == "" {
				if allowed, err := s.hasRepositoryPermissionWithPolicy(r.Context(), repo, callerID,
					repositoryacl.CreateIssue, repositoryacl.IssueCompatibility); err == nil {
					permissions.CanCreateIssue = allowed
				}
			}
			// Pausing intake doesn't close discussions.
			if allowed, err := s.hasRepositoryPermissionWithPolicy(r.Context(), repo, callerID,
				repositoryacl.CommentOnIssue, repositoryacl.IssueCompatibility); err == nil {
				permissions.CanCommentOnIssue = allowed
			}
		}
		if allowed, err := s.canAdmin(r.Context(), repo, callerID); err == nil {
			permissions.CanAdmin = allowed
		}
	}
	writeJSON(w, http.StatusOK, permissions)
}

func (s *Server) getRepositorySettings(w http.ResponseWriter, r *http.Request) {
	repo, _, ok := s.loadAdminRepository(w, r)
	if !ok {
		return
	}
	owner, err := s.ownerUsernameForRepository(r.Context(), repo.ID)
	if err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return
	}
	collaborators, err := s.listCollaboratorUsers(r.Context(), repo.ID)
	if err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return
	}
	issuePolicy, err := issueintake.Inspect(s.orm.WithContext(r.Context()), repo.ID, s.configuration.NewIssueRestriction())
	if err != nil {
		fail(w, r, http.StatusServiceUnavailable, "could not verify issue intake policy")
		return
	}
	teamID, err := s.projectOrg(r.Context(), repo.ProjectID)
	if err != nil {
		fail(w, r, http.StatusServiceUnavailable, "could not verify the repository Team")
		return
	}
	visibility, err := teamcreation.ReadRepositoryVisibility(s.orm.WithContext(r.Context()), teamID)
	if err != nil {
		fail(w, r, http.StatusServiceUnavailable, "could not verify Team visibility policy")
		return
	}
	scope, err := s.managedDeletionScope(s.orm.WithContext(r.Context()), repo.ID)
	if err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return
	}
	storage := repositoryStorageResponse{}
	if r.URL.Query().Get("include_storage") != "false" {
		storage = s.repositoryStorage(r.Context(), repo)
	}
	writeJSON(w, http.StatusOK, repositorySettingsResponse{
		Repository:             repositorySettingsDetailFrom(repo, s.publicRemoteURL(repo)),
		Owner:                  userSummary{ID: repo.OwnerID, Username: owner},
		Collaborators:          collaborators,
		Storage:                storage,
		IssueIntake:            issuePolicy,
		TeamRequiresPrivate:    visibility.RequirePrivateRepositories,
		DefaultBranchSupported: false,
		ManagedDeletionAllowed: scope == "", ManagedDeletionPauseScope: scope,
	})
}

func (s *Server) publicRemoteURL(repo *repository) *string {
	if s.remote != "" && s.publicRemote != "" && repo.ProvisioningState == "active" &&
		validLoreRemoteName(repo.LoreRemoteName) {
		url := s.publicRemote + "/" + repo.LoreRemoteName
		return &url
	}
	return nil
}

func repositorySettingsDetailFrom(repo *repository, remoteURL *string) repositorySettingsDetail {
	return repositorySettingsDetail{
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
		ProvisioningState: repo.ProvisioningState,
		LoreRemoteName:    repo.LoreRemoteName,
		LoreRemoteURL:     remoteURL,
		IconVersion:       repo.IconVersion,
		CreatedAt:         normalizeTimestamp(repo.CreatedAt),
	}
}

// repositoryStorage measures the managed workspace and asks Lore for the
// latest revision number. A failure in the Lore probe degrades the statistics
// instead of failing the settings page.
func (s *Server) repositoryStorage(ctx context.Context, repo *repository) repositoryStorageResponse {
	stats := repositoryStorageResponse{}
	if workspace, err := s.workspacePath(repo.StorageID); err == nil {
		if size, sizeErr := directorySize(workspace); sizeErr == nil {
			stats.StorageBytes = size
		}
	}
	if s.lore == nil || repo.ProvisioningState != "active" {
		return stats
	}
	workspace, err := s.workspacePath(repo.StorageID)
	if err != nil {
		return stats
	}
	// Bound the statistics probe: settings should stay responsive even when
	// native storage is slow or unreachable.
	probeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	events, err := s.runLore(probeCtx, workspace, true, "history", "1")
	if err != nil {
		return stats
	}
	for _, event := range events {
		if event.TagName != "revisionHistoryEntry" {
			continue
		}
		var entry loreHistoryEntry
		if err := json.Unmarshal(event.Data, &entry); err != nil || entry.Revision == "" {
			continue
		}
		stats.LatestRevision = entry.Revision
		stats.RevisionCount = int(entry.RevisionNumber)
		stats.StatsAvailable = true
		break
	}
	return stats
}

// directorySize sums regular file sizes beneath root without following
// symlinks, so storage figures cannot escape the repository workspace.
func directorySize(root string) (int64, error) {
	var total int64
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.Type()&os.ModeSymlink != 0 || !entry.Type().IsRegular() {
			return nil
		}
		info, infoErr := entry.Info()
		if infoErr != nil {
			return infoErr
		}
		total += info.Size()
		return nil
	})
	return total, err
}

func (s *Server) archiveRepository(w http.ResponseWriter, r *http.Request) {
	s.setArchived(w, r, true)
}

func (s *Server) unarchiveRepository(w http.ResponseWriter, r *http.Request) {
	s.setArchived(w, r, false)
}

func (s *Server) setArchived(w http.ResponseWriter, r *http.Request, archived bool) {
	repo, callerID, ok := s.loadAdminRepository(w, r)
	if !ok {
		return
	}
	if err := s.changeRepositoryArchive(r.Context(), callerID, repo.ID, archived, false); err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return
	}
	updated, err := s.findRepository(r.Context(), repo.ID)
	if err != nil || updated == nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return
	}
	s.respondRepository(r.Context(), w, http.StatusOK, updated, "")
}

func (s *Server) changeRepositoryArchive(ctx context.Context, actor, id string, archived, instanceAdmin bool) error {
	action := "archive"
	if !archived {
		action = "unarchive"
	}
	mutate := func(tx *Server) error {
		return tx.updateAuditedRepositorySettings(ctx, id, map[string]any{"archived": archived})
	}
	if instanceAdmin {
		return s.auditRepositoryMutation(ctx, actor, id, action,
			func(tx *Server, _ *repository) (bool, error) {
				return tx.lockInventoryAdministrator(ctx, actor)
			}, mutate)
	}
	return s.auditMutation(ctx, actor, id, action, mutate)
}

// updateAuditedRepositorySettings runs after the caller has locked and
// authorized this repository in auditRepositoryMutation. Keep every archive
// transition and its permanent capability revocation in the same transaction.
func (s *Server) updateAuditedRepositorySettings(ctx context.Context, id string, updates map[string]any) error {
	archived, includesArchive := updates["archived"].(bool)
	if !includesArchive {
		return s.updateRepositorySettings(ctx, id, updates)
	}
	current, err := s.findRepository(ctx, id)
	if err != nil {
		return err
	}
	if current == nil {
		return &apiError{http.StatusNotFound, "repository not found"}
	}
	changed := current.Archived != archived
	if !changed {
		// A repeated archive-only request changes no state and adds no audit.
		// Independent settings in the same PATCH must still be saved.
		if len(updates) == 1 {
			return errAuditNoChange
		}
		updates = maps.Clone(updates)
		delete(updates, "archived")
	}
	if err := s.updateRepositorySettings(ctx, id, updates); err != nil {
		return err
	}
	if changed && archived {
		return store.RevokeRepositoryLabelBots(s.orm.WithContext(ctx), id, time.Now().Unix())
	}
	return nil
}

func (s *Server) transferRepository(w http.ResponseWriter, r *http.Request) {
	repo, callerID, ok := s.loadAdminRepository(w, r)
	if !ok {
		return
	}
	var body transferRepositoryRequest
	if err := decodeJSON(r, &body); err != nil {
		fail(w, r, http.StatusBadRequest, "invalid request body")
		return
	}
	targetID := strings.TrimSpace(body.UserID)
	if targetID == "" && strings.TrimSpace(body.Username) != "" {
		resolved, err := s.userIDByUsername(r.Context(), strings.TrimSpace(body.Username))
		if err != nil {
			api := normalizeError(err)
			fail(w, r, api.status, "target user not found")
			return
		}
		targetID = resolved
	}
	if !isUUID(targetID) {
		fail(w, r, http.StatusUnprocessableEntity, "a valid target user is required")
		return
	}
	// Resolving the target also confirms the account exists.
	if _, err := s.usernameByID(r.Context(), targetID); err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, "target user not found")
		return
	}
	if targetID == repo.OwnerID {
		fail(w, r, http.StatusUnprocessableEntity, "repository is already owned by this user")
		return
	}
	ctx := r.Context()
	limit := s.userOwnedRepositoryLimit()
	if err := s.auditRepositoryMutation(ctx, callerID, repo.ID, "transfer", func(tx *Server, current *repository) (bool, error) {
		if err := lockRepositoryQuotaOwner(tx.orm, targetID); err != nil {
			return false, err
		}
		if allowed, err := tx.canAdmin(ctx, current, callerID); err != nil || !allowed {
			return false, err
		}
		if _, err := tx.usernameByID(ctx, targetID); err != nil {
			return false, err
		}
		if targetID == current.OwnerID {
			return false, &apiError{http.StatusUnprocessableEntity, "repository is already owned by this user"}
		}
		conflict, err := tx.repositorySlugOwnedBy(ctx, targetID, current.Slug, current.ID)
		if err != nil {
			return false, err
		}
		if conflict {
			return false, &apiError{http.StatusConflict, "target user already owns a repository named '" + current.Slug + "'"}
		}
		if limit != 0 {
			counted, err := isUserOwnedRepository(tx.orm, current)
			if err != nil {
				return false, err
			}
			if counted {
				if err := checkRepositoryQuota(tx.orm, targetID, current.ID, limit); err != nil {
					return false, err
				}
			}
		}
		return true, nil
	}, func(tx *Server) error {
		if err := tx.updateRepositorySettings(ctx, repo.ID, map[string]any{"owner_id": targetID}); err != nil {
			return err
		}
		return store.RevokeRepositoryLabelBots(tx.orm, repo.ID, time.Now().Unix())
	}); err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return
	}
	updated, err := s.findRepository(r.Context(), repo.ID)
	if err != nil || updated == nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return
	}
	s.respondRepository(r.Context(), w, http.StatusOK, updated, "")
}

func (s *Server) searchRegisteredUsers(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.caller(w, r, true); !ok {
		return
	}
	query := strings.TrimSpace(r.URL.Query().Get("query"))
	if len(query) < 1 {
		writeJSON(w, http.StatusOK, []userSummary{})
		return
	}
	if len(query) > 100 {
		query = query[:100]
	}
	users, err := s.searchUsers(r.Context(), query, 10)
	if err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return
	}
	writeJSON(w, http.StatusOK, users)
}

// audit preserves the operator's process-log audit sink. Durable audited
// SQL actions use auditMutation; completed repository deletion is log-only.
func (s *Server) audit(_ context.Context, actorID, repoID, action string) {
	log.Printf("sourcelab: repository_audit actor=%s repository=%s action=%s", actorID, repoID, action)
}

var errEmptyRepositoryName = errors.New("repository name is empty")

// normalizeRepositoryName validates and normalises a user-supplied repository
// name. Names must stay a single path component; slashes, backslashes, and
// control characters are rejected before normalisation.
func normalizeRepositoryName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" {
		return "", errEmptyRepositoryName
	}
	if len(name) > 255 {
		return "", errors.New("repository name must be at most 255 characters")
	}
	if strings.ContainsAny(name, "/\\") {
		return "", errors.New("repository name must not contain path separators")
	}
	for _, char := range name {
		if char < 0x20 || char == 0x7f {
			return "", errors.New("repository name must not contain control characters")
		}
	}
	lowered := strings.ToLower(name)
	if _, special := teamprofile.RequiredVisibility(lowered); special {
		return lowered, nil
	}
	var builder strings.Builder
	lastDash := false
	for _, char := range lowered {
		switch {
		case char >= 'a' && char <= 'z', char >= '0' && char <= '9', char == '.', char == '_':
			builder.WriteRune(char)
			lastDash = false
		default:
			if !lastDash {
				builder.WriteByte('-')
				lastDash = true
			}
		}
	}
	normalized := strings.Trim(builder.String(), "-.")
	if normalized == "" {
		return "", errEmptyRepositoryName
	}
	return normalized, nil
}
