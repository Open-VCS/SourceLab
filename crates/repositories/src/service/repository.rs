//! Repository service trait and implementation with permission checks.

use async_trait::async_trait;
use serde::Serialize;
use sourcelab_database::Database;
use sourcelab_organisations::{MembershipRepository, Permission};
use sourcelab_users::UserRepository;
use sourcelab_primitives::DomainError;
use sourcelab_primitives::{PaginatedResponse, PaginationParams};

use crate::repo::{ProjectRepository, RepositoryRepository};
use crate::types::{
    CollaboratorRole, ProjectId, Repository, RepositoryCollaborator, RepositoryId,
    RepositoryProvisioningState, RepositoryVisibility, UserId,
};

// ---------------------------------------------------------------------------
// RepositoryService trait
// ---------------------------------------------------------------------------

/// Service for repository metadata operations.
#[async_trait]
pub trait RepositoryService: Send + Sync {
    /// Create a new repository.
    async fn create_repository(
        &self,
        project_id: ProjectId,
        slug: &str,
        visibility: RepositoryVisibility,
    ) -> Result<Repository, DomainError>;

    /// Get a repository by ID.
    async fn get_repository(&self, id: RepositoryId) -> Result<Repository, DomainError>;

    /// List repositories for a project with pagination.
    async fn list_repositories(
        &self,
        project_id: ProjectId,
        params: PaginationParams,
    ) -> Result<PaginatedResponse<Repository>, DomainError>;

    /// Update a repository's metadata (slug, visibility).
    async fn update_repository(
        &self,
        id: RepositoryId,
        slug: &str,
        visibility: RepositoryVisibility,
    ) -> Result<Repository, DomainError>;

    /// Delete a repository.
    async fn delete_repository(&self, id: RepositoryId) -> Result<(), DomainError>;
}

// ---------------------------------------------------------------------------
// RepositoryService implementation
// ---------------------------------------------------------------------------

/// Service for repository metadata operations with permission checks.
pub struct RepositoryServiceImpl<'a> {
    db: &'a Database,
}

impl<'a> RepositoryServiceImpl<'a> {
    /// Create a new RepositoryServiceImpl.
    pub fn new(db: &'a Database) -> Self {
        Self { db }
    }

    /// Create a new repository, or retry an existing incomplete one.
    ///
    /// If a repository with the same `project_id` + `slug` already exists:
    /// - `Provisioning` or `Failed`: returns the existing row (caller should
    ///   pass it to `LoreProvisioningService::provision` to retry).
    /// - `Active` or `Deleting`: returns `DomainError::Conflict`.
    ///
    /// Caller must have `ManageProject` permission.
    pub async fn create(
        &self,
        project_id: ProjectId,
        slug: &str,
        visibility: RepositoryVisibility,
        caller_id: UserId,
    ) -> Result<Repository, DomainError> {
        let conn = self.db.connection();
        let project_repo = ProjectRepository::new(conn);
        let membership_repo = MembershipRepository::new(conn);
        let repo_repo = RepositoryRepository::new(conn);

        // Validate inputs
        if slug.is_empty() || slug.len() > 255 {
            return Err(DomainError::InvalidOperation(
                "slug must be between 1 and 255 characters".to_string(),
            ));
        }

        // Get the project to find its org
        let project = project_repo
            .find_by_id(project_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| DomainError::NotFound(format!("project {project_id:?}")))?;

        // Check caller permission
        let caller_membership = membership_repo
            .find_by_org_and_user(project.organisation_id, caller_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| {
                DomainError::PermissionDenied("not a member of this organisation".to_string())
            })?;

        if !caller_membership.role.allows(Permission::ManageProject) {
            return Err(DomainError::PermissionDenied(
                "insufficient permissions to create repositories".to_string(),
            ));
        }

        // Check for existing repository with same project+slug.
        if let Some(existing) = repo_repo
            .find_by_project_and_slug(project_id, slug)
            .await
            .map_err(DomainError::from)?
        {
            match existing.provisioning_state {
                // Incomplete states: reuse the existing row.
                RepositoryProvisioningState::Provisioning | RepositoryProvisioningState::Failed => {
                    return Ok(existing);
                }
                // Terminal/conflict states: reject.
                RepositoryProvisioningState::Active | RepositoryProvisioningState::Deleting => {
                    return Err(DomainError::Conflict(format!(
                        "repository with slug '{slug}' already exists in project {project_id:?}"
                    )));
                }
            }
        }

        // Resolve owner username.
        let owner_username = self.resolve_username(caller_id).await?;

        // No existing row — insert a new one.
        let storage_id = sourcelab_primitives::RepositoryStorageId::new();
        repo_repo
            .create(
                project_id,
                storage_id,
                caller_id,
                &owner_username,
                slug,
                visibility,
            )
            .await
            .map_err(DomainError::from)
    }

