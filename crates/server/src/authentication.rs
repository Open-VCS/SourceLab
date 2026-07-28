
//! Shared authentication helpers for request authorization.
//!
//! Provides session cookie extraction, origin validation, CSRF enforcement,
//! and `AuthService` construction. Used by both auth handlers and the
//! `AppState` authorization seam for all protected endpoints.

use actix_web::HttpRequest;
use sea_orm::{ActiveModelTrait, ActiveValue::Set, ColumnTrait, EntityTrait, QueryFilter};
use sourcelab_auth::cookie::CookieConfig;
use sourcelab_database::entities::{session, user};
use sourcelab_domain::UserId;

use crate::error::AppError;

/// Build `CookieConfig` from the server's public URL.
///
/// The `Secure` flag is disabled only for HTTP localhost/127.0.0.1 dev origins.
pub(crate) fn cookie_config(public_url: &str) -> CookieConfig {
    let parsed = url::Url::parse(public_url).ok();
    let is_insecure_localhost = parsed.as_ref().is_some_and(|u| {
        u.host_str()
            .is_some_and(|h| h == "localhost" || h == "127.0.0.1")
    }) && parsed.as_ref().is_some_and(|u| u.scheme() == "http");

    CookieConfig {
        session_cookie_name: "sourcelab_session".to_string(),
        csrf_cookie_name: "sourcelab_csrf".to_string(),
        domain: None,
        path: "/".to_string(),
        secure: !is_insecure_localhost,
        same_site: actix_web::cookie::SameSite::Strict,
        max_age_days: 30,
    }
}

/// Extract the session token from the named cookie.
pub(crate) fn extract_session_token(req: &HttpRequest, cookie_name: &str) -> Option<String> {
    req.cookie(cookie_name).map(|c| c.value().to_string())
}

/// Validate the Origin header against the allowed origins for unsafe methods.
///
/// Returns `Ok(())` if the method is safe (GET/HEAD/OPTIONS) or if the Origin
/// matches one of the allowed origins exactly.
pub(crate) fn validate_request_origin(
    req: &HttpRequest,
    allowed_origins: &[String],
) -> Result<(), AppError> {
    if !sourcelab_auth::csrf::requires_csrf_protection(req.method()) {
        return Ok(());
    }
    sourcelab_auth::csrf::validate_origin(req, allowed_origins)
        .map_err(|e| sourcelab_domain::DomainError::PermissionDenied(e.to_string()).into())
}

/// Owned user repository adapter that implements `sourcelab_auth::UserRepository`.
struct OwnedUserRepository {
    db: sea_orm::DatabaseConnection,
}

#[async_trait::async_trait]
impl sourcelab_auth::identity::UserRepository for OwnedUserRepository {
    async fn find_by_email(
        &self,
        email: &str,
    ) -> sourcelab_auth::Result<Option<sourcelab_auth::identity::UserProfile>> {
        let model = user::Entity::find()
            .filter(user::Column::Email.eq(email))
            .one(&self.db)
            .await
            .map_err(|e| sourcelab_auth::AuthError::Internal(e.to_string()))?;
        match model {
            Some(u) => {
                let id = uuid::Uuid::parse_str(&u.id)
                    .map_err(|e| sourcelab_auth::AuthError::Internal(e.to_string()))?;
                Ok(Some(sourcelab_auth::identity::UserProfile {
                    id,
                    username: u.username,
                    email: u.email,
                    created_at: u.created_at,
                }))
            }
            None => Ok(None),
        }
    }

    async fn find_by_id(
        &self,
        id: uuid::Uuid,
    ) -> sourcelab_auth::Result<Option<sourcelab_auth::identity::UserProfile>> {
        let model = user::Entity::find_by_id(id.to_string())
            .one(&self.db)
            .await
            .map_err(|e| sourcelab_auth::AuthError::Internal(e.to_string()))?;
        match model {
            Some(u) => {
                let id = uuid::Uuid::parse_str(&u.id)
                    .map_err(|e| sourcelab_auth::AuthError::Internal(e.to_string()))?;
                Ok(Some(sourcelab_auth::identity::UserProfile {
                    id,
                    username: u.username,
                    email: u.email,
                    created_at: u.created_at,
                }))
            }
            None => Ok(None),
        }
    }

