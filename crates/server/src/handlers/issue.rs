//! HTTP handlers for issues.
//!
//! All handlers authenticate via session cookie and delegate to `IssueService`
//! which enforces permission checks.

use actix_web::{HttpResponse, delete, get, patch, post, web};
use serde::{Deserialize, Serialize};
use sourcelab_domain::{DomainError, IssueId, RepositoryId};
use sourcelab_issues::{Issue, IssueState};
use utoipa::ToSchema;

use crate::{error::AppError, services::IssueService, state::AppState};

/// Request body for creating an issue.
#[derive(Debug, Deserialize, Serialize, ToSchema)]
pub struct CreateIssueRequest {
    /// Issue title.
    pub title: String,
    /// Issue body (markdown).
    pub body: String,
}

/// Request body for updating an issue.
#[derive(Debug, Deserialize, Serialize, ToSchema)]
pub struct UpdateIssueRequest {
    /// Issue title.
    pub title: String,
    /// Issue body.
    pub body: String,
    /// Issue state.
    pub state: IssueState,
}

/// Issue response DTO.
#[derive(Debug, Serialize, ToSchema)]
pub struct IssueResponse {
    pub id: String,
    pub repository_id: String,
    pub title: String,
    pub body: String,
    pub state: IssueState,
    pub created_at: String,
    pub closed_at: Option<String>,
}

impl From<Issue> for IssueResponse {
    fn from(i: Issue) -> Self {
        Self {
            id: i.id.as_uuid().to_string(),
            repository_id: i.repository_id.as_uuid().to_string(),
            title: i.title,
            body: i.body,
            state: i.state,
            created_at: i.created_at.to_rfc3339(),
            closed_at: i.closed_at.map(|dt| dt.to_rfc3339()),
        }
    }
}

/// List issues for a repository.
///
/// Requires ViewRepository permission.
/// Requires a valid session cookie.
#[utoipa::path(
    get,
    path = "/api/v1/repos/{repo_id}/issues",
    tag = "issues",
    params(
        ("repo_id" = String, Path, description = "Repository ID"),
        ("state" = Option<String>, Query, description = "Filter by state: open, closed"),
        ("page" = Option<u64>, Query, description = "Page number"),
        ("per_page" = Option<u64>, Query, description = "Items per page")
    ),
    responses(
        (status = 200, description = "Issues listed"),
        (status = 401, description = "Not authenticated"),
        (status = 403, description = "Not authorized"),
        (status = 404, description = "Repository not found")
    )
)]
#[get("/api/v1/repos/{repo_id}/issues")]
pub async fn list_issues(
    state: web::Data<AppState>,
    path: web::Path<String>,
    query: web::Query<sourcelab_domain::IssueFilterParams>,
    req: actix_web::HttpRequest,
) -> Result<HttpResponse, AppError> {
    let caller_id = state.authorize_request(&req).await?;
    let repo_id = parse_repo_id(&path)?;
    let params = query.into_inner();

    let state_filter = match params.state.as_deref() {
        Some("open") => Some(IssueState::Open),
        Some("closed") => Some(IssueState::Closed),
        _ => None,
    };

    let service = IssueService::new(&state.database);
    let issues = service
        .list_by_repository(repo_id, state_filter, caller_id)
        .await?;

    // Apply pagination
    let (limit, offset) = params.pagination.limit_and_offset();
    let total = issues.len() as u64;
    let page = params.pagination.page.max(1);
    let per_page = params.pagination.per_page.clamp(1, 100);
    let items: Vec<IssueResponse> = issues
        .into_iter()
        .skip(offset as usize)
        .take(limit as usize)
        .map(IssueResponse::from)
        .collect();

    let response =
        sourcelab_domain::PaginatedResponse::new(items, total, page, per_page);
    Ok(HttpResponse::Ok().json(response))
}

/// Create a new issue in a repository.
///
/// Requires CreateIssue permission.
/// Requires a valid session cookie.
#[utoipa::path(
    post,
    path = "/api/v1/repos/{repo_id}/issues",
    tag = "issues",
    params(
        ("repo_id" = String, Path, description = "Repository ID")
    ),
    request_body = CreateIssueRequest,
    responses(
        (status = 201, description = "Issue created"),
        (status = 401, description = "Not authenticated"),
        (status = 403, description = "Not authorized"),
        (status = 404, description = "Repository not found"),
        (status = 422, description = "Validation error")
    )
)]
#[post("/api/v1/repos/{repo_id}/issues")]
pub async fn create_issue(
    state: web::Data<AppState>,
    path: web::Path<String>,
    body: web::Json<CreateIssueRequest>,
    req: actix_web::HttpRequest,
) -> Result<HttpResponse, AppError> {
    let caller_id = state.authorize_request(&req).await?;
    let repo_id = parse_repo_id(&path)?;

    let service = IssueService::new(&state.database);
    let issue = service
        .create(repo_id, caller_id, &body.title, &body.body)
        .await?;

    Ok(HttpResponse::Created().json(IssueResponse::from(issue)))
}

