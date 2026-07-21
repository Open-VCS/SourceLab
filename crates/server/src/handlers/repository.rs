//! HTTP handlers for repository metadata and visibility.
//!
//! All handlers extract `X-User-Id` and delegate to `RepositoryService`
//! which enforces permission checks.

use actix_web::{HttpResponse, delete, get, patch, post, web};
use serde::{Deserialize, Serialize};
use sourcelab_domain::{
    DomainError, ProjectId, RepositoryId, RepositoryVisibility, UserId,
};
use utoipa::ToSchema;

use crate::{error::AppError, services::RepositoryService, state::AppState};

/// Request body for creating a repository.
#[derive(Debug, Deserialize, Serialize, ToSchema)]
pub struct CreateRepositoryRequest {
    /// Repository slug (unique within project).
    pub slug: String,
    /// Visibility setting.
    pub visibility: RepositoryVisibility,
}

/// Request body for updating a repository.
#[derive(Debug, Deserialize, Serialize, ToSchema)]
pub struct UpdateRepositoryRequest {
    /// Repository slug.
    pub slug: String,
    /// Visibility setting.
    pub visibility: RepositoryVisibility,
}

/// Repository response DTO.
#[derive(Debug, Serialize, ToSchema)]
pub struct RepositoryResponse {
    pub id: String,
    pub project_id: String,
    pub storage_id: String,
    pub slug: String,
    pub visibility: RepositoryVisibility,
    pub created_at: String,
}

impl From<sourcelab_domain::Repository> for RepositoryResponse {
    fn from(r: sourcelab_domain::Repository) -> Self {
        Self {
            id: r.id.as_uuid().to_string(),
            project_id: r.project_id.as_uuid().to_string(),
            storage_id: r.storage_id.as_uuid().to_string(),
            slug: r.slug,
            visibility: r.visibility,
            created_at: r.created_at.to_rfc3339(),
        }
    }
}

/// List repositories for a project.
///
/// Requires `X-User-Id` header.
#[utoipa::path(
    get,
    path = "/api/v1/projects/{project_id}/repos",
    tag = "repositories",
    params(
        ("project_id" = String, Path, description = "Project ID"),
        ("X-User-Id" = String, Header, description = "Current user ID")
    ),
    responses(
        (status = 200, description = "Repositories listed", body = Vec<RepositoryResponse>),
        (status = 401, description = "Missing user ID"),
        (status = 403, description = "Not authorized"),
        (status = 404, description = "Project not found")
    )
)]
#[get("/api/v1/projects/{project_id}/repos")]
pub async fn list_repositories(
    state: web::Data<AppState>,
    path: web::Path<String>,
    req: actix_web::HttpRequest,
) -> Result<HttpResponse, AppError> {
    let caller_id = extract_user_id(&req)?;
    let project_id = parse_project_id(&path)?;

    let service = RepositoryService::new(&state.database);
    let repos = service.list_by_project(project_id, caller_id).await?;

    let responses: Vec<RepositoryResponse> = repos.into_iter().map(RepositoryResponse::from).collect();
    Ok(HttpResponse::Ok().json(responses))
}

/// Create a new repository in a project.
///
/// Requires ManageProject permission.
/// Requires `X-User-Id` header.
#[utoipa::path(
    post,
    path = "/api/v1/projects/{project_id}/repos",
    tag = "repositories",
    params(
        ("project_id" = String, Path, description = "Project ID"),
        ("X-User-Id" = String, Header, description = "Current user ID")
    ),
    request_body = CreateRepositoryRequest,
    responses(
        (status = 201, description = "Repository created", body = RepositoryResponse),
        (status = 401, description = "Missing user ID"),
        (status = 403, description = "Not authorized"),
        (status = 404, description = "Project not found"),
        (status = 422, description = "Validation error")
    )
)]
#[post("/api/v1/projects/{project_id}/repos")]
pub async fn create_repository(
    state: web::Data<AppState>,
    path: web::Path<String>,
    body: web::Json<CreateRepositoryRequest>,
    req: actix_web::HttpRequest,
) -> Result<HttpResponse, AppError> {
    let caller_id = extract_user_id(&req)?;
    let project_id = parse_project_id(&path)?;

    let service = RepositoryService::new(&state.database);
    let repo = service
        .create(project_id, &body.slug, body.visibility, caller_id)
        .await?;

    Ok(HttpResponse::Created().json(RepositoryResponse::from(repo)))
}

