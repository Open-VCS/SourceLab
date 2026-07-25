//! Repository metadata service with permission checks.

use sourcelab_database::{
    Database, MembershipRepository, ProjectRepository, RepositoryRepository, UserRepository,
};
use sourcelab_domain::{
    DomainError, Permission, ProjectId, Repository, RepositoryId, RepositoryProvisioningState,
    RepositoryVisibility, UserId,
};

/// Service for repository metadata operations with permission checks.
pub struct RepositoryService<'a> {
    db: &'a Database,
}

impl<'a> RepositoryService<'a> {
    /// Create a new RepositoryService.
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
        let storage_id = sourcelab_domain::RepositoryStorageId::new();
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
    /// Public repos can be viewed by anyone. Private repos require org membership
    /// with `ViewRepository` permission.
    pub async fn get(
        &self,
        repo_id: RepositoryId,
        caller_id: Option<UserId>,
    ) -> Result<Repository, DomainError> {
        let conn = self.db.connection();
        let repo_repo = RepositoryRepository::new(conn);
        let project_repo = ProjectRepository::new(conn);
        let membership_repo = MembershipRepository::new(conn);

        let repo = repo_repo
            .find_by_id(repo_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| DomainError::NotFound(format!("repository {repo_id:?}")))?;

        // Public repos are visible to anyone.
        if repo.visibility.is_public() {
            return Ok(repo);
        }

        // Private repos require org membership with ViewRepository.
        let caller_id = caller_id.ok_or_else(|| DomainError::AuthenticationRequired)?;
        let project = project_repo
            .find_by_id(repo.project_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| DomainError::NotFound(format!("project {:?}", repo.project_id)))?;

        let caller_membership = membership_repo
            .find_by_org_and_user(project.organisation_id, caller_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| {
                DomainError::PermissionDenied("not a member of this organisation".to_string())
            })?;

        if !caller_membership.role.allows(Permission::ViewRepository) {
            return Err(DomainError::PermissionDenied(
                "insufficient permissions".to_string(),
            ));
        }

        Ok(repo)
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
        let project_repo = ProjectRepository::new(conn);
        let membership_repo = MembershipRepository::new(conn);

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

        let project = project_repo
            .find_by_id(repo.project_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| DomainError::NotFound(format!("project {:?}", repo.project_id)))?;

        let caller_membership = membership_repo
            .find_by_org_and_user(project.organisation_id, caller_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| {
                DomainError::PermissionDenied("not a member of this organisation".to_string())
            })?;

        if !caller_membership
            .role
            .allows(Permission::AdministerRepository)
        {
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
        let project_repo = ProjectRepository::new(conn);
        let membership_repo = MembershipRepository::new(conn);

        let repo = repo_repo
            .find_by_id(repo_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| DomainError::NotFound(format!("repository {repo_id:?}")))?;

        let project = project_repo
            .find_by_id(repo.project_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| DomainError::NotFound(format!("project {:?}", repo.project_id)))?;

        let caller_membership = membership_repo
            .find_by_org_and_user(project.organisation_id, caller_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| {
                DomainError::PermissionDenied("not a member of this organisation".to_string())
            })?;

        if !caller_membership
            .role
            .allows(Permission::AdministerRepository)
        {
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

        repo_repo
            .list_by_user(caller_id)
            .await
            .map_err(DomainError::from)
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
            .find(|m| m.role == sourcelab_domain::MembershipRole::Owner)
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
    /// Public repos can be viewed by anyone. Private repos require org membership
    /// with `ViewRepository` permission.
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

                    // Private repos require org membership with ViewRepository.
                    if let Some(caller_id) = caller_id {
                        if let Ok(Some(caller_membership)) = membership_repo
                            .find_by_org_and_user(membership.organisation_id, caller_id)
                            .await
                        {
                            if caller_membership.role.allows(Permission::ViewRepository) {
                                return Ok(repo);
                            }
                        }
                    }

                    // Private repo without access: skip, continue looking.
                }
            }
        }

        Err(DomainError::NotFound(format!(
            "repository '{slug}' not found for user '{owner}'"
        )))
    }
}
