//! HTTP handlers for repository metadata and visibility.

use actix_web::{HttpResponse, delete, get, patch, post, web};
use serde::{Deserialize, Serialize};
use sourcelab_domain::access::RepositoryVisibility;
use sourcelab_domain::{ProjectId, RepositoryId, RepositoryStorageId};
use std::str::FromStr;
use utoipa::ToSchema;

use crate::error::AppError;
use crate::state::AppState;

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

/// List repositories for a project.
#[utoipa::path(
    get,
    path = "/api/v1/projects/{project_id}/repos",
    tag = "repositories",
    params(
        ("project_id" = String, Path, description = "Project ID")
    ),
    responses(
        (status = 200, description = "Repositories listed successfully", body = Vec<sourcelab_domain::access::Repository>),
        (status = 404, description = "Project not found"),
        (status = 500, description = "Internal server error")
    )
)]
#[get("/api/v1/projects/{project_id}/repos")]
pub async fn list_repositories(
    state: web::Data<AppState>,
    path: web::Path<String>,
) -> Result<HttpResponse, AppError> {
    let project_id = ProjectId::from_str(&path.into_inner())
        .map_err(|e| sourcelab_domain::DomainError::InvalidOperation(e.to_string()))?;
    let repo_repo = sourcelab_database::RepositoryRepository::new(state.database.connection());
    let repos = repo_repo
        .list_by_project(project_id)
        .await
        .map_err(|e| sourcelab_domain::DomainError::Internal(e.to_string()))?;
    Ok(HttpResponse::Ok().json(repos))
}

/// Create a new repository in a project.
#[utoipa::path(
    post,
    path = "/api/v1/projects/{project_id}/repos",
    tag = "repositories",
    params(
        ("project_id" = String, Path, description = "Project ID")
    ),
    request_body = CreateRepositoryRequest,
    responses(
        (status = 201, description = "Repository created successfully", body = sourcelab_domain::access::Repository),
        (status = 400, description = "Invalid request"),
        (status = 404, description = "Project not found"),
        (status = 500, description = "Internal server error")
    )
)]
#[post("/api/v1/projects/{project_id}/repos")]
pub async fn create_repository(
    state: web::Data<AppState>,
    path: web::Path<String>,
    body: web::Json<CreateRepositoryRequest>,
) -> Result<HttpResponse, AppError> {
    let project_id = ProjectId::from_str(&path.into_inner())
        .map_err(|e| sourcelab_domain::DomainError::InvalidOperation(e.to_string()))?;
    let req = body.into_inner();

    if req.slug.is_empty() || req.slug.len() > 255 {
        return Err(sourcelab_domain::DomainError::InvalidOperation(
            "slug must be between 1 and 255 characters".to_string(),
        )
        .into());
    }

    let storage_id = RepositoryStorageId::new();
    let repo_repo = sourcelab_database::RepositoryRepository::new(state.database.connection());
    let repo = repo_repo
        .create(project_id, storage_id, &req.slug, req.visibility)
        .await
        .map_err(|e| sourcelab_domain::DomainError::Internal(e.to_string()))?;
    Ok(HttpResponse::Created().json(repo))
}

/// Get a repository by ID.
#[utoipa::path(
    get,
    path = "/api/v1/repos/{repo_id}",
    tag = "repositories",
    params(
        ("repo_id" = String, Path, description = "Repository ID")
    ),
    responses(
        (status = 200, description = "Repository found", body = sourcelab_domain::access::Repository),
        (status = 404, description = "Repository not found"),
        (status = 500, description = "Internal server error")
    )
)]
#[get("/api/v1/repos/{repo_id}")]
pub async fn get_repository(
    state: web::Data<AppState>,
    path: web::Path<String>,
) -> Result<HttpResponse, AppError> {
    let repo_id = RepositoryId::from_str(&path.into_inner())
        .map_err(|e| sourcelab_domain::DomainError::InvalidOperation(e.to_string()))?;
    let repo_repo = sourcelab_database::RepositoryRepository::new(state.database.connection());
    let repo = repo_repo
        .find_by_id(repo_id)
        .await
        .map_err(|e| sourcelab_domain::DomainError::Internal(e.to_string()))?
        .ok_or_else(|| {
            sourcelab_domain::DomainError::NotFound(format!("repository {repo_id:?}"))
        })?;
    Ok(HttpResponse::Ok().json(repo))
}

/// Update a repository's metadata and visibility.
#[utoipa::path(
    patch,
    path = "/api/v1/repos/{repo_id}",
    tag = "repositories",
    params(
        ("repo_id" = String, Path, description = "Repository ID")
    ),
    request_body = UpdateRepositoryRequest,
    responses(
        (status = 200, description = "Repository updated", body = sourcelab_domain::access::Repository),
        (status = 404, description = "Repository not found"),
        (status = 500, description = "Internal server error")
    )
)]
#[patch("/api/v1/repos/{repo_id}")]
pub async fn update_repository(
    state: web::Data<AppState>,
    path: web::Path<String>,
    body: web::Json<UpdateRepositoryRequest>,
) -> Result<HttpResponse, AppError> {
    let repo_id = RepositoryId::from_str(&path.into_inner())
        .map_err(|e| sourcelab_domain::DomainError::InvalidOperation(e.to_string()))?;
    let req = body.into_inner();
    let repo_repo = sourcelab_database::RepositoryRepository::new(state.database.connection());
    let repo = repo_repo
        .update(repo_id, &req.slug, req.visibility)
        .await
        .map_err(|e| sourcelab_domain::DomainError::Internal(e.to_string()))?;
    Ok(HttpResponse::Ok().json(repo))
}

/// Delete a repository.
#[utoipa::path(
    delete,
    path = "/api/v1/repos/{repo_id}",
    tag = "repositories",
    params(
        ("repo_id" = String, Path, description = "Repository ID")
    ),
    responses(
        (status = 204, description = "Repository deleted"),
        (status = 404, description = "Repository not found"),
        (status = 500, description = "Internal server error")
    )
)]
#[delete("/api/v1/repos/{repo_id}")]
pub async fn delete_repository(
    state: web::Data<AppState>,
    path: web::Path<String>,
) -> Result<HttpResponse, AppError> {
    let repo_id = RepositoryId::from_str(&path.into_inner())
        .map_err(|e| sourcelab_domain::DomainError::InvalidOperation(e.to_string()))?;
    let repo_repo = sourcelab_database::RepositoryRepository::new(state.database.connection());
    repo_repo
        .delete(repo_id)
        .await
        .map_err(|e| sourcelab_domain::DomainError::Internal(e.to_string()))?;
    Ok(HttpResponse::NoContent().finish())
}
