//! HTTP handlers for issue comments.

use actix_web::{HttpResponse, delete, get, patch, post, web};
use serde::{Deserialize, Serialize};
use sourcelab_domain::{CommentId, IssueId};
use std::str::FromStr;
use utoipa::ToSchema;

use crate::error::AppError;
use crate::state::AppState;

/// Request body for creating a comment.
#[derive(Debug, Deserialize, Serialize, ToSchema)]
pub struct CreateCommentRequest {
    /// Comment body (markdown).
    pub body: String,
    /// Author user ID.
    pub author_id: String,
}

/// Request body for updating a comment.
#[derive(Debug, Deserialize, Serialize, ToSchema)]
pub struct UpdateCommentRequest {
    /// Updated comment body.
    pub body: String,
}

/// List comments for an issue.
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
        (status = 404, description = "Issue not found"),
        (status = 500, description = "Internal server error")
    )
)]
#[get("/api/v1/issues/{issue_id}/comments")]
pub async fn list_comments(
    state: web::Data<AppState>,
    path: web::Path<String>,
    query: web::Query<sourcelab_domain::pagination::PaginationParams>,
) -> Result<HttpResponse, AppError> {
    let issue_id = IssueId::from_str(&path.into_inner())
        .map_err(|e| sourcelab_domain::DomainError::InvalidOperation(e.to_string()))?;
    let params = query.into_inner();

    let comment_repo = sourcelab_database::IssueCommentRepository::new(state.database.connection());
    let comments = comment_repo
        .list_by_issue(issue_id)
        .await
        .map_err(|e| sourcelab_domain::DomainError::Internal(e.to_string()))?;

    // Apply pagination
    let (limit, offset) = params.limit_and_offset();
    let total = comments.len() as u64;
    let page = params.page.max(1);
    let per_page = params.per_page.clamp(1, 100);
    let items: Vec<_> = comments
        .into_iter()
        .skip(offset as usize)
        .take(limit as usize)
        .collect();

    let response =
        sourcelab_domain::pagination::PaginatedResponse::new(items, total, page, per_page);
    Ok(HttpResponse::Ok().json(response))
}

/// Create a new comment on an issue.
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
        (status = 400, description = "Invalid request"),
        (status = 404, description = "Issue not found"),
        (status = 500, description = "Internal server error")
    )
)]
#[post("/api/v1/issues/{issue_id}/comments")]
pub async fn create_comment(
    state: web::Data<AppState>,
    path: web::Path<String>,
    body: web::Json<CreateCommentRequest>,
) -> Result<HttpResponse, AppError> {
    let issue_id = IssueId::from_str(&path.into_inner())
        .map_err(|e| sourcelab_domain::DomainError::InvalidOperation(e.to_string()))?;
    let req = body.into_inner();

    if req.body.is_empty() {
        return Err(sourcelab_domain::DomainError::InvalidOperation(
            "comment body must not be empty".to_string(),
        )
        .into());
    }

    let author_id = sourcelab_domain::UserId::from_str(&req.author_id)
        .map_err(|e| sourcelab_domain::DomainError::InvalidOperation(e.to_string()))?;

    let comment_repo = sourcelab_database::IssueCommentRepository::new(state.database.connection());
    let comment = comment_repo
        .create(issue_id, author_id, &req.body)
        .await
        .map_err(|e| sourcelab_domain::DomainError::Internal(e.to_string()))?;
    Ok(HttpResponse::Created().json(comment))
}

/// Get a comment by ID.
#[utoipa::path(
    get,
    path = "/api/v1/comments/{comment_id}",
    tag = "comments",
    params(
        ("comment_id" = String, Path, description = "Comment ID")
    ),
    responses(
        (status = 200, description = "Comment found"),
        (status = 404, description = "Comment not found"),
        (status = 500, description = "Internal server error")
    )
)]
#[get("/api/v1/comments/{comment_id}")]
pub async fn get_comment(
    state: web::Data<AppState>,
    path: web::Path<String>,
) -> Result<HttpResponse, AppError> {
    let comment_id = CommentId::from_str(&path.into_inner())
        .map_err(|e| sourcelab_domain::DomainError::InvalidOperation(e.to_string()))?;
    let comment_repo = sourcelab_database::IssueCommentRepository::new(state.database.connection());
    let comment = comment_repo
        .find_by_id(comment_id)
        .await
        .map_err(|e| sourcelab_domain::DomainError::Internal(e.to_string()))?
        .ok_or_else(|| {
            sourcelab_domain::DomainError::NotFound(format!("comment {comment_id:?}"))
        })?;
    Ok(HttpResponse::Ok().json(comment))
}

/// Update a comment's body.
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
        (status = 404, description = "Comment not found"),
        (status = 500, description = "Internal server error")
    )
)]
#[patch("/api/v1/comments/{comment_id}")]
pub async fn update_comment(
    state: web::Data<AppState>,
    path: web::Path<String>,
    body: web::Json<UpdateCommentRequest>,
) -> Result<HttpResponse, AppError> {
    let comment_id = CommentId::from_str(&path.into_inner())
        .map_err(|e| sourcelab_domain::DomainError::InvalidOperation(e.to_string()))?;
    let req = body.into_inner();

    let comment_repo = sourcelab_database::IssueCommentRepository::new(state.database.connection());
    let comment = comment_repo
        .update(comment_id, &req.body)
        .await
        .map_err(|e| sourcelab_domain::DomainError::Internal(e.to_string()))?;
    Ok(HttpResponse::Ok().json(comment))
}

/// Delete a comment.
#[utoipa::path(
    delete,
    path = "/api/v1/comments/{comment_id}",
    tag = "comments",
    params(
        ("comment_id" = String, Path, description = "Comment ID")
    ),
    responses(
        (status = 204, description = "Comment deleted"),
        (status = 404, description = "Comment not found"),
        (status = 500, description = "Internal server error")
    )
)]
#[delete("/api/v1/comments/{comment_id}")]
pub async fn delete_comment(
    state: web::Data<AppState>,
    path: web::Path<String>,
) -> Result<HttpResponse, AppError> {
    let comment_id = CommentId::from_str(&path.into_inner())
        .map_err(|e| sourcelab_domain::DomainError::InvalidOperation(e.to_string()))?;
    let comment_repo = sourcelab_database::IssueCommentRepository::new(state.database.connection());
    comment_repo
        .delete(comment_id)
        .await
        .map_err(|e| sourcelab_domain::DomainError::Internal(e.to_string()))?;
    Ok(HttpResponse::NoContent().finish())
}