    async fn create(
        &self,
        username: &str,
        email: &str,
        password_hash: &str,
    ) -> sourcelab_auth::Result<sourcelab_auth::identity::UserProfile> {
        let id = uuid::Uuid::new_v4();
        let active_model = user::ActiveModel {
            id: Set(id.to_string()),
            username: Set(username.to_string()),
            email: Set(email.to_string()),
            password_hash: Set(password_hash.to_string()),
            created_at: Set(chrono::Utc::now()),
        };
        let model = active_model.insert(&self.db).await
            .map_err(|e| sourcelab_auth::AuthError::Internal(e.to_string()))?;
        Ok(sourcelab_auth::identity::UserProfile {
            id: uuid::Uuid::parse_str(&model.id)
                .map_err(|e| sourcelab_auth::AuthError::Internal(e.to_string()))?,
            username: model.username,
            email: model.email,
            created_at: model.created_at,
        })
    }

    async fn email_exists(&self, email: &str) -> sourcelab_auth::Result<bool> {
        let model = user::Entity::find()
            .filter(user::Column::Email.eq(email))
            .one(&self.db)
            .await
            .map_err(|e| sourcelab_auth::AuthError::Internal(e.to_string()))?;
        Ok(model.is_some())
    }

    async fn username_exists(&self, username: &str) -> sourcelab_auth::Result<bool> {
        let model = user::Entity::find()
            .filter(user::Column::Username.eq(username))
            .one(&self.db)
            .await
            .map_err(|e| sourcelab_auth::AuthError::Internal(e.to_string()))?;
        Ok(model.is_some())
    }

    async fn get_password_hash_by_email(
        &self,
        email: &str,
    ) -> sourcelab_auth::Result<Option<String>> {
        let model = user::Entity::find()
            .filter(user::Column::Email.eq(email))
            .one(&self.db)
            .await
            .map_err(|e| sourcelab_auth::AuthError::Internal(e.to_string()))?;
        Ok(model.map(|u| u.password_hash))
    }
}

/// Owned session repository adapter that implements `sourcelab_auth::SessionRepository`.
struct OwnedSessionRepository {
    db: sea_orm::DatabaseConnection,
}

#[async_trait::async_trait]
impl sourcelab_auth::identity::SessionRepository for OwnedSessionRepository {
    async fn create(
        &self,
        user_id: uuid::Uuid,
        session_token: &str,
        csrf_token: &str,
        expires_at: chrono::DateTime<chrono::Utc>,
    ) -> sourcelab_auth::Result<sourcelab_auth::identity::SessionInfo> {
        let id = uuid::Uuid::new_v4();
        let active_model = session::ActiveModel {
            id: Set(id.to_string()),
            user_id: Set(user_id.to_string()),
            session_token: Set(session_token.to_string()),
            csrf_token: Set(csrf_token.to_string()),
            created_at: Set(chrono::Utc::now()),
            expires_at: Set(expires_at),
            last_rotated_at: Set(chrono::Utc::now()),
        };
        let model = active_model.insert(&self.db).await
            .map_err(|e| sourcelab_auth::AuthError::Internal(e.to_string()))?;
        Ok(sourcelab_auth::identity::SessionInfo {
            id: uuid::Uuid::parse_str(&model.id)
                .map_err(|e| sourcelab_auth::AuthError::Internal(e.to_string()))?,
            user_id: uuid::Uuid::parse_str(&model.user_id)
                .map_err(|e| sourcelab_auth::AuthError::Internal(e.to_string()))?,
            session_token: model.session_token,
            csrf_token: model.csrf_token,
            created_at: model.created_at,
            expires_at: model.expires_at,
        })
    }

    async fn find_by_token(
        &self,
        token: &str,
    ) -> sourcelab_auth::Result<Option<sourcelab_auth::identity::SessionInfo>> {
        let model = session::Entity::find()
            .filter(session::Column::SessionToken.eq(token))
            .one(&self.db)
            .await
            .map_err(|e| sourcelab_auth::AuthError::Internal(e.to_string()))?;
        match model {
            Some(s) => {
                let id = uuid::Uuid::parse_str(&s.id)
                    .map_err(|e| sourcelab_auth::AuthError::Internal(e.to_string()))?;
                let user_id = uuid::Uuid::parse_str(&s.user_id)
                    .map_err(|e| sourcelab_auth::AuthError::Internal(e.to_string()))?;
                Ok(Some(sourcelab_auth::identity::SessionInfo {
                    id,
                    user_id,
                    session_token: s.session_token,
                    csrf_token: s.csrf_token,
                    created_at: s.created_at,
                    expires_at: s.expires_at,
                }))
            }
            None => Ok(None),
        }
    }

    async fn update_token(
        &self,
        session_id: uuid::Uuid,
        new_token: &str,
        new_csrf_token: &str,
        new_expires_at: chrono::DateTime<chrono::Utc>,
    ) -> sourcelab_auth::Result<()> {
        let model = session::Entity::find_by_id(session_id.to_string())
            .one(&self.db)
            .await
            .map_err(|e| sourcelab_auth::AuthError::Internal(e.to_string()))?;
        if let Some(m) = model {
            let mut active: session::ActiveModel = m.into();
            active.session_token = Set(new_token.to_string());
            active.csrf_token = Set(new_csrf_token.to_string());
            active.expires_at = Set(new_expires_at);
            active.last_rotated_at = Set(chrono::Utc::now());
            active.update(&self.db).await
                .map_err(|e| sourcelab_auth::AuthError::Internal(e.to_string()))?;
        }
        Ok(())
    }

