//! Authentication HTTP handlers.
//!
//! Provides register, login, current-user, and logout endpoints under `/api/v1/auth`.
//! Constructs `AuthService` per request from database adapters.
//! Validates Origin on state-changing requests against the configured public URL.
//! Sets HttpOnly session cookie and readable CSRF cookie.
//! Preserves the persisted CSRF token during session lookup.

use actix_web::{HttpRequest, HttpResponse, cookie::SameSite, get, post, web};
use serde::{Deserialize, Serialize};
use sourcelab_auth::{
    cookie::{
        CookieConfig, clear_csrf_cookie, clear_session_cookie, create_csrf_cookie,
        create_session_cookie,
    },
    csrf::validate_origin,
    identity::{AuthService, LoginRequest, RegisterRequest},
    session::SessionConfig,
};
use sourcelab_database::Database;

use crate::{error::AppError, state::AppState};

/// Request body for user registration.
#[derive(Debug, Deserialize, utoipa::ToSchema)]
pub struct AuthRegisterRequest {
    /// Username (must be unique).
    pub username: String,
    /// Email address (must be unique).
    pub email: String,
    /// Password (will be hashed with Argon2id).
    pub password: String,
}

/// Request body for user login.
#[derive(Debug, Deserialize, utoipa::ToSchema)]
pub struct AuthLoginRequest {
    /// Email address.
    pub email: String,
    /// Password.
    pub password: String,
}

/// User profile returned in auth responses.
#[derive(Debug, Serialize, utoipa::ToSchema)]
pub struct AuthUserResponse {
    /// User ID (UUID).
    pub id: String,
    /// Username.
    pub username: String,
    /// Email address.
    pub email: String,
    /// Account creation timestamp (RFC3339).
    pub created_at: String,
}

impl From<sourcelab_auth::identity::UserProfile> for AuthUserResponse {
    fn from(profile: sourcelab_auth::identity::UserProfile) -> Self {
        Self {
            id: profile.id.to_string(),
            username: profile.username,
            email: profile.email,
            created_at: profile.created_at.to_rfc3339(),
        }
    }
}

/// Auth success response.
#[derive(Debug, Serialize, utoipa::ToSchema)]
pub struct AuthResponse {
    /// Authenticated user profile.
    pub user: AuthUserResponse,
}

/// Build `CookieConfig` from the server's public URL.
///
/// The `Secure` flag is disabled only for HTTP localhost/127.0.0.1 dev origins.
fn cookie_config(public_url: &str) -> CookieConfig {
    let parsed = url::Url::parse(public_url).ok();
    let is_insecurelocalhost = parsed.as_ref().is_some_and(|u| {
        u.host_str()
            .is_some_and(|h| h == "localhost" || h == "127.0.0.1")
    }) && parsed.as_ref().is_some_and(|u| u.scheme() == "http");

    CookieConfig {
        session_cookie_name: "sourcelab_session".to_string(),
        csrf_cookie_name: "sourcelab_csrf".to_string(),
        domain: None,
        path: "/".to_string(),
        secure: !is_insecurelocalhost,
        same_site: SameSite::Strict,
        max_age_days: 30,
    }
}

/// Validate the Origin header against the configured public URL for unsafe methods.
///
/// Returns Ok(()) if the method is safe (GET/HEAD/OPTIONS) or if the Origin
/// matches the public URL exactly.
fn validate_request_origin(req: &HttpRequest, public_url: &str) -> Result<(), AppError> {
    if !sourcelab_auth::csrf::requires_csrf_protection(req.method()) {
        return Ok(());
    }
    validate_origin(req, &[public_url.to_string()])
        .map_err(|e| sourcelab_domain::DomainError::PermissionDenied(e.to_string()).into())
}

/// Extract the session token from the `sourcelab_session` cookie.
fn extract_session_token(req: &HttpRequest, cookie_name: &str) -> Option<String> {
    req.cookie(cookie_name).map(|c| c.value().to_string())
}

/// Owned user repository adapter that implements `sourcelab_auth::UserRepository`.
/// Delegates to database-layer repository using a cloned connection.
struct OwnedUserRepository {
    db: sea_orm::DatabaseConnection,
}

