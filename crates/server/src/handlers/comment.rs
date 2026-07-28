//! HTTP handlers for issue comments.
//!
//! All handlers authenticate via session cookie and delegate to `CommentService`
//! which enforces permission checks.

use actix_web::{HttpResponse, delete, get, patch, post, web};
use serde::{Deserialize, Serialize};
use sourcelab_domain::{CommentId, DomainError, IssueComment, IssueId};
use utoipa::ToSchema;

use crate::{error::AppError, services::CommentService, state::AppState};

/// Request body for creating a comment.
#[derive(Debug, Deserialize, Serialize, ToSchema)]
pub struct CreateCommentRequest {
    /// Comment body (markdown).
    pub body: String,
}

/// Request body for updating a comment.
#[derive(Debug, Deserialize, Serialize, ToSchema)]
pub struct UpdateCommentRequest {
    /// Updated comment body.
    pub body: String,
}

/// Comment response DTO.
#[derive(Debug, Serialize, ToSchema)]
pub struct CommentResponse {
    pub id: String,
    pub issue_id: String,
    pub body: String,
    pub created_at: String,
}

impl From<IssueComment> for CommentResponse {
    fn from(c: IssueComment) -> Self {
        Self {
            id: c.id.as_uuid().to_string(),
            issue_id: c.issue_id.as_uuid().to_string(),
            body: c.body,
            created_at: c.created_at.to_rfc3339(),
        }
    }
}

/// List comments for an issue.
///
/// Requires ViewRepository permission.
/// Requires a valid session cookie.
#[utoipa::path(
    get,
    path = "/api/v1/issues/{issue_id}/comments",
    tag = "comments",
    params(
        ("issue_id" = String, Path, description = "Issue ID"),
        ("page" = Option<u64>, Query, description = "Page number"),
        ("per_page" = Option<u64>, Query, description = "Items per page")
    ),
    responses(
        (status = 200, description = "Comments listed"),
        (status = 401, description = "Not authenticated"),
        (status = 403, description = "Not authorized"),
        (status = 404, description = "Issue not found")
    )
)]
#[get("/api/v1/issues/{issue_id}/comments")]
pub async fn list_comments(
    state: web::Data<AppState>,
    path: web::Path<String>,
    query: web::Query<sourcelab_domain::pagination::PaginationParams>,
    req: actix_web::HttpRequest,
) -> Result<HttpResponse, AppError> {
    let caller_id = state.authorize_request(&req).await?;
    let issue_id = parse_issue_id(&path)?;
    let params = query.into_inner();

    let service = CommentService::new(&state.database);
    let comments = service.list_by_issue(issue_id, caller_id).await?;

    // Apply pagination
    let (limit, offset) = params.limit_and_offset();
    let total = comments.len() as u64;
    let page = params.page.max(1);
    let per_page = params.per_page.clamp(1, 100);
    let items: Vec<CommentResponse> = comments
        .into_iter()
        .skip(offset as usize)
        .take(limit as usize)
        .map(CommentResponse::from)
        .collect();

    let response =
        sourcelab_domain::pagination::PaginatedResponse::new(items, total, page, per_page);
    Ok(HttpResponse::Ok().json(response))
}

/// Create a new comment on an issue.
///
/// Requires CommentOnIssue permission.
/// Requires a valid session cookie.
#[utoipa::path(
    post,
    path = "/api/v1/issues/{issue_id}/comments",
    tag = "comments",
    params(
        ("issue_id" = String, Path, description = "Issue ID")
    ),
    request_body = CreateCommentRequest,
    responses(
        (status = 201, description = "Comment created"),
        (status = 401, description = "Not authenticated"),
        (status = 403, description = "Not authorized"),
        (status = 404, description = "Issue not found"),
        (status = 422, description = "Validation error")
    )
)]
#[post("/api/v1/issues/{issue_id}/comments")]
pub async fn create_comment(
    state: web::Data<AppState>,
    path: web::Path<String>,
    body: web::Json<CreateCommentRequest>,
    req: actix_web::HttpRequest,
) -> Result<HttpResponse, AppError> {
    let caller_id = state.authorize_request(&req).await?;
    let issue_id = parse_issue_id(&path)?;

    let service = CommentService::new(&state.database);
    let comment = service.create(issue_id, caller_id, &body.body).await?;

    Ok(HttpResponse::Created().json(CommentResponse::from(comment)))
}

