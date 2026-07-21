//! Membership service with permission checks.

use sourcelab_database::{Database, MembershipRepository};
use sourcelab_domain::{
    DomainError, Membership, MembershipId, MembershipRole, OrganisationId, Permission, UserId,
};

/// Service for membership operations with permission checks.
pub struct MembershipService<'a> {
    db: &'a Database,
}

impl<'a> MembershipService<'a> {
    /// Create a new MembershipService.
    pub fn new(db: &'a Database) -> Self {
        Self { db }
    }

    /// List all members of an organisation. Caller must be a member.
    pub async fn list_by_organisation(
        &self,
        org_id: OrganisationId,
        caller_id: UserId,
    ) -> Result<Vec<Membership>, DomainError> {
        let conn = self.db.connection();
        let membership_repo = MembershipRepository::new(conn);

        // Check caller is a member
        let caller_membership = membership_repo
            .find_by_org_and_user(org_id, caller_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| {
                DomainError::PermissionDenied("not a member of this organisation".to_string())
            })?;

        // Any member can list other members (for collaboration)
        if !caller_membership.role.allows(Permission::ViewRepository) {
            return Err(DomainError::PermissionDenied(
                "insufficient permissions".to_string(),
            ));
        }

        membership_repo
            .list_by_organisation(org_id)
            .await
            .map_err(DomainError::from)
    }

    /// Add a new member to an organisation. Caller must have ManageMemberships permission.
    pub async fn add(
        &self,
        org_id: OrganisationId,
        user_id: UserId,
        role: MembershipRole,
        caller_id: UserId,
    ) -> Result<Membership, DomainError> {
        let conn = self.db.connection();
        let membership_repo = MembershipRepository::new(conn);

        // Validate role
        if role == MembershipRole::Owner {
            return Err(DomainError::InvalidOperation(
                "cannot add a member with Owner role via this endpoint".to_string(),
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

        if !caller_membership.role.allows(Permission::ManageMemberships) {
            return Err(DomainError::PermissionDenied(
                "insufficient permissions to manage memberships".to_string(),
            ));
        }

        // Check if user is already a member
        if membership_repo
            .find_by_org_and_user(org_id, user_id)
            .await
            .map_err(DomainError::from)?
            .is_some()
        {
            return Err(DomainError::InvalidOperation(
                "user is already a member of this organisation".to_string(),
            ));
        }

        membership_repo
            .create(org_id, user_id, role)
            .await
            .map_err(DomainError::from)
    }

    /// Update a member's role. Caller must have ManageMemberships permission.
    pub async fn update_role(
        &self,
        membership_id: MembershipId,
        new_role: MembershipRole,
        caller_id: UserId,
    ) -> Result<Membership, DomainError> {
        let conn = self.db.connection();
        let membership_repo = MembershipRepository::new(conn);

        // Validate role
        if new_role == MembershipRole::Owner {
            return Err(DomainError::InvalidOperation(
                "cannot set Owner role via this endpoint".to_string(),
            ));
        }

        // Get the membership being updated
        let target_membership = membership_repo
            .find_by_id(membership_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| DomainError::NotFound(format!("membership {membership_id:?}")))?;

        // Check caller permission
        let caller_membership = membership_repo
            .find_by_org_and_user(target_membership.organisation_id, caller_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| {
                DomainError::PermissionDenied("not a member of this organisation".to_string())
            })?;

        if !caller_membership.role.allows(Permission::ManageMemberships) {
            return Err(DomainError::PermissionDenied(
                "insufficient permissions to manage memberships".to_string(),
            ));
        }

        // Prevent demoting the last Owner
        if target_membership.role == MembershipRole::Owner {
            let all_members = membership_repo
                .list_by_organisation(target_membership.organisation_id)
                .await
                .map_err(DomainError::from)?;

            let owner_count = all_members
                .iter()
                .filter(|m| m.role == MembershipRole::Owner)
                .count();

            if owner_count <= 1 {
                return Err(DomainError::InvalidOperation(
                    "cannot demote the last owner of an organisation".to_string(),
                ));
            }
        }

        membership_repo
            .update_role(membership_id, new_role)
            .await
            .map_err(DomainError::from)
    }

    /// Remove a member from an organisation. Caller must have ManageMemberships permission.
    pub async fn remove(
        &self,
        membership_id: MembershipId,
        caller_id: UserId,
    ) -> Result<(), DomainError> {
        let conn = self.db.connection();
        let membership_repo = MembershipRepository::new(conn);

        // Get the membership being removed
        let target_membership = membership_repo
            .find_by_id(membership_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| DomainError::NotFound(format!("membership {membership_id:?}")))?;

        // Check caller permission
        let caller_membership = membership_repo
            .find_by_org_and_user(target_membership.organisation_id, caller_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| {
                DomainError::PermissionDenied("not a member of this organisation".to_string())
            })?;

        if !caller_membership.role.allows(Permission::ManageMemberships) {
            return Err(DomainError::PermissionDenied(
                "insufficient permissions to manage memberships".to_string(),
            ));
        }

        // Cannot remove the last Owner
        if target_membership.role == MembershipRole::Owner {
            let all_members = membership_repo
                .list_by_organisation(target_membership.organisation_id)
                .await
                .map_err(DomainError::from)?;

            let owner_count = all_members
                .iter()
                .filter(|m| m.role == MembershipRole::Owner)
                .count();

            if owner_count <= 1 {
                return Err(DomainError::InvalidOperation(
                    "cannot remove the last owner of an organisation".to_string(),
                ));
            }
        }

        membership_repo
            .delete(membership_id)
            .await
            .map_err(DomainError::from)
    }
}