/// Get an issue by ID.
///
/// Requires ViewRepository permission.
/// Requires a valid session cookie.
#[utoipa::path(
    get,
    path = "/api/v1/repos/{repo_id}/issues/{issue_id}",
    tag = "issues",
    params(
        ("repo_id" = String, Path, description = "Repository ID"),
        ("issue_id" = String, Path, description = "Issue ID")
    ),
    responses(
        (status = 200, description = "Issue found"),
        (status = 401, description = "Not authenticated"),
        (status = 403, description = "Not authorized"),
        (status = 404, description = "Not found")
    )
)]
#[get("/api/v1/repos/{repo_id}/issues/{issue_id}")]
pub async fn get_issue(
    state: web::Data<AppState>,
    path: web::Path<(String, String)>,
    req: actix_web::HttpRequest,
) -> Result<HttpResponse, AppError> {
    let caller_id = state.authorize_request(&req).await?;
    let (_repo_id, issue_id_str) = path.into_inner();
    let issue_id = parse_issue_id(&issue_id_str)?;

    let service = IssueService::new(&state.database);
    let issue = service.get(issue_id, caller_id).await?;

    Ok(HttpResponse::Ok().json(IssueResponse::from(issue)))
}

/// Update an issue.
///
/// Requires CommentOnIssue permission.
/// Requires a valid session cookie.
#[utoipa::path(
    patch,
    path = "/api/v1/repos/{repo_id}/issues/{issue_id}",
    tag = "issues",
    params(
        ("repo_id" = String, Path, description = "Repository ID"),
        ("issue_id" = String, Path, description = "Issue ID")
    ),
    request_body = UpdateIssueRequest,
    responses(
        (status = 200, description = "Issue updated"),
        (status = 401, description = "Not authenticated"),
        (status = 403, description = "Not authorized"),
        (status = 404, description = "Not found"),
        (status = 422, description = "Validation error")
    )
)]
#[patch("/api/v1/repos/{repo_id}/issues/{issue_id}")]
pub async fn update_issue(
    state: web::Data<AppState>,
    path: web::Path<(String, String)>,
    body: web::Json<UpdateIssueRequest>,
    req: actix_web::HttpRequest,
) -> Result<HttpResponse, AppError> {
    let caller_id = state.authorize_request(&req).await?;
    let (_repo_id, issue_id_str) = path.into_inner();
    let issue_id = parse_issue_id(&issue_id_str)?;

    let service = IssueService::new(&state.database);
    let issue = service
        .update(issue_id, &body.title, &body.body, body.state, caller_id)
        .await?;

    Ok(HttpResponse::Ok().json(IssueResponse::from(issue)))
}

/// Close an issue.
///
/// Requires CommentOnIssue permission.
/// Requires a valid session cookie.
#[utoipa::path(
    post,
    path = "/api/v1/repos/{repo_id}/issues/{issue_id}/close",
    tag = "issues",
    params(
        ("repo_id" = String, Path, description = "Repository ID"),
        ("issue_id" = String, Path, description = "Issue ID")
    ),
    responses(
        (status = 200, description = "Issue closed"),
        (status = 401, description = "Not authenticated"),
        (status = 403, description = "Not authorized"),
        (status = 404, description = "Not found")
    )
)]
#[post("/api/v1/repos/{repo_id}/issues/{issue_id}/close")]
pub async fn close_issue(
    state: web::Data<AppState>,
    path: web::Path<(String, String)>,
    req: actix_web::HttpRequest,
) -> Result<HttpResponse, AppError> {
    let caller_id = state.authorize_request(&req).await?;
    let (_repo_id, issue_id_str) = path.into_inner();
    let issue_id = parse_issue_id(&issue_id_str)?;

    let service = IssueService::new(&state.database);
    let issue = service.close(issue_id, caller_id).await?;

    Ok(HttpResponse::Ok().json(IssueResponse::from(issue)))
}

