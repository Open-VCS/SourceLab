//! HTTP handlers for repository metadata and visibility.
//!
//! All handlers authenticate via session cookie and delegate to `RepositoryService`
//! which enforces permission checks.

use actix_web::{HttpResponse, delete, get, patch, post, web};
use serde::{Deserialize, Serialize};
use sourcelab_domain::{DomainError, ProjectId, RepositoryId, RepositoryVisibility};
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
    pub slug: String,
    pub visibility: RepositoryVisibility,
    pub provisioning_state: String,
    pub lore_remote_name: String,
    pub lore_remote_url: Option<String>,
    pub created_at: String,
    pub owner: String,
}

impl RepositoryResponse {
    pub fn from_repo(
        r: sourcelab_domain::Repository,
        owner: &str,
        lore_remote_url: Option<String>,
    ) -> Self {
        Self {
            id: r.id.as_uuid().to_string(),
            project_id: r.project_id.as_uuid().to_string(),
            slug: r.slug,
            visibility: r.visibility,
            provisioning_state: r.provisioning_state.as_str().to_string(),
            lore_remote_name: r.lore_remote_name,
            lore_remote_url,
            created_at: r.created_at.to_rfc3339(),
            owner: owner.to_string(),
        }
    }
}

/// List repositories for a project.
///
/// Requires a valid session cookie.
#[utoipa::path(
    get,
    path = "/api/v1/projects/{project_id}/repos",
    tag = "repositories",
    params(
        ("project_id" = String, Path, description = "Project ID")
    ),
    responses(
        (status = 200, description = "Repositories listed", body = Vec<RepositoryResponse>),
        (status = 401, description = "Not authenticated"),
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
    let caller_id = state.optional_session(&req).await;
    let project_id = parse_project_id(&path)?;

    let service = RepositoryService::new(&state.database);
    let repos = service.list_by_project(project_id, caller_id).await?;

    let mut responses = Vec::with_capacity(repos.len());
    let http_host = req
        .connection_info()
        .host()
        .split(':')
        .next()
        .unwrap_or("localhost")
        .to_string();
    for repo in repos {
        let lore_remote_url = state
            .lore_adapter
            .as_ref()
            .map(|a| a.remote_url(&repo.lore_remote_name, &http_host));
        let owner = service.resolve_owner_for_repo(repo.id).await?;
        responses.push(RepositoryResponse::from_repo(repo, &owner, lore_remote_url));
    }
    Ok(HttpResponse::Ok().json(responses))
}

/// Create a new repository in a project.
///
/// Requires ManageProject permission.
/// Requires a valid session cookie.
#[utoipa::path(
    post,
    path = "/api/v1/projects/{project_id}/repos",
    tag = "repositories",
    params(
        ("project_id" = String, Path, description = "Project ID")
    ),
    request_body = CreateRepositoryRequest,
    responses(
        (status = 201, description = "Repository created", body = RepositoryResponse),
        (status = 401, description = "Not authenticated"),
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
    let caller_id = state.authorize_request(&req).await?;
    let project_id = parse_project_id(&path)?;

    // Lore adapter is required for repository creation.
    // Fail-fast before creating any database row.
    let adapter = state.lore_adapter.as_deref().ok_or_else(|| {
        DomainError::DependencyUnavailable("lore adapter is not configured".to_string())
    })?;

    let service = RepositoryService::new(&state.database);
    let repo = service
        .create(project_id, &body.slug, body.visibility, caller_id)
        .await?;

    // Provision on managed Lore server.
    let provisioning =
        sourcelab_lore_integration::LoreProvisioningService::new(state.database.clone());
    let repo = provisioning
        .provision(repo.id, repo.storage_id, adapter)
        .await
        .map_err(|e| match e {
            sourcelab_lore_integration::LoreProvisioningError::Database(msg) => {
                DomainError::Internal(format!("database error during provisioning: {msg}"))
            }
            sourcelab_lore_integration::LoreProvisioningError::Lore(msg) => {
                DomainError::Internal(format!("lore provisioning failed: {msg}"))
            }
            sourcelab_lore_integration::LoreProvisioningError::Conflict(msg) => {
                DomainError::InvalidOperation(format!("provisioning conflict: {msg}"))
            }
        })?;

    let http_host = req
        .connection_info()
        .host()
        .split(':')
        .next()
        .unwrap_or("localhost")
        .to_string();
    let lore_remote_url = state
        .lore_adapter
        .as_ref()
        .map(|a| a.remote_url(&repo.lore_remote_name, &http_host));
    let owner_username = service.resolve_username(caller_id).await?;
    Ok(HttpResponse::Created().json(RepositoryResponse::from_repo(
        repo,
        &owner_username,
        lore_remote_url,
    )))
}

/// Get a repository by ID.
///
/// Requires ViewRepository permission.
/// Requires a valid session cookie.
#[utoipa::path(
    get,
    path = "/api/v1/repos/{repo_id}",
    tag = "repositories",
    params(
        ("repo_id" = String, Path, description = "Repository ID")
    ),
    responses(
        (status = 200, description = "Repository found", body = RepositoryResponse),
        (status = 401, description = "Not authenticated"),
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
    let caller_id = state.optional_session(&req).await;
    let repo_id = parse_repo_id(&path)?;

    let service = RepositoryService::new(&state.database);
    let repo = service.get(repo_id, caller_id).await?;

    let http_host = req
        .connection_info()
        .host()
        .split(':')
        .next()
        .unwrap_or("localhost")
        .to_string();
    let lore_remote_url = state
        .lore_adapter
        .as_ref()
        .map(|a| a.remote_url(&repo.lore_remote_name, &http_host));
    let owner = service.resolve_owner_for_repo(repo.id).await?;
    Ok(HttpResponse::Ok().json(RepositoryResponse::from_repo(repo, &owner, lore_remote_url)))
}