/// Get a comment by ID.
///
/// Requires ViewRepository permission.
/// Requires a valid session cookie.
#[utoipa::path(
    get,
    path = "/api/v1/comments/{comment_id}",
    tag = "comments",
    params(
        ("comment_id" = String, Path, description = "Comment ID")
    ),
    responses(
        (status = 200, description = "Comment found"),
        (status = 401, description = "Not authenticated"),
        (status = 403, description = "Not authorized"),
        (status = 404, description = "Not found")
    )
)]
#[get("/api/v1/comments/{comment_id}")]
pub async fn get_comment(
    state: web::Data<AppState>,
    path: web::Path<String>,
    req: actix_web::HttpRequest,
) -> Result<HttpResponse, AppError> {
    let caller_id = state.authorize_request(&req).await?;
    let comment_id = parse_comment_id(&path)?;

    let service = CommentService::new(&state.database);
    let comment = service.get(comment_id, caller_id).await?;

    Ok(HttpResponse::Ok().json(CommentResponse::from(comment)))
}

/// Update a comment's body.
///
/// Requires author or AdministerRepository permission.
/// Requires a valid session cookie.
#[utoipa::path(
    patch,
    path = "/api/v1/comments/{comment_id}",
    tag = "comments",
    params(
        ("comment_id" = String, Path, description = "Comment ID")
    ),
    request_body = UpdateCommentRequest,
    responses(
        (status = 200, description = "Comment updated"),
        (status = 401, description = "Not authenticated"),
        (status = 403, description = "Not authorized"),
        (status = 404, description = "Not found"),
        (status = 422, description = "Validation error")
    )
)]
#[patch("/api/v1/comments/{comment_id}")]
pub async fn update_comment(
    state: web::Data<AppState>,
    path: web::Path<String>,
    body: web::Json<UpdateCommentRequest>,
    req: actix_web::HttpRequest,
) -> Result<HttpResponse, AppError> {
    let caller_id = state.authorize_request(&req).await?;
    let comment_id = parse_comment_id(&path)?;

    let service = CommentService::new(&state.database);
    let comment = service.update(comment_id, &body.body, caller_id).await?;

    Ok(HttpResponse::Ok().json(CommentResponse::from(comment)))
}

/// Delete a comment.
///
/// Requires author or AdministerRepository permission.
/// Requires a valid session cookie.
#[utoipa::path(
    delete,
    path = "/api/v1/comments/{comment_id}",
    tag = "comments",
    params(
        ("comment_id" = String, Path, description = "Comment ID")
    ),
    responses(
        (status = 204, description = "Comment deleted"),
        (status = 401, description = "Not authenticated"),
        (status = 403, description = "Not authorized"),
        (status = 404, description = "Not found")
    )
)]
#[delete("/api/v1/comments/{comment_id}")]
pub async fn delete_comment(
    state: web::Data<AppState>,
    path: web::Path<String>,
    req: actix_web::HttpRequest,
) -> Result<HttpResponse, AppError> {
    let caller_id = state.authorize_request(&req).await?;
    let comment_id = parse_comment_id(&path)?;

    let service = CommentService::new(&state.database);
    service.delete(comment_id, caller_id).await?;

    Ok(HttpResponse::NoContent().finish())
}

/// Parse issue ID from path parameter.
fn parse_issue_id(path: &str) -> Result<IssueId, AppError> {
    let uuid = uuid::Uuid::parse_str(path)
        .map_err(|_| DomainError::InvalidOperation("invalid issue ID".to_string()))?;
    Ok(IssueId::from_uuid(uuid))
}

/// Parse comment ID from path parameter.
fn parse_comment_id(path: &str) -> Result<CommentId, AppError> {
    let uuid = uuid::Uuid::parse_str(path)
        .map_err(|_| DomainError::InvalidOperation("invalid comment ID".to_string()))?;
    Ok(CommentId::from_uuid(uuid))
}

#[cfg(test)]
mod tests {
    use super::*;
    use actix_web::{App, test};
    use std::sync::Arc;
    use sourcelab_database::{Database, DatabaseConfig};
    use crate::{ServerConfig, routes};

    #[tokio::test]
    async fn test_parse_issue_id_valid() {
        assert!(parse_issue_id("00000000-0000-0000-0000-000000000001").is_ok());
    }

    #[tokio::test]
    async fn test_parse_issue_id_invalid() {
        assert!(parse_issue_id("bad").is_err());
    }

    #[tokio::test]
    async fn test_parse_comment_id_valid() {
        assert!(parse_comment_id("00000000-0000-0000-0000-000000000002").is_ok());
    }

