//! Organisation service with permission checks.

use sourcelab_database::{Database, OrganisationRepository, MembershipRepository};
use sourcelab_domain::{
    DomainError, Organisation, OrganisationId, UserId, MembershipRole, Permission,
};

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
                DomainError::InvalidOperation("not a member of this organisation".to_string())
            })?;

        // Check permission (any role >= Guest can view)
        if !membership.role.allows(Permission::ViewRepository) {
            return Err(DomainError::InvalidOperation(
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
                DomainError::InvalidOperation("not a member of this organisation".to_string())
            })?;

        if !membership.role.allows(Permission::ManageOrganisation) {
            return Err(DomainError::InvalidOperation(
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
                DomainError::InvalidOperation("not a member of this organisation".to_string())
            })?;

        if !membership.role.allows(Permission::ManageOrganisation) {
            return Err(DomainError::InvalidOperation(
                "insufficient permissions to delete organisation".to_string(),
            ));
        }

        org_repo
            .delete(org_id)
            .await
            .map_err(DomainError::from)
    }
}
