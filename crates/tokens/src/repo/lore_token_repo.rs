//! Repository adapter for managed Lore token metadata.

use chrono::{DateTime, Utc};
use sea_orm::{
    ActiveModelTrait, ColumnTrait, DatabaseConnection, EntityTrait, QueryFilter, QueryOrder, Set,
};
use sourcelab_primitives::{LoreTokenId, UserId};

use crate::mapping::lore_token as lore_token_map;
use crate::types::{LoreScopeSet, LoreToken};

use sourcelab_database::entities::lore_token;
use sourcelab_database::error::{DbError, Result};

/// Persists revocable Lore token metadata without retaining raw JWTs.
pub struct LoreTokenRepository<'a> {
    db: &'a DatabaseConnection,
}

impl<'a> LoreTokenRepository<'a> {
    /// Creates a repository over the supplied connection.
    pub fn new(db: &'a DatabaseConnection) -> Self {
        Self { db }
    }

    /// Inserts a token record.
    pub async fn create(
        &self,
        user_id: UserId,
        name: &str,
        jti: &str,
        scopes: LoreScopeSet,
        expires_at: DateTime<Utc>,
    ) -> Result<LoreToken> {
        let active = lore_token_map::new_active_model(
            LoreTokenId::new(),
            user_id,
            name,
            jti,
            scopes,
            expires_at,
        );
        let model = active.insert(self.db).await.map_err(DbError::from)?;
        lore_token_map::model_to_domain(&model).map_err(DbError::Internal)
    }

    /// Lists a user's token metadata, newest first.
    pub async fn list_by_user(&self, user_id: UserId) -> Result<Vec<LoreToken>> {
        let models = lore_token::Entity::find()
            .filter(lore_token::Column::UserId.eq(user_id.as_str()))
            .filter(lore_token::Column::RevokedAt.is_null())
            .order_by_desc(lore_token::Column::CreatedAt)
            .all(self.db)
            .await
            .map_err(DbError::from)?;
        models
            .iter()
            .map(|model| lore_token_map::model_to_domain(model).map_err(DbError::Internal))
            .collect()
    }

    /// Finds an active token record by JWT ID.
    pub async fn find_active_by_jti(
        &self,
        jti: &str,
        now: DateTime<Utc>,
    ) -> Result<Option<LoreToken>> {
        let model = lore_token::Entity::find()
            .filter(lore_token::Column::Jti.eq(jti))
            .filter(lore_token::Column::RevokedAt.is_null())
            .filter(lore_token::Column::ExpiresAt.gt(now))
            .one(self.db)
            .await
            .map_err(DbError::from)?;
        model
            .as_ref()
            .map(|value| lore_token_map::model_to_domain(value).map_err(DbError::Internal))
            .transpose()
    }

    /// Revokes an owned token. Repeated revocations succeed without changing the timestamp.
    pub async fn revoke(&self, id: LoreTokenId, user_id: UserId, now: DateTime<Utc>) -> Result<()> {
        let model = lore_token::Entity::find_by_id(id.as_str())
            .filter(lore_token::Column::UserId.eq(user_id.as_str()))
            .one(self.db)
            .await
            .map_err(DbError::from)?
            .ok_or_else(|| DbError::NotFound(format!("Lore token {id}")))?;
        if model.revoked_at.is_none() {
            let mut active: lore_token::ActiveModel = model.into();
            active.revoked_at = Set(Some(now));
            active.update(self.db).await.map_err(DbError::from)?;
        }
        Ok(())
    }

