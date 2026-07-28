//! Repository adapter for Session entities.
//!
//! All operations are transactional. SeaORM is kept internal.

use sea_orm::{
    ActiveModelTrait, ColumnTrait, DatabaseConnection, EntityTrait, PaginatorTrait, QueryFilter,
    QueryOrder, Set,
};
use sourcelab_primitives::{SessionId, UserId};

use crate::mapping::session as session_map;
use crate::types::Session;
use sourcelab_database::entities::session;
use sourcelab_database::error::{DbError, Result};

/// Repository for Session CRUD operations.
pub struct SessionRepository<'a> {
    db: &'a DatabaseConnection,
}

impl<'a> SessionRepository<'a> {
    /// Create a new SessionRepository with the given database connection.
    pub fn new(db: &'a DatabaseConnection) -> Self {
        Self { db }
    }

    /// Insert a new session. Returns the created session.
    pub async fn create(
        &self,
        user_id: UserId,
        session_token: &str,
        csrf_token: &str,
        expires_at: chrono::DateTime<chrono::Utc>,
    ) -> Result<Session> {
        let id = SessionId::new();
        let active =
            session_map::new_active_model(id, user_id, session_token, csrf_token, expires_at);
        let model = active.insert(self.db).await.map_err(DbError::from)?;
        session_map::model_to_domain(&model).map_err(DbError::Internal)
    }

    /// Find a session by ID.
    pub async fn find_by_id(&self, id: SessionId) -> Result<Option<Session>> {
        let model = session::Entity::find_by_id(id.as_uuid().to_string())
            .one(self.db)
            .await
            .map_err(DbError::from)?;
        match model {
            Some(m) => Ok(Some(
                session_map::model_to_domain(&m).map_err(DbError::Internal)?,
            )),
            None => Ok(None),
        }
    }

    /// Find all non-expired sessions for a user.
    pub async fn find_active_by_user(&self, user_id: UserId) -> Result<Vec<Session>> {
        let now = chrono::Utc::now();
        let models = session::Entity::find()
            .filter(session::Column::UserId.eq(user_id.as_uuid().to_string()))
            .filter(session::Column::ExpiresAt.gt(now))
            .order_by_desc(session::Column::CreatedAt)
            .all(self.db)
            .await
            .map_err(DbError::from)?;
        models
            .iter()
            .map(|m| session_map::model_to_domain(m).map_err(DbError::Internal))
            .collect()
    }
    /// Find a session by token.
    pub async fn find_by_token(&self, token: &str) -> Result<Option<Session>> {
        let model = session::Entity::find()
            .filter(session::Column::SessionToken.eq(token))
            .one(self.db)
            .await
            .map_err(DbError::from)?;
        match model {
            Some(m) => Ok(Some(
                session_map::model_to_domain(&m).map_err(DbError::Internal)?,
            )),
            None => Ok(None),
        }
    }

    /// Find a session by token (async trait version).
    pub async fn find_by_token_async(&self, token: &str) -> Result<Option<Session>> {
        self.find_by_token(token).await
    }

    /// Delete a session by ID.
    pub async fn delete(&self, id: SessionId) -> Result<()> {
        let result = session::Entity::delete_by_id(id.as_uuid().to_string())
            .exec(self.db)
            .await
            .map_err(DbError::from)?;
        if result.rows_affected == 0 {
            return Err(DbError::NotFound(format!("session {id:?}")));
        }
        Ok(())
    }

    /// Update session token and CSRF token.
    pub async fn update_token(
        &self,
        id: SessionId,
        session_token: &str,
        csrf_token: &str,
        expires_at: chrono::DateTime<chrono::Utc>,
    ) -> Result<()> {
        let model = session::Entity::find_by_id(id.as_uuid().to_string())
            .one(self.db)
            .await
            .map_err(DbError::from)?;

        if let Some(model) = model {
            let mut active: session::ActiveModel = model.into();
            active.session_token = Set(session_token.to_string());
            active.csrf_token = Set(csrf_token.to_string());
            active.expires_at = Set(expires_at);
            active.last_rotated_at = Set(chrono::Utc::now());
            active.update(self.db).await.map_err(DbError::from)?;
        }

        Ok(())
    }

    /// Delete all expired sessions.
    pub async fn delete_expired(&self) -> Result<u64> {
        let now = chrono::Utc::now();
        let result = session::Entity::delete_many()
            .filter(session::Column::ExpiresAt.lt(now))
            .exec(self.db)
            .await
            .map_err(DbError::from)?;
        Ok(result.rows_affected)
    }