    /// Get a repository by ID.
    ///
    /// Public repos can be viewed by anyone. Private repos require owner,
    /// collaborator, or organisation access.
    pub async fn get(
        &self,
        repo_id: RepositoryId,
        caller_id: Option<UserId>,
    ) -> Result<Repository, DomainError> {
        let conn = self.db.connection();
        let repo_repo = RepositoryRepository::new(conn);

        let repo = repo_repo
            .find_by_id(repo_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| DomainError::NotFound(format!("repository {repo_id:?}")))?;

        // Public repos are visible to anyone.
        if repo.visibility.is_public() {
            return Ok(repo);
        }

        if self.can_view(&repo, caller_id).await? {
            return Ok(repo);
        }

        Err(DomainError::NotFound(format!("repository {repo_id:?}")))
    }

    /// List repositories for a project.
    ///
    /// Authenticated members see all repos. Unauthenticated callers see only
    /// public repos.
    pub async fn list_by_project(
        &self,
        project_id: ProjectId,
        caller_id: Option<UserId>,
    ) -> Result<Vec<Repository>, DomainError> {
        let conn = self.db.connection();
        let repo_repo = RepositoryRepository::new(conn);

        let mut repos = repo_repo
            .list_by_project(project_id)
            .await
            .map_err(DomainError::from)?;

        if let Some(caller_id) = caller_id {
            // Authenticated: check if caller is an org member with ViewRepository.
            let project_repo = ProjectRepository::new(conn);
            let membership_repo = MembershipRepository::new(conn);

            let project = project_repo
                .find_by_id(project_id)
                .await
                .map_err(DomainError::from)?
                .ok_or_else(|| DomainError::NotFound(format!("project {project_id:?}")))?;

            if let Ok(Some(membership)) = membership_repo
                .find_by_org_and_user(project.organisation_id, caller_id)
                .await
            {
                if membership.role.allows(Permission::ViewRepository) {
                    // Member with permission: return all repos.
                    return Ok(repos);
                }
            }
        }

        // Non-member or no permission: only return public repos.
        repos.retain(|r| r.visibility.is_public());
        Ok(repos)
    }

    /// Update a repository's metadata. Caller must have AdministerRepository permission.
    pub async fn update(
        &self,
        repo_id: RepositoryId,
        slug: &str,
        visibility: RepositoryVisibility,
        caller_id: UserId,
    ) -> Result<Repository, DomainError> {
        let conn = self.db.connection();
        let repo_repo = RepositoryRepository::new(conn);

        if slug.is_empty() || slug.len() > 255 {
            return Err(DomainError::InvalidOperation(
                "slug must be between 1 and 255 characters".to_string(),
            ));
        }

        let repo = repo_repo
            .find_by_id(repo_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| DomainError::NotFound(format!("repository {repo_id:?}")))?;

        if !self.can_admin(&repo, caller_id).await? {
            return Err(DomainError::PermissionDenied(
                "insufficient permissions to update repository".to_string(),
            ));
        }

        repo_repo
            .update(repo_id, slug, visibility)
            .await
            .map_err(DomainError::from)
    }

    /// Delete a repository. Caller must have AdministerRepository permission.
    pub async fn delete(
        &self,
        repo_id: RepositoryId,
        caller_id: UserId,
    ) -> Result<(), DomainError> {
        let conn = self.db.connection();
        let repo_repo = RepositoryRepository::new(conn);

        let repo = repo_repo
            .find_by_id(repo_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| DomainError::NotFound(format!("repository {repo_id:?}")))?;

        if !self.can_admin(&repo, caller_id).await? {
            return Err(DomainError::PermissionDenied(
                "insufficient permissions to delete repository".to_string(),
            ));
        }

        repo_repo.delete(repo_id).await.map_err(DomainError::from)
    }