    /// Records the most recent successful use of an active token.
    pub async fn touch_last_used(&self, jti: &str, now: DateTime<Utc>) -> Result<()> {
        let model = lore_token::Entity::find()
            .filter(lore_token::Column::Jti.eq(jti))
            .filter(lore_token::Column::RevokedAt.is_null())
            .one(self.db)
            .await
            .map_err(DbError::from)?
            .ok_or_else(|| DbError::NotFound("active Lore token".to_string()))?;
        let mut active: lore_token::ActiveModel = model.into();
        active.last_used_at = Set(Some(now));
        active.update(self.db).await.map_err(DbError::from)?;
        Ok(())
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use sourcelab_database::{Database, DatabaseConfig};
    use sourcelab_database::entities::user;
    use sourcelab_primitives::UserId;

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

    async fn seed_user(db: &Database) -> UserId {
        let user_id = UserId::new();
        let now = chrono::Utc::now();
        user::ActiveModel {
            id: Set(user_id.as_uuid().to_string()),
            username: Set("lore_user".to_string()),
            email: Set("lore@test.com".to_string()),
            password_hash: Set("hash".to_string()),
            created_at: Set(now),
        }.insert(db.connection()).await.unwrap();
        user_id
    }

    fn make_scopes() -> LoreScopeSet {
        LoreScopeSet::parse("lore:read lore:write").unwrap()
    }

    fn future_time() -> DateTime<Utc> {
        Utc::now() + chrono::Duration::hours(24)
    }

    fn past_time() -> DateTime<Utc> {
        Utc::now() - chrono::Duration::hours(24)
    }

    #[tokio::test]
    async fn test_create_lore_token() {
        let db = create_test_db().await;
        let user_id = seed_user(&db).await;
        let repo = LoreTokenRepository::new(db.connection());
        let token = repo.create(user_id, "dev-token", "jti-123", make_scopes(), future_time()).await.unwrap();
        assert_eq!(token.name, "dev-token");
        assert_eq!(token.user_id, user_id);
        assert_eq!(token.jti, "jti-123");
        assert!(token.revoked_at.is_none());
    }

    #[tokio::test]
    async fn test_list_by_user() {
        let db = create_test_db().await;
        let user_id = seed_user(&db).await;
        let repo = LoreTokenRepository::new(db.connection());
        repo.create(user_id, "token-a", "jti-a", make_scopes(), future_time()).await.unwrap();
        repo.create(user_id, "token-b", "jti-b", make_scopes(), future_time()).await.unwrap();
        let list = repo.list_by_user(user_id).await.unwrap();
        assert_eq!(list.len(), 2);
    }

    #[tokio::test]
    async fn test_list_by_user_empty() {
        let db = create_test_db().await;
        let user_id = seed_user(&db).await;
        let repo = LoreTokenRepository::new(db.connection());
        let list = repo.list_by_user(user_id).await.unwrap();
        assert_eq!(list.len(), 0);
    }

    #[tokio::test]
    async fn test_list_by_user_excludes_revoked() {
        let db = create_test_db().await;
        let user_id = seed_user(&db).await;
        let repo = LoreTokenRepository::new(db.connection());
        repo.create(user_id, "token-a", "jti-a", make_scopes(), future_time()).await.unwrap();
        repo.create(user_id, "token-b", "jti-b", make_scopes(), future_time()).await.unwrap();
        let list_before = repo.list_by_user(user_id).await.unwrap();
        assert_eq!(list_before.len(), 2, "both tokens visible before revoke");

        // Revoke token-a
        let token_a = list_before.into_iter().find(|t| t.jti == "jti-a").unwrap();
        repo.revoke(token_a.id, user_id, Utc::now()).await.unwrap();

        let list_after = repo.list_by_user(user_id).await.unwrap();
        assert_eq!(list_after.len(), 1, "revoked token excluded");
        assert_eq!(list_after[0].jti, "jti-b", "only non-revoked token remains");
    }
    #[tokio::test]
    async fn test_find_active_by_jti() {
        let db = create_test_db().await;
        let user_id = seed_user(&db).await;
        let repo = LoreTokenRepository::new(db.connection());
        repo.create(user_id, "active", "jti-active", make_scopes(), future_time()).await.unwrap();
        let found = repo.find_active_by_jti("jti-active", Utc::now()).await.unwrap().unwrap();
        assert_eq!(found.name, "active");
    }

    #[tokio::test]
    async fn test_find_active_by_jti_not_found() {
        let db = create_test_db().await;
        let repo = LoreTokenRepository::new(db.connection());
        let result = repo.find_active_by_jti("nonexistent", Utc::now()).await.unwrap();
        assert!(result.is_none());
    }

    #[tokio::test]
    async fn test_find_active_by_jti_expired() {
        let db = create_test_db().await;
        let user_id = seed_user(&db).await;
        let repo = LoreTokenRepository::new(db.connection());
        repo.create(user_id, "expired", "jti-expired", make_scopes(), past_time()).await.unwrap();
        let result = repo.find_active_by_jti("jti-expired", Utc::now()).await.unwrap();
        assert!(result.is_none());
    }

    #[tokio::test]
    async fn test_revoke_token() {
        let db = create_test_db().await;
        let user_id = seed_user(&db).await;
        let repo = LoreTokenRepository::new(db.connection());
        let token = repo.create(user_id, "revocable", "jti-revoke", make_scopes(), future_time()).await.unwrap();
        repo.revoke(token.id, user_id, Utc::now()).await.unwrap();
        let found = repo.find_active_by_jti("jti-revoke", Utc::now()).await.unwrap();
        assert!(found.is_none());
    }

    #[tokio::test]
    async fn test_revoke_token_not_found() {
        let db = create_test_db().await;
        let user_id = seed_user(&db).await;
        let repo = LoreTokenRepository::new(db.connection());
        let result = repo.revoke(LoreTokenId::new(), user_id, Utc::now()).await;
        assert!(result.is_err());
    }

    #[tokio::test]
    async fn test_touch_last_used() {
        let db = create_test_db().await;
        let user_id = seed_user(&db).await;
        let repo = LoreTokenRepository::new(db.connection());
        repo.create(user_id, "touchable", "jti-touch", make_scopes(), future_time()).await.unwrap();
        repo.touch_last_used("jti-touch", Utc::now()).await.unwrap();
        // Just verify it doesn't error
    }

    #[tokio::test]
    async fn test_touch_last_used_not_found() {
        let db = create_test_db().await;
        let repo = LoreTokenRepository::new(db.connection());
        let result = repo.touch_last_used("nonexistent", Utc::now()).await;
        assert!(result.is_err());
    }

    #[tokio::test]
    async fn test_revoke_idempotent() {
        let db = create_test_db().await;
        let user_id = seed_user(&db).await;
        let repo = LoreTokenRepository::new(db.connection());
        let token = repo.create(user_id, "idempotent", "jti-ido", make_scopes(), future_time()).await.unwrap();
        repo.revoke(token.id, user_id, Utc::now()).await.unwrap();
        // Second revoke should succeed (idempotent)
        repo.revoke(token.id, user_id, Utc::now()).await.unwrap();
    }
}