    async fn delete(&self, session_id: uuid::Uuid) -> sourcelab_auth::Result<()> {
        session::Entity::delete_by_id(session_id.to_string())
            .exec(&self.db)
            .await
            .map_err(|e| sourcelab_auth::AuthError::Internal(e.to_string()))?;
        Ok(())
    }

    async fn delete_all_for_user(&self, user_id: uuid::Uuid) -> sourcelab_auth::Result<()> {
        session::Entity::delete_many()
            .filter(session::Column::UserId.eq(user_id.to_string()))
            .exec(&self.db)
            .await
            .map_err(|e| sourcelab_auth::AuthError::Internal(e.to_string()))?;
        Ok(())
    }

    async fn delete_expired(&self) -> sourcelab_auth::Result<u64> {
        let result = session::Entity::delete_many()
            .filter(session::Column::ExpiresAt.lt(chrono::Utc::now()))
            .exec(&self.db)
            .await
            .map_err(|e| sourcelab_auth::AuthError::Internal(e.to_string()))?;
        Ok(result.rows_affected)
    }
}

/// Build an `AuthService` from the database connection.
///
/// Clones the SeaORM connection (Arc-based) and constructs owned adapters
/// that satisfy the `'static` bound required by `AuthService::new`.
pub(crate) fn build_auth_service(
    database: &sourcelab_database::Database,
) -> sourcelab_auth::identity::AuthService {
    let db = database.connection().clone();
    let user_repo = OwnedUserRepository { db: db.clone() };
    let session_repo = OwnedSessionRepository { db };
    sourcelab_auth::identity::AuthService::new(Box::new(user_repo), Box::new(session_repo))
}

/// Validate the session cookie and return the authenticated user's ID.
///
/// This performs session lookup and expiry checking but does NOT enforce
/// CSRF or origin validation — use [`authorize_request`] for that.
pub(crate) async fn authenticated_session(
    database: &sourcelab_database::Database,
    req: &HttpRequest,
    public_url: &str,
) -> Result<UserId, AppError> {
    let config = cookie_config(public_url);
    let session_token = extract_session_token(req, &config.session_cookie_name)
        .ok_or(sourcelab_domain::DomainError::AuthenticationRequired)?;

    let service = build_auth_service(database);
    let user = service
        .current_user(&session_token)
        .await
        .map_err(sourcelab_domain::DomainError::from)?;

    Ok(UserId::from_uuid(user.id))
}

/// Full request authorization: session cookie + CSRF (unsafe) + origin (unsafe).
///
/// For safe methods (GET, HEAD, OPTIONS) this validates only the session cookie.
/// For unsafe methods (POST, PUT, DELETE, PATCH) this additionally validates the
/// CSRF token and request origin.
pub(crate) async fn authorize_request(
    database: &sourcelab_database::Database,
    req: &HttpRequest,
    allowed_origins: &[String],
    public_url: &str,
) -> Result<UserId, AppError> {
    let config = cookie_config(public_url);
    let session_token = extract_session_token(req, &config.session_cookie_name)
        .ok_or(sourcelab_domain::DomainError::AuthenticationRequired)?;

    // Look up session directly — single DB call for user_id + csrf_token.
    let session_model = session::Entity::find()
        .filter(session::Column::SessionToken.eq(&session_token))
        .one(database.connection())
        .await
        .map_err(|e| sourcelab_domain::DomainError::Internal(e.to_string()))?
        .ok_or(sourcelab_domain::DomainError::AuthenticationRequired)?;

    // Reject expired sessions.
    if chrono::Utc::now() > session_model.expires_at {
        return Err(sourcelab_domain::DomainError::AuthenticationRequired.into());
    }

    let user_id = UserId::from_uuid(
        uuid::Uuid::parse_str(&session_model.user_id)
            .map_err(|e| sourcelab_domain::DomainError::Internal(e.to_string()))?
    );

    // For unsafe methods, enforce CSRF token and origin validation.
    if sourcelab_auth::csrf::requires_csrf_protection(req.method()) {
        sourcelab_auth::csrf::validate_csrf_token(req, &session_model.csrf_token)
            .map_err(sourcelab_domain::DomainError::from)?;

        validate_request_origin(req, allowed_origins)?;
    }

    Ok(user_id)
}

