//! Repository adapter for Membership entities.
//!
//! All operations are transactional. SeaORM is kept internal.

use sea_orm::{
    ActiveModelTrait, ColumnTrait, DatabaseConnection, EntityTrait, PaginatorTrait, QueryFilter,
    QueryOrder, Set,
};
use sourcelab_primitives::{MembershipId, OrganisationId, UserId};

use sourcelab_database::entities::membership;
use sourcelab_database::error::{DbError, Result};
use crate::mapping::membership as membership_map;
use crate::types::{Membership, MembershipRole};

/// Repository for Membership CRUD operations.
pub struct MembershipRepository<'a> {
    db: &'a DatabaseConnection,
}

impl<'a> MembershipRepository<'a> {
    /// Create a new MembershipRepository with the given database connection.
    pub fn new(db: &'a DatabaseConnection) -> Self {
        Self { db }
    }

    /// Insert a new membership. Returns the created membership.
    pub async fn create(
        &self,
        organisation_id: OrganisationId,
        user_id: UserId,
        role: MembershipRole,
    ) -> Result<Membership> {
        let id = MembershipId::new();
        let active = membership_map::new_active_model(id, organisation_id, user_id, role);
        let model = active.insert(self.db).await.map_err(DbError::from)?;
        membership_map::model_to_domain(&model).map_err(DbError::Internal)
    }

    /// Find a membership by ID.
    pub async fn find_by_id(&self, id: MembershipId) -> Result<Option<Membership>> {
        let model = membership::Entity::find_by_id(id.as_uuid().to_string())
            .one(self.db)
            .await
            .map_err(DbError::from)?;
        match model {
            Some(m) => Ok(Some(
                membership_map::model_to_domain(&m).map_err(DbError::Internal)?,
            )),
            None => Ok(None),
        }
    }

    /// Find membership by organisation and user.
    pub async fn find_by_org_and_user(
        &self,
        organisation_id: OrganisationId,
        user_id: UserId,
    ) -> Result<Option<Membership>> {
        let model = membership::Entity::find()
            .filter(membership::Column::OrganisationId.eq(organisation_id.as_uuid().to_string()))
            .filter(membership::Column::UserId.eq(user_id.as_uuid().to_string()))
            .one(self.db)
            .await
            .map_err(DbError::from)?;
        match model {
            Some(m) => Ok(Some(
                membership_map::model_to_domain(&m).map_err(DbError::Internal)?,
            )),
            None => Ok(None),
        }
    }

    /// List all memberships for an organisation, ordered by role.
    pub async fn list_by_organisation(
        &self,
        organisation_id: OrganisationId,
    ) -> Result<Vec<Membership>> {
        let models = membership::Entity::find()
            .filter(membership::Column::OrganisationId.eq(organisation_id.as_uuid().to_string()))
            .order_by_asc(membership::Column::Role)
            .all(self.db)
            .await
            .map_err(DbError::from)?;
        models
            .iter()
            .map(|m| membership_map::model_to_domain(m).map_err(DbError::Internal))
            .collect()
    }

    /// List all memberships for a user, ordered by creation date.
    pub async fn list_by_user(&self, user_id: UserId) -> Result<Vec<Membership>> {
        let models = membership::Entity::find()
            .filter(membership::Column::UserId.eq(user_id.as_uuid().to_string()))
            .order_by_asc(membership::Column::CreatedAt)
            .all(self.db)
            .await
            .map_err(DbError::from)?;
        models
            .iter()
            .map(|m| membership_map::model_to_domain(m).map_err(DbError::Internal))
            .collect()
    }

    /// Update a membership's role.
    pub async fn update_role(&self, id: MembershipId, role: MembershipRole) -> Result<Membership> {
        let model = membership::Entity::find_by_id(id.as_uuid().to_string())
            .one(self.db)
            .await
            .map_err(DbError::from)?
            .ok_or_else(|| DbError::NotFound(format!("membership {id:?}")))?;

        let mut active: membership::ActiveModel = model.into();
        active.role = Set(membership_map::role_to_string(role));
        let updated = active.update(self.db).await.map_err(DbError::from)?;
        membership_map::model_to_domain(&updated).map_err(DbError::Internal)
    }

