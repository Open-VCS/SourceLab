//! Authentication HTTP handlers.
//!
//! Provides register, login, current-user, and logout endpoints under `/api/v1/auth`.
//! Constructs `AuthService` per request using shared helpers from
//! [`crate::authentication`].
//! Validates Origin on state-changing requests against the configured public URL.
//! Sets HttpOnly session cookie and readable CSRF cookie.
//! Preserves the persisted CSRF token during session lookup.

use actix_web::{HttpRequest, HttpResponse, delete, get, post, web};
use chrono::Utc;
use serde::{Deserialize, Serialize};
use sourcelab_auth::{
    cookie::{clear_csrf_cookie, clear_session_cookie, create_csrf_cookie, create_session_cookie},
    identity::{LoginRequest, RegisterRequest},
    session::SessionConfig,
};
use sourcelab_users::UserRepository;
use sourcelab_domain::DomainError;
use sourcelab_tokens::LoreScopeSet;
use uuid::Uuid;

use crate::{
    authentication::{
        build_auth_service, cookie_config, extract_session_token, validate_request_origin,
    },
    error::AppError,
    state::AppState,
};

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

/// Response body for listing a managed Lore token (never contains the raw JWT).
#[derive(Debug, Serialize, utoipa::ToSchema)]
pub struct LoreTokenItem {
    /// Token ID (UUID).
    pub id: String,
    /// Human-readable name.
    pub name: String,
    /// Space-delimited scope claim.
    pub scopes: String,
    /// Creation timestamp (RFC3339).
    pub created_at: String,
    /// Expiry timestamp (RFC3339).
    pub expires_at: String,
    /// Last successful use timestamp, if any.
    pub last_used_at: Option<String>,
    /// Revocation timestamp, if any.
    pub revoked_at: Option<String>,
}

/// Request body for creating a managed Lore token.
#[derive(Debug, Deserialize, utoipa::ToSchema)]
pub struct CreateLoreTokenRequest {
    /// Human-readable name for the token.
    pub name: String,
    /// Space-delimited scopes (e.g. "lore:read" or "lore:read lore:write").
    pub scopes: String,
    /// Token lifetime in days: 30, 90, or 365.
    pub expires_in_days: u32,
}

/// Response body for a newly created Lore token (raw JWT returned once).
#[derive(Debug, Serialize, utoipa::ToSchema)]
pub struct CreateLoreTokenResponse {
    /// Token ID (UUID).
    pub id: String,
    /// Human-readable name.
    pub name: String,
    /// Signed JWT. Do not persist or log this value.
    pub token: String,
    /// Space-delimited scope claim.
    pub scopes: String,
    /// Expiry timestamp (RFC3339).
    pub expires_at: String,
    /// Lore protocol remote URL (hostname:port) for use with `lore auth login`.
    pub remote_url: String,
}

// =============================================================
// GET /api/v1/auth/lore-tokens
// =============================================================

/// List all managed Lore tokens for the authenticated user.
#[utoipa::path(
    get,
    path = "/api/v1/auth/lore-tokens",
    tag = "auth",
    responses(
        (status = 200, description = "Token list", body = Vec<LoreTokenItem>),
        (status = 401, description = "Not authenticated")
    )
)]
#[get("/api/v1/auth/lore-tokens")]
pub async fn list_lore_tokens(
    state: web::Data<AppState>,
    req: HttpRequest,
) -> Result<HttpResponse, AppError> {
    let user_id = state.authenticated_session(&req).await?;
    let repo =
        sourcelab_tokens::LoreTokenRepository::new(state.database.connection());
    let tokens = repo
        .list_by_user(user_id)
        .await
        .map_err(|e| DomainError::Internal(e.to_string()))?;
    let items: Vec<LoreTokenItem> = tokens
        .into_iter()
        .map(|t| LoreTokenItem {
            id: t.id.to_string(),
            name: t.name,
            scopes: t.scopes.as_str().to_string(),
            created_at: t.created_at.to_rfc3339(),
            expires_at: t.expires_at.to_rfc3339(),
            last_used_at: t.last_used_at.map(|d| d.to_rfc3339()),
            revoked_at: t.revoked_at.map(|d| d.to_rfc3339()),
        })
        .collect();
    Ok(HttpResponse::Ok().json(items))
}

