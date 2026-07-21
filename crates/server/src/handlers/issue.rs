//! HTTP handlers for issues.
//!
//! All handlers extract `X-User-Id` and delegate to `IssueService`
//! which enforces permission checks.

use actix_web::{HttpResponse, delete, get, patch, post, web};
use serde::{Deserialize, Serialize};
use sourcelab_domain::{
    DomainError, Issue, IssueId, IssueState, RepositoryId, UserId,
};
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
    pub author_id: String,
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
            author_id: i.author_id.as_uuid().to_string(),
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
/// Requires `X-User-Id` header.
#[utoipa::path(
    get,
    path = "/api/v1/repos/{repo_id}/issues",
    tag = "issues",
    params(
        ("repo_id" = String, Path, description = "Repository ID"),
        ("state" = Option<String>, Query, description = "Filter by state: open, closed"),
        ("page" = Option<u64>, Query, description = "Page number"),
        ("per_page" = Option<u64>, Query, description = "Items per page"),
        ("X-User-Id" = String, Header, description = "Current user ID")
    ),
    responses(
        (status = 200, description = "Issues listed"),
        (status = 401, description = "Missing user ID"),
        (status = 403, description = "Not authorized"),
        (status = 404, description = "Repository not found")
    )
)]
#[get("/api/v1/repos/{repo_id}/issues")]
pub async fn list_issues(
    state: web::Data<AppState>,
    path: web::Path<String>,
    query: web::Query<sourcelab_domain::pagination::IssueFilterParams>,
    req: actix_web::HttpRequest,
) -> Result<HttpResponse, AppError> {
    let caller_id = extract_user_id(&req)?;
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

    let response = sourcelab_domain::pagination::PaginatedResponse::new(items, total, page, per_page);
    Ok(HttpResponse::Ok().json(response))
}

/// Create a new issue in a repository.
///
/// Requires CreateIssue permission.
/// Requires `X-User-Id` header.
#[utoipa::path(
    post,
    path = "/api/v1/repos/{repo_id}/issues",
    tag = "issues",
    params(
        ("repo_id" = String, Path, description = "Repository ID"),
        ("X-User-Id" = String, Header, description = "Current user ID")
    ),
    request_body = CreateIssueRequest,
    responses(
        (status = 201, description = "Issue created"),
        (status = 401, description = "Missing user ID"),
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
    let caller_id = extract_user_id(&req)?;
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
/// Requires `X-User-Id` header.
#[utoipa::path(
    get,
    path = "/api/v1/repos/{repo_id}/issues/{issue_id}",
    tag = "issues",
    params(
        ("repo_id" = String, Path, description = "Repository ID"),
        ("issue_id" = String, Path, description = "Issue ID"),
        ("X-User-Id" = String, Header, description = "Current user ID")
    ),
    responses(
        (status = 200, description = "Issue found"),
        (status = 401, description = "Missing user ID"),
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
    let caller_id = extract_user_id(&req)?;
    let (_repo_id, issue_id_str) = path.into_inner();
    let issue_id = parse_issue_id(&issue_id_str)?;

    let service = IssueService::new(&state.database);
    let issue = service.get(issue_id, caller_id).await?;

    Ok(HttpResponse::Ok().json(IssueResponse::from(issue)))
}

/// Update an issue.
///
/// Requires CommentOnIssue permission.
/// Requires `X-User-Id` header.
#[utoipa::path(
    patch,
    path = "/api/v1/repos/{repo_id}/issues/{issue_id}",
    tag = "issues",
    params(
        ("repo_id" = String, Path, description = "Repository ID"),
        ("issue_id" = String, Path, description = "Issue ID"),
        ("X-User-Id" = String, Header, description = "Current user ID")
    ),
    request_body = UpdateIssueRequest,
    responses(
        (status = 200, description = "Issue updated"),
        (status = 401, description = "Missing user ID"),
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
    let caller_id = extract_user_id(&req)?;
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
/// Requires `X-User-Id` header.
#[utoipa::path(
    post,
    path = "/api/v1/repos/{repo_id}/issues/{issue_id}/close",
    tag = "issues",
    params(
        ("repo_id" = String, Path, description = "Repository ID"),
        ("issue_id" = String, Path, description = "Issue ID"),
        ("X-User-Id" = String, Header, description = "Current user ID")
    ),
    responses(
        (status = 200, description = "Issue closed"),
        (status = 401, description = "Missing user ID"),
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
    let caller_id = extract_user_id(&req)?;
    let (_repo_id, issue_id_str) = path.into_inner();
    let issue_id = parse_issue_id(&issue_id_str)?;

    let service = IssueService::new(&state.database);
    let issue = service.close(issue_id, caller_id).await?;

    Ok(HttpResponse::Ok().json(IssueResponse::from(issue)))
}

/// Delete an issue.
///
/// Requires AdministerRepository permission.
/// Requires `X-User-Id` header.
#[utoipa::path(
    delete,
    path = "/api/v1/repos/{repo_id}/issues/{issue_id}",
    tag = "issues",
    params(
        ("repo_id" = String, Path, description = "Repository ID"),
        ("issue_id" = String, Path, description = "Issue ID"),
        ("X-User-Id" = String, Header, description = "Current user ID")
    ),
    responses(
        (status = 204, description = "Issue deleted"),
        (status = 401, description = "Missing user ID"),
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
    let caller_id = extract_user_id(&req)?;
    let (_repo_id, issue_id_str) = path.into_inner();
    let issue_id = parse_issue_id(&issue_id_str)?;

    let service = IssueService::new(&state.database);
    service.delete(issue_id, caller_id).await?;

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