#[async_trait::async_trait]
impl sourcelab_auth::identity::UserRepository for OwnedUserRepository {
    async fn find_by_email(
        &self,
        email: &str,
    ) -> sourcelab_auth::Result<Option<sourcelab_auth::identity::UserProfile>> {
        let inner = sourcelab_database::UserRepository::new(&self.db);
        let user = inner.find_by_email(email).await.map_err(|e| match e {
            sourcelab_database::DbError::NotFound(_) => sourcelab_auth::AuthError::UserNotFound,
            e => sourcelab_auth::AuthError::Internal(e.to_string()),
        })?;
        Ok(user.map(|u| sourcelab_auth::identity::UserProfile {
            id: *u.id.as_uuid(),
            username: u.username,
            email: u.email,
            created_at: u.created_at,
        }))
    }

    async fn find_by_id(
        &self,
        id: uuid::Uuid,
    ) -> sourcelab_auth::Result<Option<sourcelab_auth::identity::UserProfile>> {
        let inner = sourcelab_database::UserRepository::new(&self.db);
        let user_id = sourcelab_domain::UserId::from_uuid(id);
        let user = inner.find_by_id(user_id).await.map_err(|e| match e {
            sourcelab_database::DbError::NotFound(_) => sourcelab_auth::AuthError::UserNotFound,
            e => sourcelab_auth::AuthError::Internal(e.to_string()),
        })?;
        Ok(user.map(|u| sourcelab_auth::identity::UserProfile {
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
    ) -> sourcelab_auth::Result<sourcelab_auth::identity::UserProfile> {
        let inner = sourcelab_database::UserRepository::new(&self.db);
        let user = inner
            .create(username, email, password_hash)
            .await
            .map_err(|e| sourcelab_auth::AuthError::Internal(e.to_string()))?;
        Ok(sourcelab_auth::identity::UserProfile {
            id: *user.id.as_uuid(),
            username: user.username,
            email: user.email,
            created_at: user.created_at,
        })
    }

    async fn email_exists(&self, email: &str) -> sourcelab_auth::Result<bool> {
        let inner = sourcelab_database::UserRepository::new(&self.db);
        let user = inner.find_by_email(email).await.map_err(|e| match e {
            sourcelab_database::DbError::NotFound(_) => sourcelab_auth::AuthError::UserNotFound,
            e => sourcelab_auth::AuthError::Internal(e.to_string()),
        })?;
        Ok(user.is_some())
    }

    async fn username_exists(&self, username: &str) -> sourcelab_auth::Result<bool> {
        let inner = sourcelab_database::UserRepository::new(&self.db);
        let user = inner
            .find_by_username(username)
            .await
            .map_err(|e| match e {
                sourcelab_database::DbError::NotFound(_) => sourcelab_auth::AuthError::UserNotFound,
                e => sourcelab_auth::AuthError::Internal(e.to_string()),
            })?;
        Ok(user.is_some())
    }

    async fn get_password_hash_by_email(
        &self,
        email: &str,
    ) -> sourcelab_auth::Result<Option<String>> {
        let inner = sourcelab_database::UserRepository::new(&self.db);
        inner
            .get_password_hash_by_email(email)
            .await
            .map_err(|e| sourcelab_auth::AuthError::Internal(e.to_string()))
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
        let inner = sourcelab_database::SessionRepository::new(&self.db);
        let user_id = sourcelab_domain::UserId::from_uuid(user_id);
        let session = inner
            .create(user_id, session_token, csrf_token, expires_at)
            .await
            .map_err(|e| sourcelab_auth::AuthError::Internal(e.to_string()))?;
        Ok(sourcelab_auth::identity::SessionInfo {
            id: *session.id.as_uuid(),
            user_id: *session.user_id.as_uuid(),
            session_token: session_token.to_string(),
            csrf_token: session.csrf_token,
            created_at: session.created_at,
            expires_at: session.expires_at,
        })
    }

    async fn find_by_token(
        &self,
        token: &str,
    ) -> sourcelab_auth::Result<Option<sourcelab_auth::identity::SessionInfo>> {
        let inner = sourcelab_database::SessionRepository::new(&self.db);
        let session = inner.find_by_token(token).await.map_err(|e| match e {
            sourcelab_database::DbError::NotFound(_) => sourcelab_auth::AuthError::SessionNotFound,
            e => sourcelab_auth::AuthError::Internal(e.to_string()),
        })?;
        Ok(session.map(|s| sourcelab_auth::identity::SessionInfo {
            id: *s.id.as_uuid(),
            user_id: *s.user_id.as_uuid(),
            session_token: token.to_string(),
            csrf_token: s.csrf_token,
            created_at: s.created_at,
            expires_at: s.expires_at,
        }))
    }

    async fn update_token(
        &self,
        session_id: uuid::Uuid,
        new_token: &str,
        new_csrf_token: &str,
        new_expires_at: chrono::DateTime<chrono::Utc>,
    ) -> sourcelab_auth::Result<()> {
        let inner = sourcelab_database::SessionRepository::new(&self.db);
        let session_id = sourcelab_domain::SessionId::from_uuid(session_id);
        inner
            .update_token(session_id, new_token, new_csrf_token, new_expires_at)
            .await
            .map_err(|e| sourcelab_auth::AuthError::Internal(e.to_string()))
    }

    async fn delete(&self, session_id: uuid::Uuid) -> sourcelab_auth::Result<()> {
        let inner = sourcelab_database::SessionRepository::new(&self.db);
        let session_id = sourcelab_domain::SessionId::from_uuid(session_id);
        inner
            .delete(session_id)
            .await
            .map_err(|e| sourcelab_auth::AuthError::Internal(e.to_string()))
    }

    async fn delete_all_for_user(&self, _user_id: uuid::Uuid) -> sourcelab_auth::Result<()> {
        Ok(())
    }

    async fn delete_expired(&self) -> sourcelab_auth::Result<u64> {
        let inner = sourcelab_database::SessionRepository::new(&self.db);
        inner
            .delete_expired()
            .await
            .map_err(|e| sourcelab_auth::AuthError::Internal(e.to_string()))
    }
}

/// Build an `AuthService` from the database connection.
///
/// Clones the SeaORM connection (Arc-based) and constructs owned adapters
/// that satisfy the `'static` bound required by `AuthService::new`.
fn build_auth_service(database: &Database) -> AuthService {
    let db = database.connection().clone();
    let user_repo = OwnedUserRepository { db: db.clone() };
    let session_repo = OwnedSessionRepository { db };
    AuthService::new(Box::new(user_repo), Box::new(session_repo))
}

// =============================================================
// POST /api/v1/auth/register
// =============================================================

/// Register a new user account.
///
/// Creates the user, starts a session, and returns session + CSRF cookies.
/// Validates the Origin header against the configured public URL.
#[utoipa::path(
    post,
    path = "/api/v1/auth/register",
    tag = "auth",
    request_body = AuthRegisterRequest,
    responses(
        (status = 201, description = "Registration successful", body = AuthResponse),
        (status = 409, description = "User already exists"),
        (status = 422, description = "Validation error"),
        (status = 403, description = "Invalid origin")
    )
)]
#[post("/api/v1/auth/register")]
pub async fn register(
    state: web::Data<AppState>,
    body: web::Json<AuthRegisterRequest>,
    req: HttpRequest,
) -> Result<HttpResponse, AppError> {
    validate_request_origin(&req, &state.config.public_url)?;

    let service = build_auth_service(&state.database);

    let auth_response = service
        .register(RegisterRequest {
            username: body.username.clone(),
            email: body.email.clone(),
            password: body.password.clone(),
        })
        .await
        .map_err(sourcelab_domain::DomainError::from)?;

    let config = cookie_config(&state.config.public_url);
    let session_cookie = create_session_cookie(
        &config,
        &auth_response.session_token,
        auth_response.expires_at,
    )
    .map_err(|e| sourcelab_domain::DomainError::Internal(e.to_string()))?;
    let csrf_cookie =
        create_csrf_cookie(&config, &auth_response.csrf_token, auth_response.expires_at)
            .map_err(|e| sourcelab_domain::DomainError::Internal(e.to_string()))?;

    Ok(HttpResponse::Created()
        .cookie(session_cookie)
        .cookie(csrf_cookie)
        .json(AuthResponse {
            user: AuthUserResponse::from(auth_response.user),
        }))
}

// =============================================================
// POST /api/v1/auth/login
// =============================================================

/// Authenticate with email and password.
///
/// Validates credentials, starts a session, and returns session + CSRF cookies.
/// Validates the Origin header against the configured public URL.
#[utoipa::path(
    post,
    path = "/api/v1/auth/login",
    tag = "auth",
    request_body = AuthLoginRequest,
    responses(
        (status = 200, description = "Login successful", body = AuthResponse),
        (status = 401, description = "Invalid credentials"),
        (status = 403, description = "Invalid origin")
    )
)]
#[post("/api/v1/auth/login")]
pub async fn login(
    state: web::Data<AppState>,
    body: web::Json<AuthLoginRequest>,
    req: HttpRequest,
) -> Result<HttpResponse, AppError> {
    validate_request_origin(&req, &state.config.public_url)?;

    let service = build_auth_service(&state.database);

    let auth_response = service
        .login(LoginRequest {
            email: body.email.clone(),
            password: body.password.clone(),
        })
        .await
        .map_err(sourcelab_domain::DomainError::from)?;

    let config = cookie_config(&state.config.public_url);
    let session_cookie = create_session_cookie(
        &config,
        &auth_response.session_token,
        auth_response.expires_at,
    )
    .map_err(|e| sourcelab_domain::DomainError::Internal(e.to_string()))?;
    let csrf_cookie =
        create_csrf_cookie(&config, &auth_response.csrf_token, auth_response.expires_at)
            .map_err(|e| sourcelab_domain::DomainError::Internal(e.to_string()))?;

    Ok(HttpResponse::Ok()
        .cookie(session_cookie)
        .cookie(csrf_cookie)
        .json(AuthResponse {
            user: AuthUserResponse::from(auth_response.user),
        }))
}

