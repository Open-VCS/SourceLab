//! Auth repository adapters for database layer.
//!
//! Implements the auth crate's repository traits using SeaORM repositories.

use async_trait::async_trait;
use chrono::{DateTime, Utc};
use sourcelab_auth::identity::{SessionInfo, SessionRepository, UserProfile, UserRepository};
use uuid::Uuid;

use crate::error::DbError;
use crate::repositories::{SessionRepository as DbSessionRepository, UserRepository as DbUserRepository};

/// Auth user repository adapter.
pub struct AuthUserRepository<'a> {
    inner: DbUserRepository<'a>,
}

impl<'a> AuthUserRepository<'a> {
    /// Create a new auth user repository adapter.
    pub fn new(inner: DbUserRepository<'a>) -> Self {
        Self { inner }
    }
}

#[async_trait]
impl UserRepository for AuthUserRepository<'_> {
    async fn find_by_email(&self, email: &str) -> sourcelab_auth::Result<Option<UserProfile>> {
        let user = self.inner.find_by_email(email).await.map_err(|e| match e {
            DbError::NotFound(_) => sourcelab_auth::AuthError::UserNotFound,
            e => sourcelab_auth::AuthError::Internal(e.to_string()),
        })?;

        Ok(user.map(|u| UserProfile {
            id: *u.id.as_uuid(),
            username: u.username,
            email: u.email,
            created_at: u.created_at,
        }))
    }

    async fn find_by_id(&self, id: Uuid) -> sourcelab_auth::Result<Option<UserProfile>> {
        let user_id = sourcelab_domain::UserId::from_uuid(id);
        let user = self.inner.find_by_id(user_id).await.map_err(|e| match e {
            DbError::NotFound(_) => sourcelab_auth::AuthError::UserNotFound,
            e => sourcelab_auth::AuthError::Internal(e.to_string()),
        })?;

        Ok(user.map(|u| UserProfile {
            id: *u.id.as_uuid(),
            username: u.username,
            email: u.email,
            created_at: u.created_at,
        }))
    }

    async fn create(
        &self,
        username: &str,
        email: &str,
        password_hash: &str,
    ) -> sourcelab_auth::Result<UserProfile> {
        let user = self
            .inner
            .create(username, email, password_hash)
            .await
            .map_err(|e| sourcelab_auth::AuthError::Internal(e.to_string()))?;

        Ok(UserProfile {
            id: *user.id.as_uuid(),
            username: user.username,
            email: user.email,
            created_at: user.created_at,
        })
    }

    async fn email_exists(&self, email: &str) -> sourcelab_auth::Result<bool> {
        let user = self.inner.find_by_email(email).await.map_err(|e| match e {
            DbError::NotFound(_) => sourcelab_auth::AuthError::UserNotFound,
            e => sourcelab_auth::AuthError::Internal(e.to_string()),
        })?;

        Ok(user.is_some())
    }

    async fn username_exists(&self, username: &str) -> sourcelab_auth::Result<bool> {
        let user = self
            .inner
            .find_by_username(username)
            .await
            .map_err(|e| match e {
                DbError::NotFound(_) => sourcelab_auth::AuthError::UserNotFound,
                e => sourcelab_auth::AuthError::Internal(e.to_string()),
            })?;

        Ok(user.is_some())
    }

    async fn get_password_hash_by_email(&self, email: &str) -> sourcelab_auth::Result<Option<String>> {
        self.inner
            .get_password_hash_by_email(email)
            .await
            .map_err(|e| sourcelab_auth::AuthError::Internal(e.to_string()))
    }
}

/// Auth session repository adapter.
pub struct AuthSessionRepository<'a> {
    inner: DbSessionRepository<'a>,
}

impl<'a> AuthSessionRepository<'a> {
    /// Create a new auth session repository adapter.
    pub fn new(inner: DbSessionRepository<'a>) -> Self {
        Self { inner }
    }
}

#[async_trait]
impl SessionRepository for AuthSessionRepository<'_> {
    async fn create(
        &self,
        user_id: Uuid,
        session_token: &str,
        csrf_token: &str,
        expires_at: DateTime<Utc>,
    ) -> sourcelab_auth::Result<SessionInfo> {
        let user_id = sourcelab_domain::UserId::from_uuid(user_id);
        let session = self
            .inner
            .create(user_id, session_token, csrf_token, expires_at)
            .await
            .map_err(|e| sourcelab_auth::AuthError::Internal(e.to_string()))?;

        Ok(SessionInfo {
            id: *session.id.as_uuid(),
            user_id: *session.user_id.as_uuid(),
            session_token: session_token.to_string(),
            csrf_token: csrf_token.to_string(),
            created_at: session.created_at,
            expires_at: session.expires_at,
        })
    }

    async fn find_by_token(&self, token: &str) -> sourcelab_auth::Result<Option<SessionInfo>> {
        let session = self
            .inner
            .find_by_token(token)
            .await
            .map_err(|e| match e {
                DbError::NotFound(_) => sourcelab_auth::AuthError::SessionNotFound,
                e => sourcelab_auth::AuthError::Internal(e.to_string()),
            })?;

        Ok(session.map(|s| SessionInfo {
            id: *s.id.as_uuid(),
            user_id: *s.user_id.as_uuid(),
            session_token: token.to_string(),
            csrf_token: String::new(), // We don't store this in the domain model
            created_at: s.created_at,
            expires_at: s.expires_at,
        }))
    }

    async fn update_token(
        &self,
        session_id: Uuid,
        new_token: &str,
        new_csrf_token: &str,
        new_expires_at: DateTime<Utc>,
    ) -> sourcelab_auth::Result<()> {
        let session_id = sourcelab_domain::SessionId::from_uuid(session_id);
        self.inner
            .update_token(session_id, new_token, new_csrf_token, new_expires_at)
            .await
            .map_err(|e| sourcelab_auth::AuthError::Internal(e.to_string()))
    }

    async fn delete(&self, session_id: Uuid) -> sourcelab_auth::Result<()> {
        let session_id = sourcelab_domain::SessionId::from_uuid(session_id);
        self.inner
            .delete(session_id)
            .await
            .map_err(|e| sourcelab_auth::AuthError::Internal(e.to_string()))
    }

    async fn delete_all_for_user(&self, _user_id: Uuid) -> sourcelab_auth::Result<()> {
        // TODO: Implement delete_all_for_user in the session repository
        Ok(())
    }

    async fn delete_expired(&self) -> sourcelab_auth::Result<u64> {
        self.inner
            .delete_expired()
            .await
            .map_err(|e| sourcelab_auth::AuthError::Internal(e.to_string()))
    }
}