/// Get a repository by ID.
///
/// Requires ViewRepository permission.
/// Requires `X-User-Id` header.
#[utoipa::path(
    get,
    path = "/api/v1/repos/{repo_id}",
    tag = "repositories",
    params(
        ("repo_id" = String, Path, description = "Repository ID"),
        ("X-User-Id" = String, Header, description = "Current user ID")
    ),
    responses(
        (status = 200, description = "Repository found", body = RepositoryResponse),
        (status = 401, description = "Missing user ID"),
        (status = 403, description = "Not authorized"),
        (status = 404, description = "Not found")
    )
)]
#[get("/api/v1/repos/{repo_id}")]
pub async fn get_repository(
    state: web::Data<AppState>,
    path: web::Path<String>,
    req: actix_web::HttpRequest,
) -> Result<HttpResponse, AppError> {
    let caller_id = extract_user_id(&req)?;
    let repo_id = parse_repo_id(&path)?;

    let service = RepositoryService::new(&state.database);
    let repo = service.get(repo_id, caller_id).await?;

    Ok(HttpResponse::Ok().json(RepositoryResponse::from(repo)))
}

/// Update a repository's metadata and visibility.
///
/// Requires AdministerRepository permission.
/// Requires `X-User-Id` header.
#[utoipa::path(
    patch,
    path = "/api/v1/repos/{repo_id}",
    tag = "repositories",
    params(
        ("repo_id" = String, Path, description = "Repository ID"),
        ("X-User-Id" = String, Header, description = "Current user ID")
    ),
    request_body = UpdateRepositoryRequest,
    responses(
        (status = 200, description = "Repository updated", body = RepositoryResponse),
        (status = 401, description = "Missing user ID"),
        (status = 403, description = "Not authorized"),
        (status = 404, description = "Not found"),
        (status = 422, description = "Validation error")
    )
)]
#[patch("/api/v1/repos/{repo_id}")]
pub async fn update_repository(
    state: web::Data<AppState>,
    path: web::Path<String>,
    body: web::Json<UpdateRepositoryRequest>,
    req: actix_web::HttpRequest,
) -> Result<HttpResponse, AppError> {
    let caller_id = extract_user_id(&req)?;
    let repo_id = parse_repo_id(&path)?;

    let service = RepositoryService::new(&state.database);
    let repo = service
        .update(repo_id, &body.slug, body.visibility, caller_id)
        .await?;

    Ok(HttpResponse::Ok().json(RepositoryResponse::from(repo)))
}

/// Delete a repository.
///
/// Requires AdministerRepository permission.
/// Requires `X-User-Id` header.
#[utoipa::path(
    delete,
    path = "/api/v1/repos/{repo_id}",
    tag = "repositories",
    params(
        ("repo_id" = String, Path, description = "Repository ID"),
        ("X-User-Id" = String, Header, description = "Current user ID")
    ),
    responses(
        (status = 204, description = "Repository deleted"),
        (status = 401, description = "Missing user ID"),
        (status = 403, description = "Not authorized"),
        (status = 404, description = "Not found")
    )
)]
#[delete("/api/v1/repos/{repo_id}")]
pub async fn delete_repository(
    state: web::Data<AppState>,
    path: web::Path<String>,
    req: actix_web::HttpRequest,
) -> Result<HttpResponse, AppError> {
    let caller_id = extract_user_id(&req)?;
    let repo_id = parse_repo_id(&path)?;

    let service = RepositoryService::new(&state.database);
    service.delete(repo_id, caller_id).await?;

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

/// Parse project ID from path parameter.
fn parse_project_id(path: &str) -> Result<ProjectId, AppError> {
    let uuid = uuid::Uuid::parse_str(path)
        .map_err(|_| DomainError::InvalidOperation("invalid project ID".to_string()))?;
    Ok(ProjectId::from_uuid(uuid))
}

/// Parse repository ID from path parameter.
fn parse_repo_id(path: &str) -> Result<RepositoryId, AppError> {
    let uuid = uuid::Uuid::parse_str(path)
        .map_err(|_| DomainError::InvalidOperation("invalid repository ID".to_string()))?;
    Ok(RepositoryId::from_uuid(uuid))
}
