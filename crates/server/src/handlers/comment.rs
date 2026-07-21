//! HTTP handlers for issue comments.
//!
//! All handlers extract `X-User-Id` and delegate to `CommentService`
//! which enforces permission checks.

use actix_web::{HttpResponse, delete, get, patch, post, web};
use serde::{Deserialize, Serialize};
use sourcelab_domain::{CommentId, DomainError, IssueComment, IssueId, UserId};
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
    pub author_id: String,
    pub body: String,
    pub created_at: String,
}

impl From<IssueComment> for CommentResponse {
    fn from(c: IssueComment) -> Self {
        Self {
            id: c.id.as_uuid().to_string(),
            issue_id: c.issue_id.as_uuid().to_string(),
            author_id: c.author_id.as_uuid().to_string(),
            body: c.body,
            created_at: c.created_at.to_rfc3339(),
        }
    }
}

/// List comments for an issue.
///
/// Requires ViewRepository permission.
/// Requires `X-User-Id` header.
#[utoipa::path(
    get,
    path = "/api/v1/issues/{issue_id}/comments",
    tag = "comments",
    params(
        ("issue_id" = String, Path, description = "Issue ID"),
        ("page" = Option<u64>, Query, description = "Page number"),
        ("per_page" = Option<u64>, Query, description = "Items per page"),
        ("X-User-Id" = String, Header, description = "Current user ID")
    ),
    responses(
        (status = 200, description = "Comments listed"),
        (status = 401, description = "Missing user ID"),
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
    let caller_id = extract_user_id(&req)?;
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

    let response = sourcelab_domain::pagination::PaginatedResponse::new(items, total, page, per_page);
    Ok(HttpResponse::Ok().json(response))
}

/// Create a new comment on an issue.
///
/// Requires CommentOnIssue permission.
/// Requires `X-User-Id` header.
#[utoipa::path(
    post,
    path = "/api/v1/issues/{issue_id}/comments",
    tag = "comments",
    params(
        ("issue_id" = String, Path, description = "Issue ID"),
        ("X-User-Id" = String, Header, description = "Current user ID")
    ),
    request_body = CreateCommentRequest,
    responses(
        (status = 201, description = "Comment created"),
        (status = 401, description = "Missing user ID"),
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
    let caller_id = extract_user_id(&req)?;
    let issue_id = parse_issue_id(&path)?;

    let service = CommentService::new(&state.database);
    let comment = service
        .create(issue_id, caller_id, &body.body)
        .await?;

    Ok(HttpResponse::Created().json(CommentResponse::from(comment)))
}

/// Get a comment by ID.
///
/// Requires ViewRepository permission.
/// Requires `X-User-Id` header.
#[utoipa::path(
    get,
    path = "/api/v1/comments/{comment_id}",
    tag = "comments",
    params(
        ("comment_id" = String, Path, description = "Comment ID"),
        ("X-User-Id" = String, Header, description = "Current user ID")
    ),
    responses(
        (status = 200, description = "Comment found"),
        (status = 401, description = "Missing user ID"),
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
    let caller_id = extract_user_id(&req)?;
    let comment_id = parse_comment_id(&path)?;

    let service = CommentService::new(&state.database);
    let comment = service.get(comment_id, caller_id).await?;

    Ok(HttpResponse::Ok().json(CommentResponse::from(comment)))
}

/// Update a comment's body.
///
/// Requires author or AdministerRepository permission.
/// Requires `X-User-Id` header.
#[utoipa::path(
    patch,
    path = "/api/v1/comments/{comment_id}",
    tag = "comments",
    params(
        ("comment_id" = String, Path, description = "Comment ID"),
        ("X-User-Id" = String, Header, description = "Current user ID")
    ),
    request_body = UpdateCommentRequest,
    responses(
        (status = 200, description = "Comment updated"),
        (status = 401, description = "Missing user ID"),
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
    let caller_id = extract_user_id(&req)?;
    let comment_id = parse_comment_id(&path)?;

    let service = CommentService::new(&state.database);
    let comment = service
        .update(comment_id, &body.body, caller_id)
        .await?;

    Ok(HttpResponse::Ok().json(CommentResponse::from(comment)))
}

/// Delete a comment.
///
/// Requires author or AdministerRepository permission.
/// Requires `X-User-Id` header.
#[utoipa::path(
    delete,
    path = "/api/v1/comments/{comment_id}",
    tag = "comments",
    params(
        ("comment_id" = String, Path, description = "Comment ID"),
        ("X-User-Id" = String, Header, description = "Current user ID")
    ),
    responses(
        (status = 204, description = "Comment deleted"),
        (status = 401, description = "Missing user ID"),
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
    let caller_id = extract_user_id(&req)?;
    let comment_id = parse_comment_id(&path)?;

    let service = CommentService::new(&state.database);
    service.delete(comment_id, caller_id).await?;

    Ok(HttpResponse::NoContent().finish())
}

/// Extract user ID from the X-User-Id header.
fn extract_user_id(req: &actix_web::HttpRequest) -> Result<UserId, AppError> {
    let header_value = req
        .headers()
        .get("X-User-Id")
        .ok_or_else(|| DomainError::InvalidOperation("missing X-User-Id header".to_string()))?
        .to_str()
        .map_err(|_| DomainError::InvalidOperation("invalid X-User-Id header".to_string()))?;

    let uuid = uuid::Uuid::parse_str(header_value)
        .map_err(|_| DomainError::InvalidOperation("invalid X-User-Id format".to_string()))?;

    Ok(UserId::from_uuid(uuid))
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
