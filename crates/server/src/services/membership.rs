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

#[cfg(test)]
mod tests {
    use super::*;
    use sourcelab_database::OrganisationRepository;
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
        let user = repo.create("memuser", "mem@test.com", "hash").await.unwrap();
        let org_repo = OrganisationRepository::new(database.connection());
        let org = org_repo.create("mem-org", "Membership Org").await.unwrap();
        let membership_repo = MembershipRepository::new(database.connection());
        membership_repo.create(org.id, user.id, MembershipRole::Owner).await.unwrap();
        (database, user.id, org.id)
    }

    #[tokio::test]
    async fn test_list_members() {
        let (db, uid, oid) = setup_db().await;
        let svc = MembershipService::new(&db);
        let members = svc.list_by_organisation(oid, uid).await.unwrap();
        assert_eq!(members.len(), 1);
    }

    #[tokio::test]
    async fn test_add_member() {
        let (db, uid, oid) = setup_db().await;
        let repo = UserRepository::new(db.connection());
        let new_user = repo.create("newguy", "new@test.com", "hash").await.unwrap();
        let svc = MembershipService::new(&db);
        let m = svc.add(oid, new_user.id, MembershipRole::Developer, uid).await.unwrap();
        assert_eq!(m.role, MembershipRole::Developer);
    }

    #[tokio::test]
    async fn test_add_owner_rejected() {
        let (db, uid, oid) = setup_db().await;
        let repo = UserRepository::new(db.connection());
        let u2 = repo.create("u2", "u2@test.com", "hash").await.unwrap();
        let svc = MembershipService::new(&db);
        assert!(svc.add(oid, u2.id, MembershipRole::Owner, uid).await.is_err());
    }

    #[tokio::test]
    async fn test_update_role() {
        let (db, uid, oid) = setup_db().await;
        let repo = UserRepository::new(db.connection());
        let u2 = repo.create("u2", "u2@test.com", "hash").await.unwrap();
        let svc = MembershipService::new(&db);
        let m = svc.add(oid, u2.id, MembershipRole::Developer, uid).await.unwrap();
        let upd = svc.update_role(m.id, MembershipRole::Maintainer, uid).await.unwrap();
        assert_eq!(upd.role, MembershipRole::Maintainer);
    }

    #[tokio::test]
    async fn test_remove_member() {
        let (db, uid, oid) = setup_db().await;
        let repo = UserRepository::new(db.connection());
        let u2 = repo.create("u2", "u2@test.com", "hash").await.unwrap();
        let svc = MembershipService::new(&db);
        let m = svc.add(oid, u2.id, MembershipRole::Developer, uid).await.unwrap();
        svc.remove(m.id, uid).await.unwrap();
        assert_eq!(svc.list_by_organisation(oid, uid).await.unwrap().len(), 1);
    }

    #[tokio::test]
    async fn test_cannot_demote_last_owner() {
        let (db, uid, oid) = setup_db().await;
        let memberships = MembershipRepository::new(db.connection());
        let m = memberships.find_by_org_and_user(oid, uid).await.unwrap().unwrap();
        let svc = MembershipService::new(&db);
        assert!(svc.update_role(m.id, MembershipRole::Developer, uid).await.is_err());
    }

    #[tokio::test]
    async fn test_remove_non_existent_membership() {
        let (db, uid, _oid) = setup_db().await;
        let svc = MembershipService::new(&db);
        let fake_id = MembershipId::from_uuid(uuid::Uuid::parse_str("00000000-0000-0000-0000-000000009999").unwrap());
        let result = svc.remove(fake_id, uid).await;
        assert!(result.is_err());
    }

    #[tokio::test]
    async fn test_update_non_existent_membership() {
        let (db, uid, _oid) = setup_db().await;
        let svc = MembershipService::new(&db);
        let fake_id = MembershipId::from_uuid(uuid::Uuid::parse_str("00000000-0000-0000-0000-000000009999").unwrap());
        let result = svc.update_role(fake_id, MembershipRole::Developer, uid).await;
        assert!(result.is_err());
    }

    #[tokio::test]
    async fn test_add_member_duplicate() {
        let (db, uid, oid) = setup_db().await;
        let svc = MembershipService::new(&db);
        // Trying to add the same user (the owner) again
        let result = svc.add(oid, uid, MembershipRole::Developer, uid).await;
        assert!(result.is_err());
    }

    #[tokio::test]
    async fn test_list_by_organisation_non_member() {
        let (db, _uid, oid) = setup_db().await;
        // Create a second user who is NOT a member
        let repo = sourcelab_users::UserRepository::new(db.connection());
        let u2 = repo.create("outsider", "out@test.com", "hash").await.unwrap();
        let svc = MembershipService::new(&db);
        // non-member should get permission denied
        let result = svc.list_by_organisation(oid, u2.id).await;
        assert!(result.is_err());
    }
}