    /// List all repositories the user has access to.
    pub async fn list_for_user(&self, caller_id: UserId) -> Result<Vec<Repository>, DomainError> {
        let conn = self.db.connection();
        let repo_repo = RepositoryRepository::new(conn);
        let membership_repo = MembershipRepository::new(conn);
        let memberships = membership_repo
            .list_by_user(caller_id)
            .await
            .map_err(DomainError::from)?;

        let mut all_repos = Vec::new();
        for mship in &memberships {
            let projects = ProjectRepository::new(conn)
                .list_by_organisation(mship.organisation_id)
                .await
                .map_err(DomainError::from)?;
            for project in &projects {
                let repos = repo_repo
                    .list_by_project(project.id)
                    .await
                    .map_err(DomainError::from)?;
                all_repos.extend(repos);
            }
        }

        Ok(all_repos)
    }

    /// Resolve the owner username for a repository by walking its project's organisation.
    pub async fn resolve_owner_for_repo(
        &self,
        repo_id: RepositoryId,
    ) -> Result<String, DomainError> {
        let conn = self.db.connection();
        let repo_repo = RepositoryRepository::new(conn);
        let membership_repo = MembershipRepository::new(conn);
        let user_repo = UserRepository::new(conn);

        let repo = repo_repo
            .find_by_id(repo_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| DomainError::NotFound(format!("repository {repo_id:?}")))?;

        let project = ProjectRepository::new(conn)
            .find_by_id(repo.project_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| DomainError::NotFound(format!("project {:?}", repo.project_id)))?;

        let memberships = membership_repo
            .list_by_organisation(project.organisation_id)
            .await
            .map_err(DomainError::from)?;

        let owner_membership = memberships
            .into_iter()
            .find(|m| m.role == sourcelab_organisations::MembershipRole::Owner)
            .ok_or_else(|| DomainError::NotFound("no owner found for organisation".to_string()))?;

        let owner_user = user_repo
            .find_by_id(owner_membership.user_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| DomainError::NotFound("owner user not found".to_string()))?;

        Ok(owner_user.username)
    }

    /// Resolve a user's username by ID.
    pub async fn resolve_username(&self, user_id: UserId) -> Result<String, DomainError> {
        let conn = self.db.connection();
        let user_repo = UserRepository::new(conn);
        let user = user_repo
            .find_by_id(user_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| DomainError::NotFound(format!("user {user_id:?}")))?;
        Ok(user.username)
    }

    /// Get a repository by owner username and slug.
    ///
    /// Public repos can be viewed by anyone. Private repos require owner,
    /// collaborator, or organisation access.
    pub async fn get_by_owner_and_slug(
        &self,
        owner: &str,
        slug: &str,
        caller_id: Option<UserId>,
    ) -> Result<Repository, DomainError> {
        let conn = self.db.connection();
        let user_repo = UserRepository::new(conn);
        let membership_repo = MembershipRepository::new(conn);
        let project_repo = ProjectRepository::new(conn);
        let repo_repo = RepositoryRepository::new(conn);

        let user = user_repo
            .find_by_username(owner)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| DomainError::NotFound(format!("user '{owner}' not found")))?;

        let memberships = membership_repo
            .list_by_user(user.id)
            .await
            .map_err(DomainError::from)?;

        for membership in &memberships {
            let projects = project_repo
                .list_by_organisation(membership.organisation_id)
                .await
                .map_err(DomainError::from)?;

            for project in &projects {
                if let Some(repo) = repo_repo
                    .find_by_project_and_slug(project.id, slug)
                    .await
                    .map_err(DomainError::from)?
                {
                    // Public repos are visible to anyone.
                    if repo.visibility.is_public() {
                        return Ok(repo);
                    }

                    if self.can_view(&repo, caller_id).await? {
                        return Ok(repo);
                    }

                    // Private repo without access: skip, continue looking.
                }
            }
        }