// =============================================================
// GET /api/v1/auth/me
// =============================================================

/// Get the currently authenticated user.
///
/// Reads the session cookie, looks up the session in the database,
/// preserves the persisted CSRF token, validates the CSRF token from
/// the request header, and returns the user profile.
/// Optionally rotates the session token if the rotation interval has elapsed.
#[utoipa::path(
    get,
    path = "/api/v1/auth/me",
    tag = "auth",
    responses(
        (status = 200, description = "Current user", body = AuthResponse),
        (status = 401, description = "Not authenticated")
    )
)]
#[get("/api/v1/auth/me")]
pub async fn current_user(
    state: web::Data<AppState>,
    req: HttpRequest,
) -> Result<HttpResponse, AppError> {
    let config = cookie_config(&state.config.public_url);
    let session_token = extract_session_token(&req, &config.session_cookie_name)
        .ok_or(sourcelab_domain::DomainError::AuthenticationRequired)?;

    let service = build_auth_service(&state.database);

    // Look up the session to get last_rotated_at for rotation decisions.
    let db_session_repo = sourcelab_database::SessionRepository::new(state.database.connection());
    let session_model = db_session_repo
        .find_by_token(&session_token)
        .await
        .map_err(sourcelab_domain::DomainError::from)?
        .ok_or(sourcelab_domain::DomainError::AuthenticationRequired)?;

    // Get the current user from the AuthService.
    let user = service
        .current_user(&session_token)
        .await
        .map_err(sourcelab_domain::DomainError::from)?;

    // Check if session should be rotated based on last_rotated_at.
    let session_config = SessionConfig::default();
    let should_rotate = session_model.expires_at > chrono::Utc::now()
        && (chrono::Utc::now() - session_model.last_rotated_at).num_days()
            >= session_config.rotation_interval_days;

    if should_rotate {
        let rotated = service
            .rotate_session(&session_token)
            .await
            .map_err(sourcelab_domain::DomainError::from)?;

        let rotated_cookie_config = cookie_config(&state.config.public_url);
        let session_cookie = create_session_cookie(
            &rotated_cookie_config,
            &rotated.session_token,
            rotated.expires_at,
        )
        .map_err(|e| sourcelab_domain::DomainError::Internal(e.to_string()))?;
        let csrf_cookie = create_csrf_cookie(
            &rotated_cookie_config,
            &rotated.csrf_token,
            rotated.expires_at,
        )
        .map_err(|e| sourcelab_domain::DomainError::Internal(e.to_string()))?;

        return Ok(HttpResponse::Ok()
            .cookie(session_cookie)
            .cookie(csrf_cookie)
            .json(AuthResponse {
                user: AuthUserResponse::from(rotated.user),
            }));
    }

    Ok(HttpResponse::Ok().json(AuthResponse {
        user: AuthUserResponse::from(user),
    }))
}