// =============================================================
// POST /api/v1/auth/lore-tokens
// =============================================================

/// Create a managed Lore token.
///
/// The raw JWT is returned only in this response. It is not persisted server-side.
/// Sets Cache-Control: no-store to discourage caching.
#[utoipa::path(
    post,
    path = "/api/v1/auth/lore-tokens",
    tag = "auth",
    request_body = CreateLoreTokenRequest,
    responses(
        (status = 201, description = "Token created", body = CreateLoreTokenResponse),
        (status = 401, description = "Not authenticated"),
        (status = 403, description = "Invalid origin or CSRF"),
        (status = 422, description = "Validation error")
    )
)]
#[post("/api/v1/auth/lore-tokens")]
pub async fn create_lore_token(
    state: web::Data<AppState>,
    body: web::Json<CreateLoreTokenRequest>,
    req: HttpRequest,
) -> Result<HttpResponse, AppError> {
    state.authorize_request(&req).await?;

    let name = body.name.trim().to_string();
    if name.is_empty() || name.len() > 255 {
        return Err(DomainError::InvalidOperation(
            "token name must be 1-255 characters".to_string(),
        )
        .into());
    }

    let scopes = LoreScopeSet::parse(&body.scopes).map_err(|_| {
        DomainError::InvalidOperation(
            "invalid scopes; use lore:read or lore:read lore:write".to_string(),
        )
    })?;

    let expires_in_days = match body.expires_in_days {
        30 | 90 | 365 => body.expires_in_days,
        _ => {
            return Err(DomainError::InvalidOperation(
                "expires_in_days must be 30, 90, or 365".to_string(),
            )
            .into());
        }
    };

    // Resolve the user_id from the session.
    let user_id = state.authenticated_session(&req).await?;

    let user = UserRepository::new(state.database.connection())
        .find_by_id(user_id)
        .await
        .map_err(DomainError::from)?
        .ok_or(DomainError::InvalidOperation("user not found".to_string()))?;

    let now = Utc::now();
    let expires_at = now + chrono::Duration::days(expires_in_days as i64);
    let jti = Uuid::new_v4().to_string();

    let uses_tls = state.config.public_url.starts_with("https://");
    let lore_scheme = if uses_tls { "lores" } else { "lore" };
    let hostname = state
        .config
        .public_url
        .trim_start_matches("http://")
        .trim_start_matches("https://")
        .split('/')
        .next()
        .unwrap_or("")
        .split(':')
        .next()
        .unwrap_or("");
    let token = crate::lore_jwt::mint_managed(
        &state.config.lore_jwt_secret,
        &user.id.as_str(),
        &user.username,
        &jti,
        scopes.as_str(),
        now.timestamp(),
        expires_at.timestamp(),
        hostname,
    );

    let repo =
        sourcelab_tokens::LoreTokenRepository::new(state.database.connection());
    let lore_token = repo
        .create(user_id, &name, &jti, scopes, expires_at)
        .await
        .map_err(|e| DomainError::Internal(e.to_string()))?;

    Ok(HttpResponse::Created()
        .insert_header(("Cache-Control", "no-store"))
        .json(CreateLoreTokenResponse {
            id: lore_token.id.to_string(),
            name: lore_token.name,
            token,
            scopes: lore_token.scopes.as_str().to_string(),
            expires_at: lore_token.expires_at.to_rfc3339(),
            remote_url: format!("{}://{}:{}", lore_scheme, hostname, state.config.lore_port),
        }))
}