        Err(DomainError::NotFound(format!(
            "repository '{slug}' not found for user '{owner}'"
        )))
    }

    /// Return whether a caller can push to a repository.
    pub async fn can_push(
        &self,
        repo: &Repository,
        caller_id: UserId,
    ) -> Result<bool, DomainError> {
        self.has_repository_permission(repo, caller_id, Permission::PushRepository)
            .await
    }

    /// Return whether a caller can administer a repository.
    pub async fn can_admin(
        &self,
        repo: &Repository,
        caller_id: UserId,
    ) -> Result<bool, DomainError> {
        self.has_repository_permission(repo, caller_id, Permission::AdministerRepository)
            .await
    }

    async fn can_view(
        &self,
        repo: &Repository,
        caller_id: Option<UserId>,
    ) -> Result<bool, DomainError> {
        match caller_id {
            Some(caller_id) => {
                self.has_repository_permission(repo, caller_id, Permission::ViewRepository)
                    .await
            }
            None => Ok(false),
        }
    }

    async fn has_repository_permission(
        &self,
        repo: &Repository,
        caller_id: UserId,
        permission: Permission,
    ) -> Result<bool, DomainError> {
        if repo.owner_id == caller_id {
            return Ok(true);
        }

        let minimum_role = match permission {
            Permission::ViewRepository => CollaboratorRole::Read,
            Permission::PushRepository => CollaboratorRole::Write,
            Permission::AdministerRepository => CollaboratorRole::Admin,
            Permission::CreateIssue
            | Permission::CommentOnIssue
            | Permission::ManageProject
            | Permission::ManageMemberships
            | Permission::ManageOrganisation => return Ok(false),
        };

        let conn = self.db.connection();
        let repo_repo = RepositoryRepository::new(conn);
        if repo_repo
            .has_collaborator_with_permission(repo.id, caller_id, minimum_role)
            .await
            .map_err(DomainError::from)?
        {
            return Ok(true);
        }

        let project = ProjectRepository::new(conn)
            .find_by_id(repo.project_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| DomainError::NotFound(format!("project {:?}", repo.project_id)))?;

        let membership = MembershipRepository::new(conn)
            .find_by_org_and_user(project.organisation_id, caller_id)
            .await
            .map_err(DomainError::from)?;

        Ok(membership.is_some_and(|membership| membership.role.allows(permission)))
    }

    /// List collaborators for a repository. Caller must have ViewRepository permission.
    pub async fn list_collaborators(
        &self,
        repo_id: RepositoryId,
        caller_id: UserId,
    ) -> Result<Vec<RepositoryCollaborator>, DomainError> {
        let conn = self.db.connection();
        let repo_repo = RepositoryRepository::new(conn);

        let repo = repo_repo
            .find_by_id(repo_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| DomainError::NotFound(format!("repository {repo_id:?}")))?;

        // Caller needs at least view access.
        if !self.can_view(&repo, Some(caller_id)).await? {
            return Err(DomainError::PermissionDenied(
                "insufficient permissions to list collaborators".to_string(),
            ));
        }

        repo_repo
            .list_collaborators(repo_id)
            .await
            .map_err(DomainError::from)
    }

    /// Add a collaborator to a repository. Caller must have AdministerRepository permission.
    pub async fn add_collaborator(
        &self,
        repo_id: RepositoryId,
        user_id: UserId,
        role: CollaboratorRole,
        caller_id: UserId,
    ) -> Result<RepositoryCollaborator, DomainError> {
        let conn = self.db.connection();
        let repo_repo = RepositoryRepository::new(conn);

        let repo = repo_repo
            .find_by_id(repo_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| DomainError::NotFound(format!("repository {repo_id:?}")))?;

        if !self.can_admin(&repo, caller_id).await? {
            return Err(DomainError::PermissionDenied(
                "insufficient permissions to manage collaborators".to_string(),
            ));
        }

        repo_repo
            .add_collaborator(repo_id, user_id, role)
            .await
            .map_err(DomainError::from)
    }

    /// Remove a collaborator from a repository. Caller must have AdministerRepository
    /// permission.
    pub async fn remove_collaborator(
        &self,
        repo_id: RepositoryId,
        user_id: UserId,
        caller_id: UserId,
    ) -> Result<(), DomainError> {
        let conn = self.db.connection();
        let repo_repo = RepositoryRepository::new(conn);

        let repo = repo_repo
            .find_by_id(repo_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| DomainError::NotFound(format!("repository {repo_id:?}")))?;

        if !self.can_admin(&repo, caller_id).await? {
            return Err(DomainError::PermissionDenied(
                "insufficient permissions to manage collaborators".to_string(),
            ));
        }

        repo_repo
            .remove_collaborator(repo_id, user_id)
            .await
            .map_err(DomainError::from)
    }

    /// Look up a repository by its Lore remote name and check whether the caller
    /// has the requested permission.
    pub async fn get_by_remote_name(
        &self,
        remote_name: &str,
        caller_id: UserId,
        permission: Permission,
    ) -> Result<PermissionCheckResult, DomainError> {
        let conn = self.db.connection();
        let repo_repo = RepositoryRepository::new(conn);

        let repo = repo_repo
            .find_by_lore_remote_name(remote_name)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| {
                DomainError::NotFound(format!(
                    "repository with remote name '{remote_name}' not found"
                ))
            })?;

        let allowed = self
            .has_repository_permission(&repo, caller_id, permission)
            .await?;

        Ok(PermissionCheckResult { allowed })
    }

    /// Look up a repository by its Lore repository ID and check whether the caller
    /// has the requested permission.
    pub async fn get_by_lore_repository_id(
        &self,
        lore_id: &str,
        caller_id: UserId,
        permission: Permission,
    ) -> Result<PermissionCheckResult, DomainError> {
        let conn = self.db.connection();
        let repo_repo = RepositoryRepository::new(conn);

        let repo = repo_repo
            .find_by_lore_repository_id(lore_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| {
                DomainError::NotFound(format!("repository with lore ID '{lore_id}' not found"))
            })?;

        let allowed = self
            .has_repository_permission(&repo, caller_id, permission)
            .await?;

        Ok(PermissionCheckResult { allowed })
    }
}