/// Delete an issue.
///
/// Requires AdministerRepository permission.
/// Requires a valid session cookie.
#[utoipa::path(
    delete,
    path = "/api/v1/repos/{repo_id}/issues/{issue_id}",
    tag = "issues",
    params(
        ("repo_id" = String, Path, description = "Repository ID"),
        ("issue_id" = String, Path, description = "Issue ID")
    ),
    responses(
        (status = 204, description = "Issue deleted"),
        (status = 401, description = "Not authenticated"),
        (status = 403, description = "Not authorized"),
        (status = 404, description = "Not found")
    )
)]
#[delete("/api/v1/repos/{repo_id}/issues/{issue_id}")]
pub async fn delete_issue(
    state: web::Data<AppState>,
    path: web::Path<(String, String)>,
    req: actix_web::HttpRequest,
) -> Result<HttpResponse, AppError> {
    let caller_id = state.authorize_request(&req).await?;
    let (_repo_id, issue_id_str) = path.into_inner();
    let issue_id = parse_issue_id(&issue_id_str)?;

    let service = IssueService::new(&state.database);
    service.delete(issue_id, caller_id).await?;

    Ok(HttpResponse::NoContent().finish())
}

/// Parse repository ID from path parameter.
fn parse_repo_id(path: &str) -> Result<RepositoryId, AppError> {
    let uuid = uuid::Uuid::parse_str(path)
        .map_err(|_| DomainError::InvalidOperation("invalid repository ID".to_string()))?;
    Ok(RepositoryId::from_uuid(uuid))
}

/// Parse issue ID from path parameter.
fn parse_issue_id(s: &str) -> Result<IssueId, AppError> {
    let uuid = uuid::Uuid::parse_str(s)
        .map_err(|_| DomainError::InvalidOperation("invalid issue ID".to_string()))?;
    Ok(IssueId::from_uuid(uuid))
}

/// List issues across repositories the authenticated user has access to.
///
/// Returns all issues from repositories the user can view.
/// Requires a valid session cookie.
#[utoipa::path(
    get,
    path = "/api/v1/user/issues",
    tag = "issues",
    responses(
        (status = 200, description = "List of issues", body = Vec<IssueResponse>),
        (status = 401, description = "Not authenticated")
    )
)]
#[get("/api/v1/user/issues")]
pub async fn list_user_issues(
    state: web::Data<AppState>,
    req: actix_web::HttpRequest,
) -> Result<HttpResponse, AppError> {
    let caller_id = state.authorize_request(&req).await?;

    let service = IssueService::new(&state.database);
    let issues = service.list_for_user(caller_id).await?;

    let responses: Vec<IssueResponse> = issues.into_iter().map(IssueResponse::from).collect();
    Ok(HttpResponse::Ok().json(responses))
}

#[cfg(test)]
mod tests {
    use super::*;
    use actix_web::{App, test};
    use std::sync::Arc;
    use sourcelab_database::{Database, DatabaseConfig};
    use crate::{ServerConfig, routes};

    #[tokio::test]
    async fn test_parse_repo_id_valid() {
        assert!(parse_repo_id("00000000-0000-0000-0000-000000000001").is_ok());
    }

    #[tokio::test]
    async fn test_parse_repo_id_invalid() {
        assert!(parse_repo_id("bad").is_err());
    }

    #[tokio::test]
    async fn test_parse_issue_id_valid() {
        assert!(parse_issue_id("00000000-0000-0000-0000-000000000002").is_ok());
    }

    #[tokio::test]
    async fn test_parse_issue_id_invalid() {
        assert!(parse_issue_id("bad").is_err());
    }