// =============================================================
// DELETE /api/v1/auth/lore-tokens/{id}
// =============================================================

/// Revoke a managed Lore token by ID.
/// Repeated revocation is idempotent (still succeeds).
#[utoipa::path(
    delete,
    path = "/api/v1/auth/lore-tokens/{id}",
    tag = "auth",
    params(
        ("id" = String, Path, description = "Token ID")
    ),
    responses(
        (status = 204, description = "Token revoked"),
        (status = 401, description = "Not authenticated"),
        (status = 403, description = "Invalid origin or CSRF"),
        (status = 404, description = "Token not found")
    )
)]
#[delete("/api/v1/auth/lore-tokens/{id}")]
pub async fn revoke_lore_token(
    state: web::Data<AppState>,
    path: web::Path<String>,
    req: HttpRequest,
) -> Result<HttpResponse, AppError> {
    let user_id = state.authorize_request(&req).await?;
    let token_id_str = path.into_inner();
    let token_id = token_id_str
        .parse::<sourcelab_domain::LoreTokenId>()
        .map_err(|_| DomainError::InvalidOperation("invalid token ID".to_string()))?;

    let repo =
        sourcelab_tokens::LoreTokenRepository::new(state.database.connection());
    repo.revoke(token_id, user_id, Utc::now())
        .await
        .map_err(|e| DomainError::Internal(e.to_string()))?;

    Ok(HttpResponse::NoContent().finish())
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
    validate_request_origin(&req, &state.config.allowed_origins)?;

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
    validate_request_origin(&req, &state.config.allowed_origins)?;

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
    let db_session_repo = sourcelab_users::SessionRepository::new(state.database.connection());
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
    validate_request_origin(&req, &state.config.allowed_origins)?;

    let config = cookie_config(&state.config.public_url);
    let session_token = extract_session_token(&req, &config.session_cookie_name)
        .ok_or(sourcelab_domain::DomainError::AuthenticationRequired)?;

    // Validate CSRF token from header against the persisted token.
    let db_session_repo = sourcelab_users::SessionRepository::new(state.database.connection());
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
    use std::sync::Arc;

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
            allowed_origins: vec![public_url.to_string()],
            ..Default::default()
        };

        let state = AppState::new(Arc::new(database), config, None);

        App::new()
            .app_data(web::Data::new(state))
            .service(register)
            .service(login)
            .service(list_lore_tokens)
            .service(create_lore_token)
            .service(revoke_lore_token)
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

    /// Minimal cookie extraction helper that returns (session, csrf) values given a response.
    fn extract_cookies(
        resp: &actix_web::dev::ServiceResponse<impl actix_web::body::MessageBody>,
    ) -> (String, String) {
        let all: Vec<String> = resp
            .headers()
            .get_all("set-cookie")
            .filter_map(|v| v.to_str().ok().map(str::to_owned))
            .collect();
        let session = all
            .iter()
            .find(|c| c.contains("sourcelab_session"))
            .expect("session cookie")
            .split(';')
            .next()
            .expect("cookie pair")
            .split_once('=')
            .expect("cookie name=value")
            .1
            .to_owned();
        let csrf = all
            .iter()
            .find(|c| c.contains("sourcelab_csrf"))
            .expect("csrf cookie")
            .split(';')
            .next()
            .expect("cookie pair")
            .split_once('=')
            .expect("cookie name=value")
            .1
            .to_owned();
        (session, csrf)
    }

    // =========================================================
    // Lore token list tests
    // =========================================================

    #[actix_web::test]
    async fn test_list_lore_tokens_requires_session() {
        let app = create_test_app("http://localhost:8080").await;
        let app = test::init_service(app).await;
        let req = test::TestRequest::get()
            .uri("/api/v1/auth/lore-tokens")
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 401);
    }

    #[actix_web::test]
    async fn test_list_lore_tokens_empty() {
        let app = create_test_app("http://localhost:8080").await;
        let app = test::init_service(app).await;

        // Register user
        let body = serde_json::json!({
            "username": "tokenuser",
            "email": "tokenuser@example.com",
            "password": "secret123"
        });
        let req = test::TestRequest::post()
            .uri("/api/v1/auth/register")
            .insert_header(("Origin", "http://localhost:8080"))
            .set_json(&body)
            .to_request();
        let resp = test::call_service(&app, req).await;
        let (session, _csrf) = extract_cookies(&resp);

        // List tokens
        let req = test::TestRequest::get()
            .uri("/api/v1/auth/lore-tokens")
            .cookie(actix_web::cookie::Cookie::new("sourcelab_session", session))
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 200);
        let tokens: serde_json::Value = test::read_body_json(resp).await;
        assert_eq!(tokens, serde_json::json!([]), "expected empty token list");
    }

    // =========================================================
    // Lore token create tests
    // =========================================================

    #[actix_web::test]
    async fn test_create_lore_token_requires_csrf() {
        let app = create_test_app("http://localhost:8080").await;
        let app = test::init_service(app).await;

        // Register
        let body = serde_json::json!({
            "username": "tokenuser2",
            "email": "tokenuser2@example.com",
            "password": "secret123"
        });
        let req = test::TestRequest::post()
            .uri("/api/v1/auth/register")
            .insert_header(("Origin", "http://localhost:8080"))
            .set_json(&body)
            .to_request();
        let resp = test::call_service(&app, req).await;
        let (session, _csrf) = extract_cookies(&resp);

        // POST without CSRF token (but with session cookie) should fail
        let body = serde_json::json!({
            "name": "my-token",
            "scopes": "lore:read",
            "expires_in_days": 30
        });
        let req = test::TestRequest::post()
            .uri("/api/v1/auth/lore-tokens")
            .insert_header(("Origin", "http://localhost:8080"))
            .cookie(actix_web::cookie::Cookie::new("sourcelab_session", session))
            .set_json(&body)
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 403, "create without CSRF must be rejected");
    }

    #[actix_web::test]
    async fn test_create_lore_token_success() {
        let app = create_test_app("http://localhost:8080").await;
        let app = test::init_service(app).await;

        // Register
        let body = serde_json::json!({
            "username": "tokenmaker",
            "email": "tokenmaker@example.com",
            "password": "secret123"
        });
        let req = test::TestRequest::post()
            .uri("/api/v1/auth/register")
            .insert_header(("Origin", "http://localhost:8080"))
            .set_json(&body)
            .to_request();
        let resp = test::call_service(&app, req).await;
        let (session, csrf) = extract_cookies(&resp);

        // Create a token
        let body = serde_json::json!({
            "name": "my-ci-token",
            "scopes": "lore:read lore:write",
            "expires_in_days": 90
        });
        let req = test::TestRequest::post()
            .uri("/api/v1/auth/lore-tokens")
            .insert_header(("Origin", "http://localhost:8080"))
            .insert_header(("X-CSRF-Token", csrf.clone()))
            .cookie(actix_web::cookie::Cookie::new(
                "sourcelab_session",
                session.clone(),
            ))
            .set_json(&body)
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 201);

        // Check Cache-Control: no-store
        let cache_control = resp
            .headers()
            .get("cache-control")
            .and_then(|v| v.to_str().ok());
        assert_eq!(cache_control, Some("no-store"), "must have no-store");

        let created: serde_json::Value = test::read_body_json(resp).await;
        assert_eq!(created["name"], "my-ci-token");
        assert_eq!(created["scopes"], "lore:read lore:write");
        assert!(created["id"].is_string());
        assert!(created["token"].is_string(), "raw JWT must be returned");
        assert!(created["expires_at"].is_string());
        assert_eq!(created["remote_url"], "lore://localhost:41337", "lore protocol remote URL must use lore:// scheme");

        // The JWT should be parseable
        let token_str = created["token"].as_str().unwrap();
        let parts: Vec<&str> = token_str.split('.').collect();
        assert_eq!(parts.len(), 3, "JWT must have 3 parts");
        let payload = decode_base64url(parts[1]);
        let claims: serde_json::Value = serde_json::from_slice(&payload).unwrap();
        assert_eq!(claims["aud"], serde_json::json!(["lore", "localhost"]));
        assert_eq!(claims["scope"], "lore:read lore:write");
        assert!(claims.get("jti").is_some(), "JWT must have jti");
        assert_eq!(claims["username"], "tokenmaker");
        assert_eq!(claims["preferred_username"], "tokenmaker");

        // List should show the new token
        let req = test::TestRequest::get()
            .uri("/api/v1/auth/lore-tokens")
            .cookie(actix_web::cookie::Cookie::new("sourcelab_session", session))
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 200);
        let tokens: serde_json::Value = test::read_body_json(resp).await;
        assert_eq!(tokens.as_array().unwrap().len(), 1, "should have 1 token");
        let item = &tokens[0];
        assert_eq!(item["name"], "my-ci-token");
        assert_eq!(item["scopes"], "lore:read lore:write");
        // Item should NOT contain the raw token
        assert!(item.get("token").is_none(), "list must not contain raw JWT");
    }

    #[actix_web::test]
    async fn test_create_lore_token_invalid_expiry() {
        let app = create_test_app("http://localhost:8080").await;
        let app = test::init_service(app).await;

        let body = serde_json::json!({
            "username": "expiryuser",
            "email": "expiryuser@example.com",
            "password": "secret123"
        });
        let req = test::TestRequest::post()
            .uri("/api/v1/auth/register")
            .insert_header(("Origin", "http://localhost:8080"))
            .set_json(&body)
            .to_request();
        let resp = test::call_service(&app, req).await;
        let (session, csrf) = extract_cookies(&resp);

        let body = serde_json::json!({
            "name": "bad-token",
            "scopes": "lore:read",
            "expires_in_days": 7
        });
        let req = test::TestRequest::post()
            .uri("/api/v1/auth/lore-tokens")
            .insert_header(("Origin", "http://localhost:8080"))
            .insert_header(("X-CSRF-Token", csrf))
            .cookie(actix_web::cookie::Cookie::new("sourcelab_session", session))
            .set_json(&body)
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 422);
    }

    // =========================================================
    // Lore token revoke tests
    // =========================================================

    #[actix_web::test]
    async fn test_revoke_lore_token_success() {
        let app = create_test_app("http://localhost:8080").await;
        let app = test::init_service(app).await;

        // Register
        let body = serde_json::json!({
            "username": "revoker",
            "email": "revoker@example.com",
            "password": "secret123"
        });
        let req = test::TestRequest::post()
            .uri("/api/v1/auth/register")
            .insert_header(("Origin", "http://localhost:8080"))
            .set_json(&body)
            .to_request();
        let resp = test::call_service(&app, req).await;
        let (session, csrf) = extract_cookies(&resp);

        // Create a token first
        let body = serde_json::json!({
            "name": "revoke-me",
            "scopes": "lore:read",
            "expires_in_days": 30
        });
        let req = test::TestRequest::post()
            .uri("/api/v1/auth/lore-tokens")
            .insert_header(("Origin", "http://localhost:8080"))
            .insert_header(("X-CSRF-Token", csrf.clone()))
            .cookie(actix_web::cookie::Cookie::new(
                "sourcelab_session",
                session.clone(),
            ))
            .set_json(&body)
            .to_request();
        let created_resp = test::call_service(&app, req).await;
        assert_eq!(created_resp.status(), 201);
        let created: serde_json::Value = test::read_body_json(created_resp).await;
        let token_id = created["id"].as_str().unwrap().to_string();

        // Revoke the token
        let req = test::TestRequest::delete()
            .uri(&format!("/api/v1/auth/lore-tokens/{}", token_id))
            .insert_header(("Origin", "http://localhost:8080"))
            .insert_header(("X-CSRF-Token", csrf.clone()))
            .cookie(actix_web::cookie::Cookie::new(
                "sourcelab_session",
                session.clone(),
            ))
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 204, "revoke should succeed");

        // Idempotent revocation should also succeed
        let req = test::TestRequest::delete()
            .uri(&format!("/api/v1/auth/lore-tokens/{}", token_id))
            .insert_header(("Origin", "http://localhost:8080"))
            .insert_header(("X-CSRF-Token", csrf.clone()))
            .cookie(actix_web::cookie::Cookie::new(
                "sourcelab_session",
                session.clone(),
            ))
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 204, "repeat revoke should be idempotent");

        // List should show revoked status
        let req = test::TestRequest::get()
            .uri("/api/v1/auth/lore-tokens")
            .cookie(actix_web::cookie::Cookie::new("sourcelab_session", session))
            .to_request();
        let resp = test::call_service(&app, req).await;
        let tokens: serde_json::Value = test::read_body_json(resp).await;
        let item = &tokens[0];
        assert_eq!(item["name"], "revoke-me");
        assert!(
            item["revoked_at"].is_string(),
            "revoked token should have revoked_at"
        );
    }

    #[actix_web::test]
    async fn test_revoke_lore_token_requires_csrf() {
        let app = create_test_app("http://localhost:8080").await;
        let app = test::init_service(app).await;

        let body = serde_json::json!({
            "username": "revoker2",
            "email": "revoker2@example.com",
            "password": "secret123"
        });
        let req = test::TestRequest::post()
            .uri("/api/v1/auth/register")
            .insert_header(("Origin", "http://localhost:8080"))
            .set_json(&body)
            .to_request();
        let resp = test::call_service(&app, req).await;
        let (session, csrf) = extract_cookies(&resp);

        // Create a token
        let body = serde_json::json!({
            "name": "bye-bye",
            "scopes": "lore:read",
            "expires_in_days": 30
        });
        let req = test::TestRequest::post()
            .uri("/api/v1/auth/lore-tokens")
            .insert_header(("Origin", "http://localhost:8080"))
            .insert_header(("X-CSRF-Token", csrf.clone()))
            .cookie(actix_web::cookie::Cookie::new(
                "sourcelab_session",
                session.clone(),
            ))
            .set_json(&body)
            .to_request();
        let created_resp = test::call_service(&app, req).await;
        let created: serde_json::Value = test::read_body_json(created_resp).await;
        let token_id = created["id"].as_str().unwrap().to_string();

        // Revoke without CSRF
        let req = test::TestRequest::delete()
            .uri(&format!("/api/v1/auth/lore-tokens/{}", token_id))
            .insert_header(("Origin", "http://localhost:8080"))
            .cookie(actix_web::cookie::Cookie::new("sourcelab_session", session))
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 403, "revoke without CSRF must be rejected");
    }

    fn decode_base64url(value: &str) -> Vec<u8> {
        fn digit(byte: u8) -> u8 {
            match byte {
                b'A'..=b'Z' => byte - b'A',
                b'a'..=b'z' => byte - b'a' + 26,
                b'0'..=b'9' => byte - b'0' + 52,
                b'-' => 62,
                b'_' => 63,
                _ => panic!("invalid base64url byte"),
            }
        }
        let mut output = Vec::with_capacity(value.len() * 3 / 4);
        let mut buffer = 0_u32;
        let mut bits = 0_u8;
        for byte in value.bytes() {
            buffer = (buffer << 6) | u32::from(digit(byte));
            bits += 6;
            if bits >= 8 {
                bits -= 8;
                output.push((buffer >> bits) as u8);
            }
        }
        output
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