/// Update a repository's metadata and visibility.
///
/// Requires AdministerRepository permission.
/// Requires a valid session cookie.
#[utoipa::path(
    patch,
    path = "/api/v1/repos/{repo_id}",
    tag = "repositories",
    params(
        ("repo_id" = String, Path, description = "Repository ID")
    ),
    request_body = UpdateRepositoryRequest,
    responses(
        (status = 200, description = "Repository updated", body = RepositoryResponse),
        (status = 401, description = "Not authenticated"),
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
    let caller_id = state.authorize_request(&req).await?;
    let repo_id = parse_repo_id(&path)?;

    let service = RepositoryService::new(&state.database);
    let repo = service
        .update(repo_id, &body.slug, body.visibility, caller_id)
        .await?;

    let http_host = req
        .connection_info()
        .host()
        .split(':')
        .next()
        .unwrap_or("localhost")
        .to_string();
    let lore_remote_url = state
        .lore_adapter
        .as_ref()
        .map(|a| a.remote_url(&repo.lore_remote_name, &http_host));
    let owner = service.resolve_owner_for_repo(repo.id).await?;
    Ok(HttpResponse::Ok().json(RepositoryResponse::from_repo(repo, &owner, lore_remote_url)))
}

/// Delete a repository.
///
/// Requires AdministerRepository permission.
/// Requires a valid session cookie.
#[utoipa::path(
    delete,
    path = "/api/v1/repos/{repo_id}",
    tag = "repositories",
    params(
        ("repo_id" = String, Path, description = "Repository ID")
    ),
    responses(
        (status = 204, description = "Repository deleted"),
        (status = 401, description = "Not authenticated"),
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
    let caller_id = state.authorize_request(&req).await?;
    let repo_id = parse_repo_id(&path)?;

    let service = RepositoryService::new(&state.database);
    service.delete(repo_id, caller_id).await?;

    Ok(HttpResponse::NoContent().finish())
}

/// Get a repository by owner username and slug.
///
/// Requires ViewRepository permission.
/// Requires a valid session cookie.
#[utoipa::path(
    get,
    path = "/api/v1/repos/by-path/{owner}/{slug}",
    tag = "repositories",
    params(
        ("owner" = String, Path, description = "Owner username"),
        ("slug" = String, Path, description = "Repository slug")
    ),
    responses(
        (status = 200, description = "Repository found", body = RepositoryResponse),
        (status = 401, description = "Not authenticated"),
        (status = 403, description = "Not authorized"),
        (status = 404, description = "Not found")
    )
)]
#[get("/api/v1/repos/by-path/{owner}/{slug}")]
pub async fn get_repository_by_path(
    state: web::Data<AppState>,
    path: web::Path<(String, String)>,
    req: actix_web::HttpRequest,
) -> Result<HttpResponse, AppError> {
    let caller_id = state.optional_session(&req).await;
    let (owner, slug) = path.into_inner();
    let service = RepositoryService::new(&state.database);
    let repo = service
        .get_by_owner_and_slug(&owner, &slug, caller_id)
        .await?;
    let http_host = req
        .connection_info()
        .host()
        .split(':')
        .next()
        .unwrap_or("localhost")
        .to_string();
    let lore_remote_url = state
        .lore_adapter
        .as_ref()
        .map(|a| a.remote_url(&repo.lore_remote_name, &http_host));
    Ok(HttpResponse::Ok().json(RepositoryResponse::from_repo(repo, &owner, lore_remote_url)))
}

/// List repositories the authenticated user has access to.
///
/// Requires a valid session cookie.
#[utoipa::path(
    get,
    path = "/api/v1/user/repos",
    tag = "repositories",
    responses(
        (status = 200, description = "List of repositories", body = Vec<RepositoryResponse>),
        (status = 401, description = "Not authenticated")
    )
)]
#[get("/api/v1/user/repos")]
pub async fn list_user_repositories(
    state: web::Data<AppState>,
    req: actix_web::HttpRequest,
) -> Result<HttpResponse, AppError> {
    let caller_id = state.authorize_request(&req).await?;

    let service = RepositoryService::new(&state.database);
    let repos = service.list_for_user(caller_id).await?;

    let mut responses = Vec::with_capacity(repos.len());
    let http_host = req
        .connection_info()
        .host()
        .split(':')
        .next()
        .unwrap_or("localhost")
        .to_string();
    for repo in repos {
        let lore_remote_url = state
            .lore_adapter
            .as_ref()
            .map(|a| a.remote_url(&repo.lore_remote_name, &http_host));
        let owner = service.resolve_owner_for_repo(repo.id).await?;
        responses.push(RepositoryResponse::from_repo(repo, &owner, lore_remote_url));
    }
    Ok(HttpResponse::Ok().json(responses))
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
