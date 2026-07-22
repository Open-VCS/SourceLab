//! Repository adapter for Session entities.
//!
//! All operations are transactional. SeaORM is kept internal.

use sea_orm::{
    ActiveModelTrait, ColumnTrait, DatabaseConnection, EntityTrait, PaginatorTrait, QueryFilter,
    QueryOrder, Set,
};
use sourcelab_domain::{Session, SessionId, UserId};

use crate::entities::session;
use crate::error::{DbError, Result};
use crate::mapping::session as session_map;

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
