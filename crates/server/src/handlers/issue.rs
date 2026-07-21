//! HTTP handlers for issues.

use actix_web::{HttpResponse, delete, get, patch, post, web};
use serde::{Deserialize, Serialize};
use sourcelab_domain::{IssueId, IssueState, RepositoryId};
use std::str::FromStr;
use utoipa::ToSchema;

use crate::error::AppError;
use crate::state::AppState;

/// Request body for creating an issue.
#[derive(Debug, Deserialize, Serialize, ToSchema)]
pub struct CreateIssueRequest {
    /// Issue title.
    pub title: String,
    /// Issue body (markdown).
    pub body: String,
    /// Author user ID.
    pub author_id: String,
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

/// List issues for a repository.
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
        (status = 404, description = "Repository not found"),
        (status = 500, description = "Internal server error")
    )
)]
#[get("/api/v1/repos/{repo_id}/issues")]
pub async fn list_issues(
    state: web::Data<AppState>,
    path: web::Path<String>,
    query: web::Query<sourcelab_domain::pagination::IssueFilterParams>,
) -> Result<HttpResponse, AppError> {
    let repo_id = RepositoryId::from_str(&path.into_inner())
        .map_err(|e| sourcelab_domain::DomainError::InvalidOperation(e.to_string()))?;
    let params = query.into_inner();

    let issue_repo = sourcelab_database::IssueRepository::new(state.database.connection());

    let state_filter = match params.state.as_deref() {
        Some("open") => Some(IssueState::Open),
        Some("closed") => Some(IssueState::Closed),
        _ => None,
    };

    let issues = match state_filter {
        Some(s) => issue_repo
            .list_by_repository_and_state(repo_id, s)
            .await
            .map_err(|e| sourcelab_domain::DomainError::Internal(e.to_string()))?,
        None => issue_repo
            .list_by_repository(repo_id)
            .await
            .map_err(|e| sourcelab_domain::DomainError::Internal(e.to_string()))?,
    };

    // Apply pagination
    let (limit, offset) = params.pagination.limit_and_offset();
    let total = issues.len() as u64;
    let page = params.pagination.page.max(1);
    let per_page = params.pagination.per_page.clamp(1, 100);
    let items: Vec<_> = issues
        .into_iter()
        .skip(offset as usize)
        .take(limit as usize)
        .collect();

    let response =
        sourcelab_domain::pagination::PaginatedResponse::new(items, total, page, per_page);
    Ok(HttpResponse::Ok().json(response))
}

/// Create a new issue in a repository.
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
        (status = 400, description = "Invalid request"),
        (status = 404, description = "Repository not found"),
        (status = 500, description = "Internal server error")
    )
)]
#[post("/api/v1/repos/{repo_id}/issues")]
pub async fn create_issue(
    state: web::Data<AppState>,
    path: web::Path<String>,
    body: web::Json<CreateIssueRequest>,
) -> Result<HttpResponse, AppError> {
    let repo_id = RepositoryId::from_str(&path.into_inner())
        .map_err(|e| sourcelab_domain::DomainError::InvalidOperation(e.to_string()))?;
    let req = body.into_inner();

    if req.title.is_empty() || req.title.len() > 255 {
        return Err(sourcelab_domain::DomainError::InvalidOperation(
            "title must be between 1 and 255 characters".to_string(),
        )
        .into());
    }

    let author_id = sourcelab_domain::UserId::from_str(&req.author_id)
        .map_err(|e| sourcelab_domain::DomainError::InvalidOperation(e.to_string()))?;

    let issue_repo = sourcelab_database::IssueRepository::new(state.database.connection());
    let issue = issue_repo
        .create(repo_id, author_id, &req.title, &req.body)
        .await
        .map_err(|e| sourcelab_domain::DomainError::Internal(e.to_string()))?;
    Ok(HttpResponse::Created().json(issue))
}

/// Get an issue by ID.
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
        (status = 404, description = "Issue not found"),
        (status = 500, description = "Internal server error")
    )
)]
#[get("/api/v1/repos/{repo_id}/issues/{issue_id}")]
pub async fn get_issue(
    state: web::Data<AppState>,
    path: web::Path<(String, String)>,
) -> Result<HttpResponse, AppError> {
    let (_repo_id, issue_id_str) = path.into_inner();
    let issue_id = IssueId::from_str(&issue_id_str)
        .map_err(|e| sourcelab_domain::DomainError::InvalidOperation(e.to_string()))?;
    let issue_repo = sourcelab_database::IssueRepository::new(state.database.connection());
    let issue = issue_repo
        .find_by_id(issue_id)
        .await
        .map_err(|e| sourcelab_domain::DomainError::Internal(e.to_string()))?
        .ok_or_else(|| sourcelab_domain::DomainError::NotFound(format!("issue {issue_id:?}")))?;
    Ok(HttpResponse::Ok().json(issue))
}

/// Update an issue.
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
        (status = 404, description = "Issue not found"),
        (status = 500, description = "Internal server error")
    )
)]
#[patch("/api/v1/repos/{repo_id}/issues/{issue_id}")]
pub async fn update_issue(
    state: web::Data<AppState>,
    path: web::Path<(String, String)>,
    body: web::Json<UpdateIssueRequest>,
) -> Result<HttpResponse, AppError> {
    let (_repo_id, issue_id_str) = path.into_inner();
    let issue_id = IssueId::from_str(&issue_id_str)
        .map_err(|e| sourcelab_domain::DomainError::InvalidOperation(e.to_string()))?;
    let req = body.into_inner();

    let issue_repo = sourcelab_database::IssueRepository::new(state.database.connection());
    let issue = issue_repo
        .update(issue_id, &req.title, &req.body, req.state)
        .await
        .map_err(|e| sourcelab_domain::DomainError::Internal(e.to_string()))?;
    Ok(HttpResponse::Ok().json(issue))
}

/// Close an issue.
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
        (status = 404, description = "Issue not found"),
        (status = 500, description = "Internal server error")
    )
)]
#[post("/api/v1/repos/{repo_id}/issues/{issue_id}/close")]
pub async fn close_issue(
    state: web::Data<AppState>,
    path: web::Path<(String, String)>,
) -> Result<HttpResponse, AppError> {
    let (_repo_id, issue_id_str) = path.into_inner();
    let issue_id = IssueId::from_str(&issue_id_str)
        .map_err(|e| sourcelab_domain::DomainError::InvalidOperation(e.to_string()))?;
    let issue_repo = sourcelab_database::IssueRepository::new(state.database.connection());
    let issue = issue_repo
        .close(issue_id)
        .await
        .map_err(|e| sourcelab_domain::DomainError::Internal(e.to_string()))?;
    Ok(HttpResponse::Ok().json(issue))
}

/// Delete an issue.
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
        (status = 404, description = "Issue not found"),
        (status = 500, description = "Internal server error")
    )
)]
#[delete("/api/v1/repos/{repo_id}/issues/{issue_id}")]
pub async fn delete_issue(
    state: web::Data<AppState>,
    path: web::Path<(String, String)>,
) -> Result<HttpResponse, AppError> {
    let (_repo_id, issue_id_str) = path.into_inner();
    let issue_id = IssueId::from_str(&issue_id_str)
        .map_err(|e| sourcelab_domain::DomainError::InvalidOperation(e.to_string()))?;
    let issue_repo = sourcelab_database::IssueRepository::new(state.database.connection());
    issue_repo
        .delete(issue_id)
        .await
        .map_err(|e| sourcelab_domain::DomainError::Internal(e.to_string()))?;
    Ok(HttpResponse::NoContent().finish())
}
