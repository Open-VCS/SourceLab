//! Project service with permission checks.

use sourcelab_database::{Database, ProjectRepository};
use sourcelab_domain::{DomainError, Project, ProjectId, UserId};
use sourcelab_organisations::{
    MembershipRepository, MembershipRole, OrganisationId, OrganisationRepository, Permission,
};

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
    pub async fn list_for_user(&self, caller_id: UserId) -> Result<Vec<Project>, DomainError> {
        let conn = self.db.connection();
        let project_repo = ProjectRepository::new(conn);
        let membership_repo = MembershipRepository::new(conn);
        let memberships = membership_repo
            .list_by_user(caller_id)
            .await
            .map_err(DomainError::from)?;
        let mut all_projects = Vec::new();
        for mship in &memberships {
            let projects = project_repo
                .list_by_organisation(mship.organisation_id)
                .await
                .map_err(DomainError::from)?;
            all_projects.extend(projects);
        }
        Ok(all_projects)
    }

    /// Get or create a default project for the user.
    ///
    /// If the user has no projects, creates a default organisation and project.
    pub async fn get_or_create_default(&self, caller_id: UserId) -> Result<Project, DomainError> {
        let conn = self.db.connection();
        let project_repo = ProjectRepository::new(conn);
        let membership_repo = MembershipRepository::new(conn);
        let memberships = membership_repo
            .list_by_user(caller_id)
            .await
            .map_err(DomainError::from)?;

        // Try to find an existing project for the user
        for mship in &memberships {
            let projects = project_repo
                .list_by_organisation(mship.organisation_id)
                .await
                .map_err(DomainError::from)?;
            if let Some(project) = projects.into_iter().next() {
                return Ok(project);
            }
        }

        // No projects found - create a default organisation and project
        let org_repo = OrganisationRepository::new(conn);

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

#[cfg(test)]
mod tests {
    use super::*;
    use sourcelab_organisations::OrganisationRepository;
    use sourcelab_users::UserRepository;
    use sourcelab_domain::UserId;

    async fn setup_db() -> (Database, UserId, OrganisationId) {
        let cfg = sourcelab_database::DatabaseConfig {
            url: "sqlite::memory:".to_string(), max_connections: 1, min_connections: 1, ..Default::default()
        };
        let database = Database::new(cfg).await.unwrap();
        database.apply_sqlite_pragmas().await.unwrap();
        sourcelab_migration::run_migrations(database.connection()).await.unwrap();
        let repo = UserRepository::new(database.connection());
        let user = repo.create("prouser", "pro@test.com", "hash").await.unwrap();
        let org_repo = OrganisationRepository::new(database.connection());
        let org = org_repo.create("proj-org", "Project Org").await.unwrap();
        let mship = sourcelab_organisations::MembershipRepository::new(database.connection());
        mship.create(org.id, user.id, sourcelab_organisations::MembershipRole::Owner).await.unwrap();
        (database, user.id, org.id)
    }

    #[tokio::test]
    async fn test_create_project() {
        let (db, uid, oid) = setup_db().await;
        let svc = ProjectService::new(&db);
        let p = svc.create(oid, "my-proj", "My Project", uid).await.unwrap();
        assert_eq!(p.slug, "my-proj");
    }

    #[tokio::test]
    async fn test_get_project() {
        let (db, uid, oid) = setup_db().await;
        let svc = ProjectService::new(&db);
        let p = svc.create(oid, "gp", "Get Project", uid).await.unwrap();
        let got = svc.get(p.id, uid).await.unwrap();
        assert_eq!(got.id, p.id);
    }

    #[tokio::test]
    async fn test_list_projects() {
        let (db, uid, oid) = setup_db().await;
        let svc = ProjectService::new(&db);
        svc.create(oid, "a", "A", uid).await.unwrap();
        svc.create(oid, "b", "B", uid).await.unwrap();
        assert_eq!(svc.list_by_organisation(oid, uid).await.unwrap().len(), 2);
    }

    #[tokio::test]
    async fn test_update_project() {
        let (db, uid, oid) = setup_db().await;
        let svc = ProjectService::new(&db);
        let p = svc.create(oid, "orig", "Original", uid).await.unwrap();
        let upd = svc.update(p.id, "changed", "Changed", uid).await.unwrap();
        assert_eq!(upd.slug, "changed");
    }

    #[tokio::test]
    async fn test_delete_project() {
        let (db, uid, oid) = setup_db().await;
        let svc = ProjectService::new(&db);
        let p = svc.create(oid, "dp", "Delete Me", uid).await.unwrap();
        svc.delete(p.id, uid).await.unwrap();
        assert!(svc.get(p.id, uid).await.is_err());
    }

    #[tokio::test]
    async fn test_list_for_user() {
        let (db, uid, oid) = setup_db().await;
        let svc = ProjectService::new(&db);
        svc.create(oid, "lu", "List User", uid).await.unwrap();
        let projects = svc.list_for_user(uid).await.unwrap();
        assert_eq!(projects.len(), 1);
    }

    #[tokio::test]
    async fn test_get_or_create_default() {
        let (db, uid, _oid) = setup_db().await;
        let svc = ProjectService::new(&db);
        let p = svc.get_or_create_default(uid).await.unwrap();
        assert_eq!(p.slug, "default");
        // Second call should return same project
        let p2 = svc.get_or_create_default(uid).await.unwrap();
        assert_eq!(p.id, p2.id);
    }

    #[tokio::test]
    async fn test_invalid_slug_rejected() {
        let (db, uid, oid) = setup_db().await;
        let svc = ProjectService::new(&db);
        assert!(svc.create(oid, "", "Empty", uid).await.is_err());
    }

    #[tokio::test]
    async fn test_get_non_existent_project() {
        let (db, uid, _oid) = setup_db().await;
        let svc = ProjectService::new(&db);
        let fake_id = ProjectId::from_uuid(uuid::Uuid::parse_str("00000000-0000-0000-0000-000000009999").unwrap());
        let result = svc.get(fake_id, uid).await;
        assert!(result.is_err());
    }

    #[tokio::test]
    async fn test_update_non_existent_project() {
        let (db, uid, _oid) = setup_db().await;
        let svc = ProjectService::new(&db);
        let fake_id = ProjectId::from_uuid(uuid::Uuid::parse_str("00000000-0000-0000-0000-000000009999").unwrap());
        let result = svc.update(fake_id, "slug", "Name", uid).await;
        assert!(result.is_err());
    }

    #[tokio::test]
    async fn test_delete_non_existent_project() {
        let (db, uid, _oid) = setup_db().await;
        let svc = ProjectService::new(&db);
        let fake_id = ProjectId::from_uuid(uuid::Uuid::parse_str("00000000-0000-0000-0000-000000009999").unwrap());
        let result = svc.delete(fake_id, uid).await;
        assert!(result.is_err());
    }

    #[tokio::test]
    async fn test_list_by_organisation_non_member() {
        let (db, _uid, oid) = setup_db().await;
        let repo = sourcelab_users::UserRepository::new(db.connection());
        let u2 = repo.create("outsider-proj", "out-proj@test.com", "hash").await.unwrap();
        let svc = ProjectService::new(&db);
        let result = svc.list_by_organisation(oid, u2.id).await;
        assert!(result.is_err());
    }
}