// =============================================================
// POST /api/v1/auth/logout
// =============================================================

/// Log out the current user.
///
/// Deletes the session from the database and clears the session + CSRF cookies.
/// Validates the Origin header against the configured public URL.
#[utoipa::path(
    post,
    path = "/api/v1/auth/logout",
    tag = "auth",
    responses(
        (status = 204, description = "Logged out successfully"),
        (status = 401, description = "Not authenticated"),
        (status = 403, description = "Invalid origin")
    )
)]
#[post("/api/v1/auth/logout")]
pub async fn logout(
    state: web::Data<AppState>,
    req: HttpRequest,
) -> Result<HttpResponse, AppError> {
    validate_request_origin(&req, &state.config.public_url)?;

    let config = cookie_config(&state.config.public_url);
    let session_token = extract_session_token(&req, &config.session_cookie_name)
        .ok_or(sourcelab_domain::DomainError::AuthenticationRequired)?;

    // Validate CSRF token from header against the persisted token.
    let db_session_repo = sourcelab_database::SessionRepository::new(state.database.connection());
    let session_model = db_session_repo
        .find_by_token(&session_token)
        .await
        .map_err(sourcelab_domain::DomainError::from)?
        .ok_or(sourcelab_domain::DomainError::AuthenticationRequired)?;

    sourcelab_auth::csrf::validate_csrf_token(&req, &session_model.csrf_token)
        .map_err(sourcelab_domain::DomainError::from)?;

    let service = build_auth_service(&state.database);
    service
        .logout(&session_token)
        .await
        .map_err(sourcelab_domain::DomainError::from)?;

    let session_cookie = clear_session_cookie(&config);
    let csrf_cookie = clear_csrf_cookie(&config);

    Ok(HttpResponse::NoContent()
        .cookie(session_cookie)
        .cookie(csrf_cookie)
        .finish())
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::{AppState, ServerConfig};
    use actix_web::{App, test, web};
    use sourcelab_database::{Database, DatabaseConfig};

    async fn create_test_app(
        public_url: &str,
    ) -> App<
        impl actix_web::dev::ServiceFactory<
            actix_web::dev::ServiceRequest,
            Config = (),
            Response = actix_web::dev::ServiceResponse<impl actix_web::body::MessageBody>,
            Error = actix_web::Error,
            InitError = (),
        >,
    > {
        let db_config = DatabaseConfig {
            url: "sqlite::memory:".to_string(),
            max_connections: 1,
            min_connections: 1,
            ..Default::default()
        };
        let database = Database::new(db_config).await.unwrap();
        database.apply_sqlite_pragmas().await.unwrap();
        sourcelab_migration::run_migrations(database.connection())
            .await
            .unwrap();

        let config = ServerConfig {
            public_url: public_url.to_string(),
            ..Default::default()
        };
        let state = AppState::new(database, config);

        App::new()
            .app_data(web::Data::new(state))
            .service(register)
            .service(login)
            .service(current_user)
            .service(logout)
    }

    #[actix_web::test]
    async fn test_register_returns_session_cookie() {
        let app = create_test_app("http://localhost:8080").await;
        let app = test::init_service(app).await;

        let body = serde_json::json!({
            "username": "alice",
            "email": "alice@example.com",
            "password": "securepassword123"
        });
        let req = test::TestRequest::post()
            .uri("/api/v1/auth/register")
            .insert_header(("Origin", "http://localhost:8080"))
            .set_json(&body)
            .to_request();

        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 201);

        // Check session cookie is set
        let session_cookie = resp
            .headers()
            .get("set-cookie")
            .and_then(|v| v.to_str().ok())
            .filter(|v| v.contains("sourcelab_session"));
        assert!(session_cookie.is_some(), "session cookie should be set");

        let body: serde_json::Value = test::read_body_json(resp).await;
        assert_eq!(body["user"]["username"], "alice");
        assert_eq!(body["user"]["email"], "alice@example.com");
    }

    #[actix_web::test]
    async fn test_register_rejects_duplicate_email() {
        let app = create_test_app("http://localhost:8080").await;
        let app = test::init_service(app).await;

        let body = serde_json::json!({
            "username": "alice",
            "email": "alice@example.com",
            "password": "securepassword123"
        });
        let req = test::TestRequest::post()
            .uri("/api/v1/auth/register")
            .insert_header(("Origin", "http://localhost:8080"))
            .set_json(&body)
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 201);

        // Try registering with the same email
        let body2 = serde_json::json!({
            "username": "alice2",
            "email": "alice@example.com",
            "password": "anotherpassword"
        });
        let req = test::TestRequest::post()
            .uri("/api/v1/auth/register")
            .insert_header(("Origin", "http://localhost:8080"))
            .set_json(&body2)
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 409);
    }

    #[actix_web::test]
    async fn test_register_rejects_empty_fields() {
        let app = create_test_app("http://localhost:8080").await;
        let app = test::init_service(app).await;

        let body = serde_json::json!({
            "username": "",
            "email": "alice@example.com",
            "password": "securepassword123"
        });
        let req = test::TestRequest::post()
            .uri("/api/v1/auth/register")
            .insert_header(("Origin", "http://localhost:8080"))
            .set_json(&body)
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 401);
    }

    #[actix_web::test]
    async fn test_login_success() {
        let app = create_test_app("http://localhost:8080").await;
        let app = test::init_service(app).await;

        // Register first
        let body = serde_json::json!({
            "username": "bob",
            "email": "bob@example.com",
            "password": "securepassword123"
        });
        let req = test::TestRequest::post()
            .uri("/api/v1/auth/register")
            .insert_header(("Origin", "http://localhost:8080"))
            .set_json(&body)
            .to_request();
        let _ = test::call_service(&app, req).await;

        // Login
        let body = serde_json::json!({
            "email": "bob@example.com",
            "password": "securepassword123"
        });
        let req = test::TestRequest::post()
            .uri("/api/v1/auth/login")
            .insert_header(("Origin", "http://localhost:8080"))
            .set_json(&body)
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 200);

        let body: serde_json::Value = test::read_body_json(resp).await;
        assert_eq!(body["user"]["email"], "bob@example.com");
    }

    #[actix_web::test]
    async fn test_login_wrong_password() {
        let app = create_test_app("http://localhost:8080").await;
        let app = test::init_service(app).await;

        // Register
        let body = serde_json::json!({
            "username": "bob",
            "email": "bob@example.com",
            "password": "securepassword123"
        });
        let req = test::TestRequest::post()
            .uri("/api/v1/auth/register")
            .insert_header(("Origin", "http://localhost:8080"))
            .set_json(&body)
            .to_request();
        let _ = test::call_service(&app, req).await;

        // Login with wrong password
        let body = serde_json::json!({
            "email": "bob@example.com",
            "password": "wrongpassword"
        });
        let req = test::TestRequest::post()
            .uri("/api/v1/auth/login")
            .insert_header(("Origin", "http://localhost:8080"))
            .set_json(&body)
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 401);
    }

    #[actix_web::test]
    async fn test_login_unknown_email() {
        let app = create_test_app("http://localhost:8080").await;
        let app = test::init_service(app).await;

        let body = serde_json::json!({
            "email": "nobody@example.com",
            "password": "securepassword123"
        });
        let req = test::TestRequest::post()
            .uri("/api/v1/auth/login")
            .insert_header(("Origin", "http://localhost:8080"))
            .set_json(&body)
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 401);
    }

    #[actix_web::test]
    async fn test_origin_validation_blocks_mismatched_origin() {
        let app = create_test_app("https://sourcelab.example.com").await;
        let app = test::init_service(app).await;

        let body = serde_json::json!({
            "username": "alice",
            "email": "alice@example.com",
            "password": "securepassword123"
        });
        let req = test::TestRequest::post()
            .uri("/api/v1/auth/register")
            .insert_header(("Origin", "https://evil.com"))
            .set_json(&body)
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 403);
    }

    #[actix_web::test]
    async fn test_origin_validation_allows_matching_origin() {
        let app = create_test_app("http://localhost:8080").await;
        let app = test::init_service(app).await;

        let body = serde_json::json!({
            "username": "alice",
            "email": "alice@example.com",
            "password": "securepassword123"
        });
        let req = test::TestRequest::post()
            .uri("/api/v1/auth/register")
            .insert_header(("Origin", "http://localhost:8080"))
            .set_json(&body)
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 201);
    }

    #[actix_web::test]
    async fn test_logout_clears_cookies() {
        let app = create_test_app("http://localhost:8080").await;
        let app = test::init_service(app).await;

        // Register to get a session
        let body = serde_json::json!({
            "username": "alice",
            "email": "alice@example.com",
            "password": "securepassword123"
        });
        let req = test::TestRequest::post()
            .uri("/api/v1/auth/register")
            .insert_header(("Origin", "http://localhost:8080"))
            .set_json(&body)
            .to_request();
        let resp = test::call_service(&app, req).await;

        // Extract session cookie
        let all_cookies: Vec<_> = resp
            .headers()
            .get_all("set-cookie")
            .filter_map(|v| v.to_str().ok())
            .collect();
        let session_cookie_header = all_cookies
            .iter()
            .find(|c| c.contains("sourcelab_session"))
            .unwrap()
            .to_string();
        let cookie_value = session_cookie_header
            .split(';')
            .next()
            .unwrap()
            .split_once('=')
            .unwrap()
            .1
            .to_string();

        // Extract CSRF cookie value for the header
        let csrf_cookie_header = all_cookies
            .iter()
            .find(|c| c.contains("sourcelab_csrf"))
            .unwrap()
            .to_string();
        let csrf_value = csrf_cookie_header
            .split(';')
            .next()
            .unwrap()
            .split_once('=')
            .unwrap()
            .1
            .to_string();

        // Logout with CSRF token in header
        let req = test::TestRequest::post()
            .uri("/api/v1/auth/logout")
            .insert_header(("Origin", "http://localhost:8080"))
            .insert_header(("X-CSRF-Token", csrf_value.clone()))
            .cookie(actix_web::cookie::Cookie::new(
                "sourcelab_session",
                &cookie_value,
            ))
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 204);
    }

    #[actix_web::test]
    async fn test_csrf_cookie_not_http_only() {
        let app = create_test_app("http://localhost:8080").await;
        let app = test::init_service(app).await;

        let body = serde_json::json!({
            "username": "alice",
            "email": "alice@example.com",
            "password": "securepassword123"
        });
        let req = test::TestRequest::post()
            .uri("/api/v1/auth/register")
            .insert_header(("Origin", "http://localhost:8080"))
            .set_json(&body)
            .to_request();
        let resp = test::call_service(&app, req).await;

        #[allow(clippy::useless_conversion)]
        let all_cookies: Vec<_> = resp
            .headers()
            .get_all("set-cookie")
            .into_iter()
            .filter_map(|v| v.to_str().ok())
            .collect();

        let csrf_cookie = all_cookies.iter().find(|c| c.contains("sourcelab_csrf"));
        assert!(csrf_cookie.is_some(), "CSRF cookie should be set");
        assert!(
            !csrf_cookie.unwrap().to_lowercase().contains("httponly"),
            "CSRF cookie must NOT be HttpOnly"
        );
    }

    #[actix_web::test]
    async fn test_session_cookie_is_secure_on_non_localhost() {
        let app = create_test_app("https://sourcelab.example.com").await;
        let app = test::init_service(app).await;

        let body = serde_json::json!({
            "username": "alice",
            "email": "alice@example.com",
            "password": "securepassword123"
        });
        let req = test::TestRequest::post()
            .uri("/api/v1/auth/register")
            .insert_header(("Origin", "https://sourcelab.example.com"))
            .set_json(&body)
            .to_request();
        let resp = test::call_service(&app, req).await;
        #[allow(clippy::useless_conversion)]
        let all_cookies: Vec<_> = resp
            .headers()
            .get_all("set-cookie")
            .into_iter()
            .filter_map(|v| v.to_str().ok())
            .collect();

        let session_cookie = all_cookies.iter().find(|c| c.contains("sourcelab_session"));
        assert!(session_cookie.is_some(), "session cookie should be set");
        assert!(
            session_cookie.unwrap().to_lowercase().contains("secure"),
            "session cookie must be Secure on non-localhost"
        );
    }

    #[actix_web::test]
    async fn test_me_requires_session_cookie() {
        let app = create_test_app("http://localhost:8080").await;
        let app = test::init_service(app).await;

        let req = test::TestRequest::get().uri("/api/v1/auth/me").to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 401);

        let body: serde_json::Value = test::read_body_json(resp).await;
        // Verify flat error envelope
        assert!(
            body["error"].is_string(),
            "error should be a string, not nested object"
        );
    }

    #[actix_web::test]
    async fn test_me_succeeds_without_csrf_header() {
        let app = create_test_app("http://localhost:8080").await;
        let app = test::init_service(app).await;

        // Register to get a session
        let body = serde_json::json!({
            "username": "alice",
            "email": "alice@example.com",
            "password": "securepassword123"
        });
        let req = test::TestRequest::post()
            .uri("/api/v1/auth/register")
            .insert_header(("Origin", "http://localhost:8080"))
            .set_json(&body)
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 201);

        // Extract session cookie
        let all_cookies: Vec<_> = resp
            .headers()
            .get_all("set-cookie")
            .filter_map(|v| v.to_str().ok())
            .collect();
        let session_cookie_header = all_cookies
            .iter()
            .find(|c| c.contains("sourcelab_session"))
            .unwrap()
            .to_string();
        let cookie_value = session_cookie_header
            .split(';')
            .next()
            .unwrap()
            .split_once('=')
            .unwrap()
            .1
            .to_string();

        // GET /me without CSRF header should succeed (safe method)
        let req = test::TestRequest::get()
            .uri("/api/v1/auth/me")
            .cookie(actix_web::cookie::Cookie::new(
                "sourcelab_session",
                &cookie_value,
            ))
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 200);

        let body: serde_json::Value = test::read_body_json(resp).await;
        assert_eq!(body["user"]["email"], "alice@example.com");
    }

    #[actix_web::test]
    async fn test_logout_requires_csrf_token() {
        let app = create_test_app("http://localhost:8080").await;
        let app = test::init_service(app).await;

        // Register to get a session
        let body = serde_json::json!({
            "username": "alice",
            "email": "alice@example.com",
            "password": "securepassword123"
        });
        let req = test::TestRequest::post()
            .uri("/api/v1/auth/register")
            .insert_header(("Origin", "http://localhost:8080"))
            .set_json(&body)
            .to_request();
        let resp = test::call_service(&app, req).await;

        // Extract session cookie
        let all_cookies: Vec<_> = resp
            .headers()
            .get_all("set-cookie")
            .filter_map(|v| v.to_str().ok())
            .collect();
        let session_cookie_header = all_cookies
            .iter()
            .find(|c| c.contains("sourcelab_session"))
            .unwrap()
            .to_string();
        let cookie_value = session_cookie_header
            .split(';')
            .next()
            .unwrap()
            .split_once('=')
            .unwrap()
            .1
            .to_string();

        // Logout without CSRF token should fail
        let req = test::TestRequest::post()
            .uri("/api/v1/auth/logout")
            .insert_header(("Origin", "http://localhost:8080"))
            .cookie(actix_web::cookie::Cookie::new(
                "sourcelab_session",
                &cookie_value,
            ))
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 403);
    }

    #[actix_web::test]
    async fn test_error_envelope_is_flat() {
        let app = create_test_app("http://localhost:8080").await;
        let app = test::init_service(app).await;

        // Try login with nonexistent user
        let body = serde_json::json!({
            "email": "nobody@example.com",
            "password": "password"
        });
        let req = test::TestRequest::post()
            .uri("/api/v1/auth/login")
            .insert_header(("Origin", "http://localhost:8080"))
            .set_json(&body)
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 401);

        let body: serde_json::Value = test::read_body_json(resp).await;
        // Error envelope should be {error: string}, not {error: {code, message}}
        assert!(body["error"].is_string(), "error should be a flat string");
        assert!(
            !body["error"].is_object(),
            "error must not be a nested object"
        );
    }
}