/// Result of a permission check.
#[derive(Debug, Clone, Serialize, utoipa::ToSchema)]
pub struct PermissionCheckResult {
    /// Whether the caller has the requested permission.
    pub allowed: bool,
}

// ---------------------------------------------------------------------------
// Trait implementation
// ---------------------------------------------------------------------------

#[async_trait]
impl<'a> RepositoryService for RepositoryServiceImpl<'a> {
    async fn create_repository(
        &self,
        _project_id: ProjectId,
        _slug: &str,
        _visibility: RepositoryVisibility,
    ) -> Result<Repository, DomainError> {
        // Delegate to the concrete method with the caller context.
        // This requires a caller_id. Since the trait doesn't have one,
        // we return an error indicating the caller must be authenticated.
        Err(DomainError::PermissionDenied(
            "direct trait call requires authenticated caller; use create() instead".to_string(),
        ))
    }

    async fn get_repository(&self, id: RepositoryId) -> Result<Repository, DomainError> {
        // Public access for the trait version.
        self.get(id, None).await
    }

    async fn list_repositories(
        &self,
        project_id: ProjectId,
        _params: PaginationParams,
    ) -> Result<PaginatedResponse<Repository>, DomainError> {
        let repos = self.list_by_project(project_id, None).await?;
        let total = repos.len() as u64;
        Ok(PaginatedResponse::new(repos, total, 1, 100))
    }

    async fn update_repository(
        &self,
        _id: RepositoryId,
        _slug: &str,
        _visibility: RepositoryVisibility,
    ) -> Result<Repository, DomainError> {
        Err(DomainError::PermissionDenied(
            "direct trait call requires authenticated caller; use update() instead".to_string(),
        ))
    }

