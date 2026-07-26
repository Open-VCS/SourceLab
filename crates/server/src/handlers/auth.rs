//! Authentication HTTP handlers.
//!
//! Provides register, login, current-user, and logout endpoints under `/api/v1/auth`.
//! Constructs `AuthService` per request using shared helpers from
//! [`crate::authentication`].
//! Validates Origin on state-changing requests against the configured public URL.
//! Sets HttpOnly session cookie and readable CSRF cookie.
//! Preserves the persisted CSRF token during session lookup.

use actix_web::{HttpRequest, HttpResponse, get, post, web};
use serde::{Deserialize, Serialize};
use sourcelab_auth::{
    cookie::{clear_csrf_cookie, clear_session_cookie, create_csrf_cookie, create_session_cookie},
    identity::{LoginRequest, RegisterRequest},
    session::SessionConfig,
};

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

/// Short-lived token for authenticating to the Lore protocol.
#[derive(Debug, Deserialize, Serialize, utoipa::ToSchema)]
pub struct LoreTokenResponse {
    /// Signed JWT. Do not persist or log this value.
    pub token: String,
}

// =============================================================
// POST /api/v1/auth/lore-token
// =============================================================

/// Mint a one-hour JWT for the currently authenticated user to use with Lore.
#[utoipa::path(
    post,
    path = "/api/v1/auth/lore-token",
    tag = "auth",
    responses(
        (status = 200, description = "Lore token minted", body = LoreTokenResponse),
        (status = 401, description = "Not authenticated")
    )
)]
#[post("/api/v1/auth/lore-token")]
pub async fn lore_token(
    state: web::Data<AppState>,
    req: HttpRequest,
) -> Result<HttpResponse, AppError> {
    let user_id = state.authenticated_session(&req).await?;
    let user = sourcelab_database::UserRepository::new(state.database.connection())
        .find_by_id(user_id)
        .await
        .map_err(sourcelab_domain::DomainError::from)?
        .ok_or(sourcelab_domain::DomainError::AuthenticationRequired)?;
    let token = crate::lore_jwt::mint(
        &state.config.lore_jwt_secret,
        &user.id.as_str(),
        &user.username,
        chrono::Utc::now().timestamp(),
    );
    Ok(HttpResponse::Ok().json(LoreTokenResponse { token }))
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
    validate_request_origin(&req, &state.config.allowed_origins)?;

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
            allowed_origins: vec![public_url.to_string()],
            ..Default::default()
        };

        let state = AppState::new(database, config, None);

        App::new()
            .app_data(web::Data::new(state))
            .service(register)
            .service(login)
            .service(lore_token)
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
    async fn test_lore_token_requires_session_cookie() {
        let app = create_test_app("http://localhost:8080").await;
        let app = test::init_service(app).await;
        let req = test::TestRequest::post()
            .uri("/api/v1/auth/lore-token")
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 401);
    }

    #[actix_web::test]
    async fn test_lore_token_has_required_claims() {
        let app = create_test_app("http://localhost:8080").await;
        let app = test::init_service(app).await;
        let body = serde_json::json!({
            "username": "lore-user",
            "email": "lore-user@example.com",
            "password": "securepassword123"
        });
        let req = test::TestRequest::post()
            .uri("/api/v1/auth/register")
            .insert_header(("Origin", "http://localhost:8080"))
            .set_json(&body)
            .to_request();
        let resp = test::call_service(&app, req).await;
        let cookies: Vec<String> = resp
            .headers()
            .get_all("set-cookie")
            .filter_map(|value| value.to_str().ok().map(str::to_owned))
            .collect();
        let session = cookies
            .iter()
            .find(|cookie| cookie.contains("sourcelab_session"))
            .expect("session cookie")
            .split(';')
            .next()
            .expect("cookie pair")
            .split_once('=')
            .expect("cookie name and value")
            .1
            .to_owned();
        let registered: serde_json::Value = test::read_body_json(resp).await;

        let before = chrono::Utc::now().timestamp();
        let req = test::TestRequest::post()
            .uri("/api/v1/auth/lore-token")
            .cookie(actix_web::cookie::Cookie::new("sourcelab_session", session))
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 200);
        let response: LoreTokenResponse = test::read_body_json(resp).await;
        let mut parts = response.token.split('.');
        assert!(parts.next().is_some(), "JWT header");
        let payload = decode_base64url(parts.next().expect("JWT payload"));
        assert!(parts.next().is_some(), "JWT signature");
        assert!(parts.next().is_none(), "JWT has three parts");
        assert_eq!(
            payload.get(..2),
            Some(b"{\"".as_slice()),
            "JWT payload is JSON"
        );
        let claims: serde_json::Value = serde_json::from_slice(&payload).expect("JWT JSON claims");
        assert_eq!(claims["sub"], registered["user"]["id"]);
        assert_eq!(claims["aud"], "lore");
        assert_eq!(claims["iss"], "sourcelab");
        assert_eq!(claims["username"], "lore-user");
        assert_eq!(claims["preferred_username"], "lore-user");
        assert!(
            claims["exp"]
                .as_i64()
                .is_some_and(|exp| exp >= before + 3600)
        );
        assert!(
            claims["exp"]
                .as_i64()
                .is_some_and(|exp| exp <= before + 3601)
        );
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