    #[actix_web::test]
    async fn test_list_issues_requires_auth() {
        let db_config = DatabaseConfig {
            url: "sqlite::memory:".to_string(), max_connections: 1, min_connections: 1, ..Default::default()
        };
        let database = Database::new(db_config).await.unwrap();
        database.apply_sqlite_pragmas().await.unwrap();
        sourcelab_migration::run_migrations(database.connection()).await.unwrap();
        let config = ServerConfig { public_url: "http://localhost:8080".to_string(), allowed_origins: vec!["http://localhost:8080".to_string()], ..Default::default() };
        let state = AppState::new(Arc::new(database), config, None);
        let app = test::init_service(
            App::new().app_data(web::Data::new(state)).configure(routes::configure)
        ).await;
        let req = test::TestRequest::get()
            .uri("/api/v1/repos/00000000-0000-0000-0000-000000000000/issues")
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 401);
    }

    #[actix_web::test]
    async fn test_list_user_issues_requires_auth() {
        let db_config = DatabaseConfig {
            url: "sqlite::memory:".to_string(), max_connections: 1, min_connections: 1, ..Default::default()
        };
        let database = Database::new(db_config).await.unwrap();
        database.apply_sqlite_pragmas().await.unwrap();
        sourcelab_migration::run_migrations(database.connection()).await.unwrap();
        let config = ServerConfig { public_url: "http://localhost:8080".to_string(), allowed_origins: vec!["http://localhost:8080".to_string()], ..Default::default() };
        let state = AppState::new(Arc::new(database), config, None);
        let app = test::init_service(
            App::new().app_data(web::Data::new(state)).configure(routes::configure)
        ).await;
        let req = test::TestRequest::get().uri("/api/v1/user/issues").to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 401);
    }

    #[actix_web::test]
    async fn test_create_issue_requires_csrf() {
        let db_config = DatabaseConfig {
            url: "sqlite::memory:".to_string(), max_connections: 1, min_connections: 1, ..Default::default()
        };
        let database = Database::new(db_config).await.unwrap();
        database.apply_sqlite_pragmas().await.unwrap();
        sourcelab_migration::run_migrations(database.connection()).await.unwrap();
        let config = ServerConfig {
            public_url: "http://localhost:8080".to_string(),
            allowed_origins: vec!["http://localhost:8080".to_string()],
            ..Default::default()
        };
        let state = AppState::new(Arc::new(database), config, None);
        let app = test::init_service(
            App::new().app_data(web::Data::new(state)).configure(routes::configure)
        ).await;

        let body = serde_json::json!({"username": "issueuser", "email": "issueuser@test.com", "password": "testpassword123"});
        let req = test::TestRequest::post().uri("/api/v1/auth/register")
            .insert_header(("Origin", "http://localhost:8080")).set_json(&body).to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 201);
        let all_cookies: Vec<String> = resp.headers().get_all("set-cookie")
            .filter_map(|v| v.to_str().ok().map(|s| s.to_string())).collect();
        let session = all_cookies.iter().find(|c| c.contains("sourcelab_session")).unwrap()
            .split(';').next().unwrap().split_once('=').unwrap().1.to_string();

        // POST without CSRF
        let issue_body = serde_json::json!({"title": "Test Issue", "body": "Test body"});
        let req = test::TestRequest::post()
            .uri("/api/v1/repos/00000000-0000-0000-0000-000000000001/issues")
            .insert_header(("Origin", "http://localhost:8080"))
            .cookie(actix_web::cookie::Cookie::new("sourcelab_session", session))
            .set_json(&issue_body).to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 403);
    }

    #[actix_web::test]
    async fn test_create_issue_invalid_repo_id() {
        let db_config = DatabaseConfig {
            url: "sqlite::memory:".to_string(), max_connections: 1, min_connections: 1, ..Default::default()
        };
        let database = Database::new(db_config).await.unwrap();
        database.apply_sqlite_pragmas().await.unwrap();
        sourcelab_migration::run_migrations(database.connection()).await.unwrap();
        let config = ServerConfig {
            public_url: "http://localhost:8080".to_string(),
            allowed_origins: vec!["http://localhost:8080".to_string()],
            ..Default::default()
        };
        let state = AppState::new(Arc::new(database), config, None);
        let app = test::init_service(
            App::new().app_data(web::Data::new(state)).configure(routes::configure)
        ).await;

        let body = serde_json::json!({"username": "issueuser2", "email": "issueuser2@test.com", "password": "testpassword123"});
        let req = test::TestRequest::post().uri("/api/v1/auth/register")
            .insert_header(("Origin", "http://localhost:8080")).set_json(&body).to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 201);
        let all_cookies: Vec<String> = resp.headers().get_all("set-cookie")
            .filter_map(|v| v.to_str().ok().map(|s| s.to_string())).collect();
        let session = all_cookies.iter().find(|c| c.contains("sourcelab_session")).unwrap()
            .split(';').next().unwrap().split_once('=').unwrap().1.to_string();
        let csrf = all_cookies.iter().find(|c| c.contains("sourcelab_csrf")).unwrap()
            .split(';').next().unwrap().split_once('=').unwrap().1.to_string();

        // Invalid repo ID in path
        let issue_body = serde_json::json!({"title": "Test Issue", "body": "Test body"});
        let req = test::TestRequest::post()
            .uri("/api/v1/repos/invalid-repo/issues")
            .insert_header(("Origin", "http://localhost:8080"))
            .insert_header(("X-CSRF-Token", csrf))
            .cookie(actix_web::cookie::Cookie::new("sourcelab_session", session))
            .set_json(&issue_body).to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 422);
    }

    #[actix_web::test]
    async fn test_get_issue_invalid_id() {
        let db_config = DatabaseConfig {
            url: "sqlite::memory:".to_string(), max_connections: 1, min_connections: 1, ..Default::default()
        };
        let database = Database::new(db_config).await.unwrap();
        database.apply_sqlite_pragmas().await.unwrap();
        sourcelab_migration::run_migrations(database.connection()).await.unwrap();
        let config = ServerConfig {
            public_url: "http://localhost:8080".to_string(),
            allowed_origins: vec!["http://localhost:8080".to_string()],
            ..Default::default()
        };
        let state = AppState::new(Arc::new(database), config, None);
        let app = test::init_service(
            App::new().app_data(web::Data::new(state)).configure(routes::configure)
        ).await;

        let body = serde_json::json!({"username": "getuser", "email": "getuser@test.com", "password": "testpassword123"});
        let req = test::TestRequest::post().uri("/api/v1/auth/register")
            .insert_header(("Origin", "http://localhost:8080")).set_json(&body).to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 201);
        let all_cookies: Vec<String> = resp.headers().get_all("set-cookie")
            .filter_map(|v| v.to_str().ok().map(|s| s.to_string())).collect();
        let session = all_cookies.iter().find(|c| c.contains("sourcelab_session")).unwrap()
            .split(';').next().unwrap().split_once('=').unwrap().1.to_string();

        // Valid repo ID, non-existent issue ID
        let req = test::TestRequest::get()
            .uri("/api/v1/repos/00000000-0000-0000-0000-000000000001/issues/00000000-0000-0000-0000-000000009999")
            .cookie(actix_web::cookie::Cookie::new("sourcelab_session", session))
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 404);
    }

    #[actix_web::test]
    async fn test_list_user_issues_success_empty() {
        let db_config = DatabaseConfig {
            url: "sqlite::memory:".to_string(), max_connections: 1, min_connections: 1, ..Default::default()
        };
        let database = Database::new(db_config).await.unwrap();
        database.apply_sqlite_pragmas().await.unwrap();
        sourcelab_migration::run_migrations(database.connection()).await.unwrap();
        let config = ServerConfig {
            public_url: "http://localhost:8080".to_string(),
            allowed_origins: vec!["http://localhost:8080".to_string()],
            ..Default::default()
        };
        let state = AppState::new(Arc::new(database), config, None);
        let app = test::init_service(
            App::new().app_data(web::Data::new(state)).configure(routes::configure)
        ).await;

        let body = serde_json::json!({"username": "listuser", "email": "listuser@test.com", "password": "testpassword123"});
        let req = test::TestRequest::post().uri("/api/v1/auth/register")
            .insert_header(("Origin", "http://localhost:8080")).set_json(&body).to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 201);
        let all_cookies: Vec<String> = resp.headers().get_all("set-cookie")
            .filter_map(|v| v.to_str().ok().map(|s| s.to_string())).collect();
        let session = all_cookies.iter().find(|c| c.contains("sourcelab_session")).unwrap()
            .split(';').next().unwrap().split_once('=').unwrap().1.to_string();

        let req = test::TestRequest::get()
            .uri("/api/v1/user/issues")
            .cookie(actix_web::cookie::Cookie::new("sourcelab_session", session))
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 200);
        let body: serde_json::Value = test::read_body_json(resp).await;
        assert_eq!(body, serde_json::json!([]), "expected empty issue list");
    }

    #[actix_web::test]
    async fn test_delete_issue_requires_csrf() {
        let db_config = DatabaseConfig {
            url: "sqlite::memory:".to_string(), max_connections: 1, min_connections: 1, ..Default::default()
        };
        let database = Database::new(db_config).await.unwrap();
        database.apply_sqlite_pragmas().await.unwrap();
        sourcelab_migration::run_migrations(database.connection()).await.unwrap();
        let config = ServerConfig {
            public_url: "http://localhost:8080".to_string(),
            allowed_origins: vec!["http://localhost:8080".to_string()],
            ..Default::default()
        };
        let state = AppState::new(Arc::new(database), config, None);
        let app = test::init_service(
            App::new().app_data(web::Data::new(state)).configure(routes::configure)
        ).await;

        let body = serde_json::json!({"username": "deluser", "email": "deluser@test.com", "password": "testpassword123"});
        let req = test::TestRequest::post().uri("/api/v1/auth/register")
            .insert_header(("Origin", "http://localhost:8080")).set_json(&body).to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 201);
        let all_cookies: Vec<String> = resp.headers().get_all("set-cookie")
            .filter_map(|v| v.to_str().ok().map(|s| s.to_string())).collect();
        let session = all_cookies.iter().find(|c| c.contains("sourcelab_session")).unwrap()
            .split(';').next().unwrap().split_once('=').unwrap().1.to_string();

        // DELETE without CSRF
        let req = test::TestRequest::delete()
            .uri("/api/v1/repos/00000000-0000-0000-0000-000000000001/issues/00000000-0000-0000-0000-000000009999")
            .insert_header(("Origin", "http://localhost:8080"))
            .cookie(actix_web::cookie::Cookie::new("sourcelab_session", session))
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 403);
    }

    #[actix_web::test]
    async fn test_update_issue_requires_csrf() {
        let db_config = DatabaseConfig {
            url: "sqlite::memory:".to_string(), max_connections: 1, min_connections: 1, ..Default::default()
        };
        let database = Database::new(db_config).await.unwrap();
        database.apply_sqlite_pragmas().await.unwrap();
        sourcelab_migration::run_migrations(database.connection()).await.unwrap();
        let config = ServerConfig {
            public_url: "http://localhost:8080".to_string(),
            allowed_origins: vec!["http://localhost:8080".to_string()],
            ..Default::default()
        };
        let state = AppState::new(Arc::new(database), config, None);
        let app = test::init_service(
            App::new().app_data(web::Data::new(state)).configure(routes::configure)
        ).await;

        let body = serde_json::json!({"username": "upduser", "email": "upduser@test.com", "password": "testpassword123"});
        let req = test::TestRequest::post().uri("/api/v1/auth/register")
            .insert_header(("Origin", "http://localhost:8080")).set_json(&body).to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 201);
        let all_cookies: Vec<String> = resp.headers().get_all("set-cookie")
            .filter_map(|v| v.to_str().ok().map(|s| s.to_string())).collect();
        let session = all_cookies.iter().find(|c| c.contains("sourcelab_session")).unwrap()
            .split(';').next().unwrap().split_once('=').unwrap().1.to_string();

        // PATCH without CSRF
        let update_body = serde_json::json!({"title": "Updated", "body": "Updated body", "state": "open"});
        let req = test::TestRequest::patch()
            .uri("/api/v1/repos/00000000-0000-0000-0000-000000000001/issues/00000000-0000-0000-0000-000000009999")
            .insert_header(("Origin", "http://localhost:8080"))
            .cookie(actix_web::cookie::Cookie::new("sourcelab_session", session))
            .set_json(&update_body).to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 403);
    }

    #[actix_web::test]
    async fn test_close_issue_requires_csrf() {
        let db_config = DatabaseConfig {
            url: "sqlite::memory:".to_string(), max_connections: 1, min_connections: 1, ..Default::default()
        };
        let database = Database::new(db_config).await.unwrap();
        database.apply_sqlite_pragmas().await.unwrap();
        sourcelab_migration::run_migrations(database.connection()).await.unwrap();
        let config = ServerConfig {
            public_url: "http://localhost:8080".to_string(),
            allowed_origins: vec!["http://localhost:8080".to_string()],
            ..Default::default()
        };
        let state = AppState::new(Arc::new(database), config, None);
        let app = test::init_service(
            App::new().app_data(web::Data::new(state)).configure(routes::configure)
        ).await;

        let body = serde_json::json!({"username": "closeuser", "email": "closeuser@test.com", "password": "testpassword123"});
        let req = test::TestRequest::post().uri("/api/v1/auth/register")
            .insert_header(("Origin", "http://localhost:8080")).set_json(&body).to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 201);
        let all_cookies: Vec<String> = resp.headers().get_all("set-cookie")
            .filter_map(|v| v.to_str().ok().map(|s| s.to_string())).collect();
        let session = all_cookies.iter().find(|c| c.contains("sourcelab_session")).unwrap()
            .split(';').next().unwrap().split_once('=').unwrap().1.to_string();

        // POST close without CSRF
        let req = test::TestRequest::post()
            .uri("/api/v1/repos/00000000-0000-0000-0000-000000000001/issues/00000000-0000-0000-0000-000000009999/close")
            .insert_header(("Origin", "http://localhost:8080"))
            .cookie(actix_web::cookie::Cookie::new("sourcelab_session", session))
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 403);
    }
}