    async fn delete_repository(&self, _id: RepositoryId) -> Result<(), DomainError> {
        Err(DomainError::PermissionDenied(
            "direct trait call requires authenticated caller; use delete() instead".to_string(),
        ))
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use sourcelab_organisations::{MembershipRole, OrganisationRepository};

    async fn setup_db() -> (Database, UserId, ProjectId) {
        let cfg = sourcelab_database::DatabaseConfig {
            url: "sqlite::memory:".to_string(),
            max_connections: 1,
            min_connections: 1,
            ..Default::default()
        };
        let database = Database::new(cfg).await.unwrap();
        database.apply_sqlite_pragmas().await.unwrap();
        sourcelab_migration::run_migrations(database.connection()).await.unwrap();
        let repo = UserRepository::new(database.connection());
        let user = repo
            .create("repouser", "repo@test.com", "hash")
            .await
            .unwrap();
        let org_repo = OrganisationRepository::new(database.connection());
        let org = org_repo.create("repo-org", "Repository Org").await.unwrap();
        let mship = MembershipRepository::new(database.connection());
        mship.create(org.id, user.id, MembershipRole::Owner)
            .await
            .unwrap();
        let proj_repo = ProjectRepository::new(database.connection());
        let project = proj_repo
            .create(org.id, "repo-proj", "Repo Project")
            .await
            .unwrap();
        (database, user.id, project.id)
    }

    #[tokio::test]
    async fn test_create_repository() {
        let (db, uid, pid) = setup_db().await;
        let svc = RepositoryServiceImpl::new(&db);
        let r = svc
            .create(pid, "my-repo", RepositoryVisibility::Private, uid)
            .await
            .unwrap();
        assert_eq!(r.slug, "my-repo");
        assert_eq!(r.visibility, RepositoryVisibility::Private);
    }

    #[tokio::test]
    async fn test_get_repository() {
        let (db, uid, pid) = setup_db().await;
        let svc = RepositoryServiceImpl::new(&db);
        let r = svc
            .create(pid, "get-repo", RepositoryVisibility::Private, uid)
            .await
            .unwrap();
        let got = svc.get(r.id, Some(uid)).await.unwrap();
        assert_eq!(got.id, r.id);
    }

    #[tokio::test]
    async fn test_get_public_repo_no_auth() {
        let (db, uid, pid) = setup_db().await;
        let svc = RepositoryServiceImpl::new(&db);
        let r = svc
            .create(pid, "pub-repo", RepositoryVisibility::Public, uid)
            .await
            .unwrap();
        let got = svc.get(r.id, None).await.unwrap();
        assert_eq!(got.id, r.id);
    }

    #[tokio::test]
    async fn test_get_private_repo_no_auth_fails() {
        let (db, uid, pid) = setup_db().await;
        let svc = RepositoryServiceImpl::new(&db);
        let r = svc
            .create(pid, "priv-repo", RepositoryVisibility::Private, uid)
            .await
            .unwrap();
        assert!(svc.get(r.id, None).await.is_err());
    }

    #[tokio::test]
    async fn test_list_by_project() {
        let (db, uid, pid) = setup_db().await;
        let svc = RepositoryServiceImpl::new(&db);
        svc.create(pid, "r1", RepositoryVisibility::Private, uid)
            .await
            .unwrap();
        svc.create(pid, "r2", RepositoryVisibility::Private, uid)
            .await
            .unwrap();
        let repos = svc.list_by_project(pid, Some(uid)).await.unwrap();
        assert_eq!(repos.len(), 2);
    }

    #[tokio::test]
    async fn test_update_repository() {
        let (db, uid, pid) = setup_db().await;
        let svc = RepositoryServiceImpl::new(&db);
        let r = svc
            .create(pid, "update-me", RepositoryVisibility::Private, uid)
            .await
            .unwrap();
        let upd = svc
            .update(r.id, "updated", RepositoryVisibility::Public, uid)
            .await
            .unwrap();
        assert_eq!(upd.slug, "updated");
        assert_eq!(upd.visibility, RepositoryVisibility::Public);
    }

    #[tokio::test]
    async fn test_delete_repository() {
        let (db, uid, pid) = setup_db().await;
        let svc = RepositoryServiceImpl::new(&db);
        let r = svc
            .create(pid, "delete-me", RepositoryVisibility::Private, uid)
            .await
            .unwrap();
        svc.delete(r.id, uid).await.unwrap();
        assert!(svc.get(r.id, Some(uid)).await.is_err());
    }

    #[tokio::test]
    async fn test_resolve_username() {
        let (db, uid, _pid) = setup_db().await;
        let svc = RepositoryServiceImpl::new(&db);
        let name = svc.resolve_username(uid).await.unwrap();
        assert_eq!(name, "repouser");
    }

    #[tokio::test]
    async fn test_list_for_user() {
        let (db, uid, pid) = setup_db().await;
        let svc = RepositoryServiceImpl::new(&db);
        svc.create(pid, "u-repo", RepositoryVisibility::Public, uid)
            .await
            .unwrap();
        let repos = svc.list_for_user(uid).await.unwrap();
        assert_eq!(repos.len(), 1);
    }

    #[tokio::test]
    async fn test_get_by_remote_name_not_found() {
        let (db, uid, _pid) = setup_db().await;
        let svc = RepositoryServiceImpl::new(&db);
        let result = svc
            .get_by_remote_name("nonexistent", uid, Permission::ViewRepository)
            .await;
        assert!(result.is_err());
    }

    #[tokio::test]
    async fn test_can_push_owner() {
        let (db, uid, pid) = setup_db().await;
        let svc = RepositoryServiceImpl::new(&db);
        let r = svc
            .create(pid, "push-test", RepositoryVisibility::Private, uid)
            .await
            .unwrap();
        assert!(svc.can_push(&r, uid).await.unwrap());
    }

    #[tokio::test]
    async fn test_can_admin_owner() {
        let (db, uid, pid) = setup_db().await;
        let svc = RepositoryServiceImpl::new(&db);
        let r = svc
            .create(pid, "admin-test", RepositoryVisibility::Private, uid)
            .await
            .unwrap();
        assert!(svc.can_admin(&r, uid).await.unwrap());
    }

    #[tokio::test]
    async fn test_invalid_slug_rejected() {
        let (db, uid, pid) = setup_db().await;
        let svc = RepositoryServiceImpl::new(&db);
        assert!(svc
            .create(pid, "", RepositoryVisibility::Private, uid)
            .await
            .is_err());
    }
}
