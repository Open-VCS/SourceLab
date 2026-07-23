//! Project service with permission checks.

use sourcelab_database::{Database, MembershipRepository, OrganisationRepository, ProjectRepository};
use sourcelab_domain::{DomainError, MembershipRole, OrganisationId, Permission, Project, ProjectId, UserId};

/// Service for project operations with permission checks.
pub struct ProjectService<'a> {
    db: &'a Database,
}

impl<'a> ProjectService<'a> {
    /// Create a new ProjectService.
    pub fn new(db: &'a Database) -> Self {
        Self { db }
    }

    /// Create a new project. Caller must have ManageProject permission.
    pub async fn create(
        &self,
        org_id: OrganisationId,
        slug: &str,
        name: &str,
        caller_id: UserId,
    ) -> Result<Project, DomainError> {
        let conn = self.db.connection();
        let project_repo = ProjectRepository::new(conn);
        let membership_repo = MembershipRepository::new(conn);

        // Validate inputs
        if slug.is_empty() || slug.len() > 255 {
            return Err(DomainError::InvalidOperation(
                "slug must be between 1 and 255 characters".to_string(),
            ));
        }
        if name.is_empty() || name.len() > 255 {
            return Err(DomainError::InvalidOperation(
                "name must be between 1 and 255 characters".to_string(),
            ));
        }

        // Check caller permission
        let caller_membership = membership_repo
            .find_by_org_and_user(org_id, caller_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| {
                DomainError::PermissionDenied("not a member of this organisation".to_string())
            })?;

        if !caller_membership.role.allows(Permission::ManageProject) {
            return Err(DomainError::PermissionDenied(
                "insufficient permissions to create projects".to_string(),
            ));
        }

        project_repo
            .create(org_id, slug, name)
            .await
            .map_err(DomainError::from)
    }

    /// Get a project by ID. Caller must be a member of the parent organisation.
    pub async fn get(
        &self,
        project_id: ProjectId,
        caller_id: UserId,
    ) -> Result<Project, DomainError> {
        let conn = self.db.connection();
        let project_repo = ProjectRepository::new(conn);
        let membership_repo = MembershipRepository::new(conn);

        // Get the project
        let project = project_repo
            .find_by_id(project_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| DomainError::NotFound(format!("project {project_id:?}")))?;

        // Check caller is a member of the parent organisation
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

        Ok(project)
    }

    /// List all projects in an organisation. Caller must be a member.
    pub async fn list_by_organisation(
        &self,
        org_id: OrganisationId,
        caller_id: UserId,
    ) -> Result<Vec<Project>, DomainError> {
        let conn = self.db.connection();
        let project_repo = ProjectRepository::new(conn);
        let membership_repo = MembershipRepository::new(conn);

        // Check caller is a member
        let caller_membership = membership_repo
            .find_by_org_and_user(org_id, caller_id)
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

        project_repo
            .list_by_organisation(org_id)
            .await
            .map_err(DomainError::from)
    }

    /// Update a project. Caller must have ManageProject permission.
    pub async fn update(
        &self,
        project_id: ProjectId,
        slug: &str,
        name: &str,
        caller_id: UserId,
    ) -> Result<Project, DomainError> {
        let conn = self.db.connection();
        let project_repo = ProjectRepository::new(conn);
        let membership_repo = MembershipRepository::new(conn);

        // Validate inputs
        if slug.is_empty() || slug.len() > 255 {
            return Err(DomainError::InvalidOperation(
                "slug must be between 1 and 255 characters".to_string(),
            ));
        }
        if name.is_empty() || name.len() > 255 {
            return Err(DomainError::InvalidOperation(
                "name must be between 1 and 255 characters".to_string(),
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
                "insufficient permissions to manage projects".to_string(),
            ));
        }

        project_repo
            .update(project_id, slug, name)
            .await
            .map_err(DomainError::from)
    }

    /// Delete a project. Caller must have ManageProject permission.
    pub async fn delete(
        &self,
        project_id: ProjectId,
        caller_id: UserId,
    ) -> Result<(), DomainError> {
        let conn = self.db.connection();
        let project_repo = ProjectRepository::new(conn);
        let membership_repo = MembershipRepository::new(conn);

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
                "insufficient permissions to manage projects".to_string(),
            ));
        }

        project_repo
            .delete(project_id)
            .await
            .map_err(DomainError::from)
    }

    /// List all projects the user has access to.
    pub async fn list_for_user(
        &self,
        caller_id: UserId,
    ) -> Result<Vec<Project>, DomainError> {
        let conn = self.db.connection();
        let project_repo = ProjectRepository::new(conn);

        project_repo
            .list_by_user(caller_id)
            .await
            .map_err(DomainError::from)
    }

    /// Get or create a default project for the user.
    ///
    /// If the user has no projects, creates a default organisation and project.
    pub async fn get_or_create_default(
        &self,
        caller_id: UserId,
    ) -> Result<Project, DomainError> {
        let conn = self.db.connection();
        let project_repo = ProjectRepository::new(conn);

        // Try to find an existing project for the user
        let projects = project_repo
            .list_by_user(caller_id)
            .await
            .map_err(DomainError::from)?;

        if let Some(project) = projects.into_iter().next() {
            return Ok(project);
        }

        // No projects found - create a default organisation and project
        let org_repo = OrganisationRepository::new(conn);
        let membership_repo = MembershipRepository::new(conn);

        let slug = format!("default-{}", caller_id.as_uuid().as_simple());
        let org = org_repo
            .create(&slug, "Default Organisation")
            .await
            .map_err(DomainError::from)?;

        // Add the caller as Owner
        membership_repo
            .create(org.id, caller_id, MembershipRole::Owner)
            .await
            .map_err(DomainError::from)?;

        let project = project_repo
            .create(org.id, "default", "Default Project")
            .await
            .map_err(DomainError::from)?;

        Ok(project)
    }
}