    #[tokio::test]
    async fn test_parse_comment_id_invalid() {
        assert!(parse_comment_id("bad").is_err());
    }

    #[actix_web::test]
    async fn test_list_comments_requires_auth() {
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
            .uri("/api/v1/issues/00000000-0000-0000-0000-000000000000/comments")
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 401);
    }

    #[actix_web::test]
    async fn test_create_comment_requires_csrf() {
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

        let body = serde_json::json!({"username": "commentuser", "email": "commentuser@test.com", "password": "testpassword123"});
        let req = test::TestRequest::post().uri("/api/v1/auth/register")
            .insert_header(("Origin", "http://localhost:8080")).set_json(&body).to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 201);
        let all_cookies: Vec<String> = resp.headers().get_all("set-cookie")
            .filter_map(|v| v.to_str().ok().map(|s| s.to_string())).collect();
        let session = all_cookies.iter().find(|c| c.contains("sourcelab_session")).unwrap()
            .split(';').next().unwrap().split_once('=').unwrap().1.to_string();

        let comment_body = serde_json::json!({"body": "A test comment"});
        let req = test::TestRequest::post()
            .uri("/api/v1/issues/00000000-0000-0000-0000-000000000001/comments")
            .insert_header(("Origin", "http://localhost:8080"))
            .cookie(actix_web::cookie::Cookie::new("sourcelab_session", session))
            .set_json(&comment_body).to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 403);
    }

    #[actix_web::test]
    async fn test_get_comment_invalid_id() {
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

        let body = serde_json::json!({"username": "getcuser", "email": "getcuser@test.com", "password": "testpassword123"});
        let req = test::TestRequest::post().uri("/api/v1/auth/register")
            .insert_header(("Origin", "http://localhost:8080")).set_json(&body).to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 201);
        let all_cookies: Vec<String> = resp.headers().get_all("set-cookie")
            .filter_map(|v| v.to_str().ok().map(|s| s.to_string())).collect();
        let session = all_cookies.iter().find(|c| c.contains("sourcelab_session")).unwrap()
            .split(';').next().unwrap().split_once('=').unwrap().1.to_string();

        // Non-existent comment ID
        let req = test::TestRequest::get()
            .uri("/api/v1/comments/00000000-0000-0000-0000-000000009999")
            .cookie(actix_web::cookie::Cookie::new("sourcelab_session", session))
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 404);
    }

    #[actix_web::test]
    async fn test_delete_comment_requires_csrf() {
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

        let body = serde_json::json!({"username": "delcuser", "email": "delcuser@test.com", "password": "testpassword123"});
        let req = test::TestRequest::post().uri("/api/v1/auth/register")
            .insert_header(("Origin", "http://localhost:8080")).set_json(&body).to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 201);
        let all_cookies: Vec<String> = resp.headers().get_all("set-cookie")
            .filter_map(|v| v.to_str().ok().map(|s| s.to_string())).collect();
        let session = all_cookies.iter().find(|c| c.contains("sourcelab_session")).unwrap()
            .split(';').next().unwrap().split_once('=').unwrap().1.to_string();

        let req = test::TestRequest::delete()
            .uri("/api/v1/comments/00000000-0000-0000-0000-000000009999")
            .insert_header(("Origin", "http://localhost:8080"))
            .cookie(actix_web::cookie::Cookie::new("sourcelab_session", session))
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 403);
    }

    #[actix_web::test]
    async fn test_update_comment_requires_csrf() {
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

        let body = serde_json::json!({"username": "updcuser", "email": "updcuser@test.com", "password": "testpassword123"});
        let req = test::TestRequest::post().uri("/api/v1/auth/register")
            .insert_header(("Origin", "http://localhost:8080")).set_json(&body).to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 201);
        let all_cookies: Vec<String> = resp.headers().get_all("set-cookie")
            .filter_map(|v| v.to_str().ok().map(|s| s.to_string())).collect();
        let session = all_cookies.iter().find(|c| c.contains("sourcelab_session")).unwrap()
            .split(';').next().unwrap().split_once('=').unwrap().1.to_string();

        let update_body = serde_json::json!({"body": "Updated comment"});
        let req = test::TestRequest::patch()
            .uri("/api/v1/comments/00000000-0000-0000-0000-000000009999")
            .insert_header(("Origin", "http://localhost:8080"))
            .cookie(actix_web::cookie::Cookie::new("sourcelab_session", session))
            .set_json(&update_body).to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 403);
    }
}
