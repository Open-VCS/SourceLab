//! Organisation service with permission checks.

use sourcelab_database::Database;
use sourcelab_primitives::{DomainError, OrganisationId, UserId};

use crate::repo::{MembershipRepository, OrganisationRepository};
use crate::types::{MembershipRole, Organisation, Permission};

/// Service for organisation operations with permission checks.
pub struct OrganisationService<'a> {
    db: &'a Database,
}

impl<'a> OrganisationService<'a> {
    /// Create a new OrganisationService.
    pub fn new(db: &'a Database) -> Self {
        Self { db }
    }

    /// Create a new organisation. The creator becomes the Owner.
    pub async fn create(
        &self,
        slug: &str,
        name: &str,
        creator_id: UserId,
    ) -> Result<Organisation, DomainError> {
        // Validate slug format
        if slug.is_empty() || slug.len() > 255 {
            return Err(DomainError::InvalidOperation(
                "slug must be between 1 and 255 characters".to_string(),
            ));
        }

        // Validate name
        if name.is_empty() || name.len() > 255 {
            return Err(DomainError::InvalidOperation(
                "name must be between 1 and 255 characters".to_string(),
            ));
        }

        let conn = self.db.connection();
        let org_repo = OrganisationRepository::new(conn);
        let membership_repo = MembershipRepository::new(conn);

        // Create the organisation
        let org = org_repo
            .create(slug, name)
            .await
            .map_err(DomainError::from)?;

        // Add the creator as Owner
        membership_repo
            .create(org.id, creator_id, MembershipRole::Owner)
            .await
            .map_err(DomainError::from)?;

        Ok(org)
    }

    /// Get an organisation by ID. Caller must be a member.
    pub async fn get(
        &self,
        org_id: OrganisationId,
        caller_id: UserId,
    ) -> Result<Organisation, DomainError> {
        let conn = self.db.connection();
        let org_repo = OrganisationRepository::new(conn);
        let membership_repo = MembershipRepository::new(conn);

        // Get the organisation
        let org = org_repo
            .find_by_id(org_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| DomainError::NotFound(format!("organisation {org_id:?}")))?;

        // Check caller is a member
        let membership = membership_repo
            .find_by_org_and_user(org_id, caller_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| {
                DomainError::PermissionDenied("not a member of this organisation".to_string())
            })?;

        // Check permission (any role >= Guest can view)
        if !membership.role.allows(Permission::ViewRepository) {
            return Err(DomainError::PermissionDenied(
                "insufficient permissions".to_string(),
            ));
        }

        Ok(org)
    }

    /// List all organisations. Returns only organisations the caller is a member of.
    pub async fn list(&self, caller_id: UserId) -> Result<Vec<Organisation>, DomainError> {
        let conn = self.db.connection();
        let org_repo = OrganisationRepository::new(conn);
        let membership_repo = MembershipRepository::new(conn);

        // Get all organisations
        let all_orgs = org_repo.list().await.map_err(DomainError::from)?;

        // Filter to only those the caller is a member of
        let mut member_orgs = Vec::new();
        for org in all_orgs {
            if let Ok(Some(_)) = membership_repo
                .find_by_org_and_user(org.id, caller_id)
                .await
            {
                member_orgs.push(org);
            }
        }

        Ok(member_orgs)
    }

    /// Update an organisation. Caller must have ManageOrganisation permission.
    pub async fn update(
        &self,
        org_id: OrganisationId,
        slug: &str,
        name: &str,
        caller_id: UserId,
    ) -> Result<Organisation, DomainError> {
        let conn = self.db.connection();
        let org_repo = OrganisationRepository::new(conn);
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
        let membership = membership_repo
            .find_by_org_and_user(org_id, caller_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| {
                DomainError::PermissionDenied("not a member of this organisation".to_string())
            })?;

        if !membership.role.allows(Permission::ManageOrganisation) {
            return Err(DomainError::PermissionDenied(
                "insufficient permissions to manage organisation".to_string(),
            ));
        }

        // Update
        org_repo
            .update(org_id, slug, name)
            .await
            .map_err(DomainError::from)
    }

    /// Delete an organisation. Caller must have ManageOrganisation permission.
    pub async fn delete(
        &self,
        org_id: OrganisationId,
        caller_id: UserId,
    ) -> Result<(), DomainError> {
        let conn = self.db.connection();
        let org_repo = OrganisationRepository::new(conn);
        let membership_repo = MembershipRepository::new(conn);

        // Check caller permission
        let membership = membership_repo
            .find_by_org_and_user(org_id, caller_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| {
                DomainError::PermissionDenied("not a member of this organisation".to_string())
            })?;

        if !membership.role.allows(Permission::ManageOrganisation) {
            return Err(DomainError::PermissionDenied(
                "insufficient permissions to delete organisation".to_string(),
            ));
        }

        org_repo.delete(org_id).await.map_err(DomainError::from)
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use sourcelab_users::UserRepository;
    use sourcelab_primitives::UserId;

    async fn setup_db() -> (Database, UserId) {
        let cfg = sourcelab_database::DatabaseConfig {
            url: "sqlite::memory:".to_string(), max_connections: 1, min_connections: 1, ..Default::default()
        };
        let database = Database::new(cfg).await.unwrap();
        database.apply_sqlite_pragmas().await.unwrap();
        sourcelab_migration::run_migrations(database.connection()).await.unwrap();
        let repo = UserRepository::new(database.connection());
        let user = repo.create("testuser", "test@test.com", "hash").await.unwrap();
        (database, user.id)
    }

    #[tokio::test]
    async fn test_create_and_get() {
        let (db, uid) = setup_db().await;
        let svc = OrganisationService::new(&db);
        let org = svc.create("slug1", "Name1", uid).await.unwrap();
        assert_eq!(org.slug, "slug1");
        let got = svc.get(org.id, uid).await.unwrap();
        assert_eq!(got.id, org.id);
    }

    #[tokio::test]
    async fn test_list() {
        let (db, uid) = setup_db().await;
        let svc = OrganisationService::new(&db);
        svc.create("a", "A", uid).await.unwrap();
        svc.create("b", "B", uid).await.unwrap();
        assert_eq!(svc.list(uid).await.unwrap().len(), 2);
    }

    #[tokio::test]
    async fn test_update_and_delete() {
        let (db, uid) = setup_db().await;
        let svc = OrganisationService::new(&db);
        let org = svc.create("orig", "Original", uid).await.unwrap();
        let upd = svc.update(org.id, "changed", "Changed", uid).await.unwrap();
        assert_eq!(upd.slug, "changed");
        svc.delete(org.id, uid).await.unwrap();
        assert!(svc.get(org.id, uid).await.is_err());
    }

    #[tokio::test]
    async fn test_invalid_slug_rejected() {
        let (db, uid) = setup_db().await;
        let svc = OrganisationService::new(&db);
        assert!(svc.create("", "Name", uid).await.is_err());
    }
}