    /// Delete a membership by ID.
    pub async fn delete(&self, id: MembershipId) -> Result<()> {
        let result = membership::Entity::delete_by_id(id.as_uuid().to_string())
            .exec(self.db)
            .await
            .map_err(DbError::from)?;
        if result.rows_affected == 0 {
            return Err(DbError::NotFound(format!("membership {id:?}")));
        }
        Ok(())
    }

    /// Count memberships for an organisation.
    pub async fn count_by_organisation(&self, organisation_id: OrganisationId) -> Result<u64> {
        let count = membership::Entity::find()
            .filter(membership::Column::OrganisationId.eq(organisation_id.as_uuid().to_string()))
            .count(self.db)
            .await
            .map_err(DbError::from)?;
        Ok(count)
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use sourcelab_database::{Database, DatabaseConfig};
    use sea_orm::Set;

    async fn create_test_db() -> Database {
        let config = DatabaseConfig {
            url: "sqlite::memory:".to_string(),
            max_connections: 1,
            min_connections: 1,
            ..Default::default()
        };
        let db = Database::new(config).await.unwrap();
        db.apply_sqlite_pragmas().await.unwrap();
        sourcelab_migration::run_migrations(db.connection()).await.unwrap();
        db
    }
    use std::sync::atomic::{AtomicU64, Ordering};
    static COUNTER: AtomicU64 = AtomicU64::new(1);

    async fn unique_slug() -> String {
        let n = COUNTER.fetch_add(1, Ordering::Relaxed);
        format!("test-org-{n}")
    }
    async fn unique_username() -> String {
        let n = COUNTER.fetch_add(1, Ordering::Relaxed);
        format!("member{n}")
    }

    async fn unique_email() -> String {
        let n = COUNTER.fetch_add(1, Ordering::Relaxed);
        format!("member{n}@test.com")
    }

    async fn seed_org(db: &Database) -> OrganisationId {
        let repo = sourcelab_database::OrganisationRepository::new(db.connection());
        let slug = unique_slug().await;
        repo.create(&slug, "Test Org").await.unwrap().id
    }

    async fn seed_user(db: &Database) -> UserId {
        let user_id = UserId::new();
        let now = chrono::Utc::now();
        sourcelab_database::entities::user::ActiveModel {
            id: Set(user_id.as_uuid().to_string()),
            username: Set(unique_username().await),
            email: Set(unique_email().await),
            password_hash: Set("hash".to_string()),
            created_at: Set(now),
        }.insert(db.connection()).await.unwrap();
        user_id
    }

    #[tokio::test]
    async fn test_create_membership() {
        let db = create_test_db().await;
        let org_id = seed_org(&db).await;
        let user_id = seed_user(&db).await;
        let repo = MembershipRepository::new(db.connection());
        let membership = repo.create(org_id, user_id, MembershipRole::Owner).await.unwrap();
        assert_eq!(membership.organisation_id, org_id);
        assert_eq!(membership.user_id, user_id);
        assert_eq!(membership.role, MembershipRole::Owner);
    }

    #[tokio::test]
    async fn test_find_by_id() {
        let db = create_test_db().await;
        let org_id = seed_org(&db).await;
        let user_id = seed_user(&db).await;
        let repo = MembershipRepository::new(db.connection());
        let m = repo.create(org_id, user_id, MembershipRole::Developer).await.unwrap();
        let found = repo.find_by_id(m.id).await.unwrap().unwrap();
        assert_eq!(found.id, m.id);
    }

    #[tokio::test]
    async fn test_find_by_id_not_found() {
        let db = create_test_db().await;
        let repo = MembershipRepository::new(db.connection());
        let result = repo.find_by_id(MembershipId::new()).await.unwrap();
        assert!(result.is_none());
    }

    #[tokio::test]
    async fn test_find_by_org_and_user() {
        let db = create_test_db().await;
        let org_id = seed_org(&db).await;
        let user_id = seed_user(&db).await;
        let repo = MembershipRepository::new(db.connection());
        repo.create(org_id, user_id, MembershipRole::Reporter).await.unwrap();
        let found = repo.find_by_org_and_user(org_id, user_id).await.unwrap().unwrap();
        assert_eq!(found.role, MembershipRole::Reporter);
    }

    #[tokio::test]
    async fn test_find_by_org_and_user_not_found() {
        let db = create_test_db().await;
        let repo = MembershipRepository::new(db.connection());
        let result = repo.find_by_org_and_user(OrganisationId::new(), UserId::new()).await.unwrap();
        assert!(result.is_none());
    }

    #[tokio::test]
    async fn test_list_by_organisation() {
        let db = create_test_db().await;
        let org_id = seed_org(&db).await;
        let user_a = seed_user(&db).await;
        let user_b = seed_user(&db).await;
        let repo = MembershipRepository::new(db.connection());
        repo.create(org_id, user_a, MembershipRole::Owner).await.unwrap();
        repo.create(org_id, user_b, MembershipRole::Developer).await.unwrap();
        let list = repo.list_by_organisation(org_id).await.unwrap();
        assert_eq!(list.len(), 2);
    }

    #[tokio::test]
    async fn test_list_by_user() {
        let db = create_test_db().await;
        let org_a = seed_org(&db).await;
        let org_b = seed_org(&db).await;
        let user_id = seed_user(&db).await;
        let repo = MembershipRepository::new(db.connection());
        repo.create(org_a, user_id, MembershipRole::Developer).await.unwrap();
        repo.create(org_b, user_id, MembershipRole::Reporter).await.unwrap();
        let list = repo.list_by_user(user_id).await.unwrap();
        assert_eq!(list.len(), 2);
    }

    #[tokio::test]
    async fn test_update_role() {
        let db = create_test_db().await;
        let org_id = seed_org(&db).await;
        let user_id = seed_user(&db).await;
        let repo = MembershipRepository::new(db.connection());
        let m = repo.create(org_id, user_id, MembershipRole::Reporter).await.unwrap();
        let updated = repo.update_role(m.id, MembershipRole::Owner).await.unwrap();
        assert_eq!(updated.role, MembershipRole::Owner);
    }

    #[tokio::test]
    async fn test_update_role_not_found() {
        let db = create_test_db().await;
        let repo = MembershipRepository::new(db.connection());
        let result = repo.update_role(MembershipId::new(), MembershipRole::Developer).await;
        assert!(result.is_err());
    }

    #[tokio::test]
    async fn test_delete_membership() {
        let db = create_test_db().await;
        let org_id = seed_org(&db).await;
        let user_id = seed_user(&db).await;
        let repo = MembershipRepository::new(db.connection());
        let m = repo.create(org_id, user_id, MembershipRole::Reporter).await.unwrap();
        repo.delete(m.id).await.unwrap();
        let found = repo.find_by_id(m.id).await.unwrap();
        assert!(found.is_none());
    }

    #[tokio::test]
    async fn test_delete_membership_not_found() {
        let db = create_test_db().await;
        let repo = MembershipRepository::new(db.connection());
        let result = repo.delete(MembershipId::new()).await;
        assert!(result.is_err());
    }

    #[tokio::test]
    async fn test_count_by_organisation() {
        let db = create_test_db().await;
        let org_id = seed_org(&db).await;
        let user_id = seed_user(&db).await;
        let repo = MembershipRepository::new(db.connection());
        assert_eq!(repo.count_by_organisation(org_id).await.unwrap(), 0);
        repo.create(org_id, user_id, MembershipRole::Reporter).await.unwrap();
        assert_eq!(repo.count_by_organisation(org_id).await.unwrap(), 1);
    }
}