    /// Count all active (non-expired) sessions.
    pub async fn count_active(&self) -> Result<u64> {
        let now = chrono::Utc::now();
        let count = session::Entity::find()
            .filter(session::Column::ExpiresAt.gt(now))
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

    async fn create_test_user(db: &Database) -> UserId {
        let user_repo = sourcelab_database::repositories::UserRepository::new(db.connection());
        let user = user_repo.create("session_user", "session@test.com", "hash").await.unwrap();
        user.id
    }

    fn make_future_time() -> chrono::DateTime<chrono::Utc> {
        chrono::Utc::now() + chrono::Duration::hours(24)
    }

    fn make_past_time() -> chrono::DateTime<chrono::Utc> {
        chrono::Utc::now() - chrono::Duration::hours(24)
    }

    #[tokio::test]
    async fn test_create_session() {
        let db = create_test_db().await;
        let user_id = create_test_user(&db).await;
        let repo = SessionRepository::new(db.connection());
        let session = repo.create(user_id, "token123", "csrf123", make_future_time()).await.unwrap();
        assert_eq!(session.user_id, user_id);
    }

    #[tokio::test]
    async fn test_find_by_id() {
        let db = create_test_db().await;
        let user_id = create_test_user(&db).await;
        let repo = SessionRepository::new(db.connection());
        let session = repo.create(user_id, "token1", "csrf1", make_future_time()).await.unwrap();
        let found = repo.find_by_id(session.id).await.unwrap().unwrap();
        assert_eq!(found.id, session.id);
    }

    #[tokio::test]
    async fn test_find_by_id_not_found() {
        let db = create_test_db().await;
        let repo = SessionRepository::new(db.connection());
        let result = repo.find_by_id(SessionId::new()).await.unwrap();
        assert!(result.is_none());
    }

    #[tokio::test]
    async fn test_find_by_token() {
        let db = create_test_db().await;
        let user_id = create_test_user(&db).await;
        let repo = SessionRepository::new(db.connection());
        repo.create(user_id, "my_token", "csrf", make_future_time()).await.unwrap();
        let found = repo.find_by_token("my_token").await.unwrap().unwrap();
        assert_eq!(found.user_id, user_id);
    }

    #[tokio::test]
    async fn test_find_by_token_not_found() {
        let db = create_test_db().await;
        let repo = SessionRepository::new(db.connection());
        let result = repo.find_by_token("nonexistent").await.unwrap();
        assert!(result.is_none());
    }

    #[tokio::test]
    async fn test_find_by_token_async() {
        let db = create_test_db().await;
        let user_id = create_test_user(&db).await;
        let repo = SessionRepository::new(db.connection());
        repo.create(user_id, "async_token", "csrf", make_future_time()).await.unwrap();
        let found = repo.find_by_token_async("async_token").await.unwrap().unwrap();
        assert_eq!(found.user_id, user_id);
    }

    #[tokio::test]
    async fn test_find_active_by_user() {
        let db = create_test_db().await;
        let user_id = create_test_user(&db).await;
        let repo = SessionRepository::new(db.connection());
        repo.create(user_id, "s1", "c1", make_future_time()).await.unwrap();
        repo.create(user_id, "s2", "c2", make_future_time()).await.unwrap();
        let active = repo.find_active_by_user(user_id).await.unwrap();
        assert_eq!(active.len(), 2);
    }

    #[tokio::test]
    async fn test_update_token() {
        let db = create_test_db().await;
        let user_id = create_test_user(&db).await;
        let repo = SessionRepository::new(db.connection());
        let session = repo.create(user_id, "old_token", "old_csrf", make_future_time()).await.unwrap();
        repo.update_token(session.id, "new_token", "new_csrf", make_future_time()).await.unwrap();
        let found = repo.find_by_token("new_token").await.unwrap().unwrap();
        assert_eq!(found.id, session.id);
        let old_result = repo.find_by_token("old_token").await.unwrap();
        assert!(old_result.is_none());
    }

    #[tokio::test]
    async fn test_delete_session() {
        let db = create_test_db().await;
        let user_id = create_test_user(&db).await;
        let repo = SessionRepository::new(db.connection());
        let session = repo.create(user_id, "del_token", "csrf", make_future_time()).await.unwrap();
        repo.delete(session.id).await.unwrap();
        let found = repo.find_by_id(session.id).await.unwrap();
        assert!(found.is_none());
    }

    #[tokio::test]
    async fn test_delete_session_not_found() {
        let db = create_test_db().await;
        let repo = SessionRepository::new(db.connection());
        let result = repo.delete(SessionId::new()).await;
        assert!(result.is_err());
    }

    #[tokio::test]
    async fn test_delete_expired() {
        let db = create_test_db().await;
        let user_id = create_test_user(&db).await;
        let repo = SessionRepository::new(db.connection());
        repo.create(user_id, "valid", "csrf", make_future_time()).await.unwrap();
        repo.create(user_id, "expired", "csrf", make_past_time()).await.unwrap();
        let deleted = repo.delete_expired().await.unwrap();
        assert_eq!(deleted, 1);
        let found_valid = repo.find_by_token("valid").await.unwrap();
        assert!(found_valid.is_some());
        let found_expired = repo.find_by_token("expired").await.unwrap();
        assert!(found_expired.is_none());
    }

    #[tokio::test]
    async fn test_count_active() {
        let db = create_test_db().await;
        let user_id = create_test_user(&db).await;
        let repo = SessionRepository::new(db.connection());
        assert_eq!(repo.count_active().await.unwrap(), 0);
        repo.create(user_id, "a1", "c1", make_future_time()).await.unwrap();
        repo.create(user_id, "a2", "c2", make_past_time()).await.unwrap();
        assert_eq!(repo.count_active().await.unwrap(), 1);
    }
}
