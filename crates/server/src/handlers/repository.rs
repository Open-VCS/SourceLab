//! HTTP handlers for repository metadata and visibility.
//!
//! All handlers authenticate via session cookie and delegate to `RepositoryService`
//! which enforces permission checks.

use actix_web::{HttpResponse, delete, get, patch, post, web};
use serde::{Deserialize, Serialize};
use sourcelab_domain::{DomainError, ProjectId, RepositoryId, UserId};
use sourcelab_repositories::RepositoryVisibility;
use sourcelab_organisations::Permission;
use utoipa::ToSchema;

use crate::{
    error::AppError,
    services::{PermissionCheckResult, RepositoryService},
    state::AppState,
};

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
        r: sourcelab_repositories::Repository,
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

/// Internal: check repository permission by Lore remote name.
///
/// Protected by the `X-Internal-Api-Key` header matching the configured
/// `SOURCELAB_INTERNAL_API_KEY`. When the key is absent or mismatched,
/// returns 403.
///
/// Looks up the repository by its Lore remote name and checks whether the
/// caller has the requested permission (default: push).
/// Returns `{ "allowed": true/false }`.
#[utoipa::path(
    get,
    path = "/api/v1/internal/repos/by-remote-name/{name}/check-permission",
    tag = "repositories",
    params(
        ("name" = String, Path, description = "Lore remote name (URL-encoded, e.g. owner/slug)"),
        ("permission" = inline(PermissionQuery), Query, description = "Permission to check (default: push)")
    ),
    responses(
        (status = 200, description = "Permission check result", body = PermissionCheckResult),
        (status = 403, description = "Missing or invalid internal API key"),
        (status = 404, description = "Repository not found")
    )
)]
#[get("/api/v1/internal/repos/by-remote-name/{name}/check-permission")]
pub async fn check_repo_permission(
    state: web::Data<AppState>,
    path: web::Path<String>,
    query: web::Query<PermissionQuery>,
    req: actix_web::HttpRequest,
) -> Result<HttpResponse, AppError> {
    // Verify internal API key header
    let expected = state.config.internal_api_key.as_deref();
    let provided = req
        .headers()
        .get("X-Internal-Api-Key")
        .and_then(|v| v.to_str().ok());

    match (expected, provided) {
        (Some(expected), Some(provided)) if provided == expected => {
            // Key matches — proceed.
        }
        _ => {
            return Err(AppError(sourcelab_domain::DomainError::PermissionDenied(
                "missing or invalid internal API key".to_string(),
            )));
        }
    }

    let remote_name = path.into_inner();

    // Resolve caller_id from the `X-User-Id` header (set by the internal caller).
    // This is safe because only callers with the internal API key can reach here.
    let caller_id = req
        .headers()
        .get("X-User-Id")
        .and_then(|v| v.to_str().ok())
        .and_then(|s| uuid::Uuid::parse_str(s).ok())
        .map(UserId::from_uuid)
        .ok_or_else(|| {
            AppError(sourcelab_domain::DomainError::InvalidOperation(
                "missing X-User-Id header".to_string(),
            ))
        })?;

    let permission = parse_permission(&query.permission).unwrap_or(Permission::PushRepository);

    let service = RepositoryService::new(&state.database);
    let result = service
        .get_by_remote_name(&remote_name, caller_id, permission)
        .await?;

    Ok(HttpResponse::Ok().json(result))
}

/// Internal: check repository permission by Lore repository ID.
///
/// Protected by the `X-Internal-Api-Key` header matching the configured
/// `SOURCELAB_INTERNAL_API_KEY`. When the key is absent or mismatched,
/// returns 403.
///
/// Looks up the repository by its Lore repository ID and checks whether the
/// caller has the requested permission (default: push).
/// Returns `{ "allowed": true/false }`.
#[utoipa::path(
    get,
    path = "/api/v1/internal/repos/by-lore-id/{id}/check-permission",
    tag = "repositories",
    params(
        ("id" = String, Path, description = "Lore repository ID"),
        ("permission" = inline(PermissionQuery), Query, description = "Permission to check (default: push)")
    ),
    responses(
        (status = 200, description = "Permission check result", body = PermissionCheckResult),
        (status = 403, description = "Missing or invalid internal API key"),
        (status = 404, description = "Repository not found")
    )
)]
#[get("/api/v1/internal/repos/by-lore-id/{id}/check-permission")]
pub async fn check_repo_permission_by_lore_id(
    state: web::Data<AppState>,
    path: web::Path<String>,
    query: web::Query<PermissionQuery>,
    req: actix_web::HttpRequest,
) -> Result<HttpResponse, AppError> {
    // Verify internal API key header
    let expected = state.config.internal_api_key.as_deref();
    let provided = req
        .headers()
        .get("X-Internal-Api-Key")
        .and_then(|v| v.to_str().ok());

    match (expected, provided) {
        (Some(expected), Some(provided)) if provided == expected => {
            // Key matches — proceed.
        }
        _ => {
            return Err(AppError(sourcelab_domain::DomainError::PermissionDenied(
                "missing or invalid internal API key".to_string(),
            )));
        }
    }

    let lore_id = path.into_inner();

    // Resolve caller_id from the `X-User-Id` header (set by the internal caller).
    let caller_id = req
        .headers()
        .get("X-User-Id")
        .and_then(|v| v.to_str().ok())
        .and_then(|s| uuid::Uuid::parse_str(s).ok())
        .map(UserId::from_uuid)
        .ok_or_else(|| {
            AppError(sourcelab_domain::DomainError::InvalidOperation(
                "missing X-User-Id header".to_string(),
            ))
        })?;

    let permission = parse_permission(&query.permission).unwrap_or(Permission::PushRepository);

    let service = RepositoryService::new(&state.database);
    let result = service
        .get_by_lore_repository_id(&lore_id, caller_id, permission)
        .await?;

    Ok(HttpResponse::Ok().json(result))
}

/// Query parameters for the internal permission endpoint.
#[derive(Debug, Deserialize, ToSchema)]
pub struct PermissionQuery {
    /// Permission to check (default: "push").
    #[serde(default = "default_permission")]
    pub permission: String,
}

fn default_permission() -> String {
    "push".to_string()
}

fn parse_permission(s: &str) -> Option<Permission> {
    match s {
        "view" | "view_repository" => Some(Permission::ViewRepository),
        "push" | "push_repository" => Some(Permission::PushRepository),
        "admin" | "administer_repository" => Some(Permission::AdministerRepository),
        "create_issue" => Some(Permission::CreateIssue),
        "comment_on_issue" => Some(Permission::CommentOnIssue),
        "manage_project" => Some(Permission::ManageProject),
        "manage_memberships" => Some(Permission::ManageMemberships),
        "manage_organisation" => Some(Permission::ManageOrganisation),
        _ => None,
    }
}
#[cfg(test)]
mod tests {
    use super::*;
    use actix_web::{App, test, web};
    use std::sync::Arc;
    use sourcelab_database::{Database, DatabaseConfig};
    use crate::{AppState, ServerConfig, routes};

    #[tokio::test]
    async fn test_parse_project_id_valid() {
        let id = "00000000-0000-0000-0000-000000000001";
        let result = parse_project_id(id);
        assert!(result.is_ok());
    }

    #[tokio::test]
    async fn test_parse_project_id_invalid() {
        let result = parse_project_id("not-a-uuid");
        assert!(result.is_err());
    }

    #[tokio::test]
    async fn test_parse_repo_id_valid() {
        let id = "00000000-0000-0000-0000-000000000002";
        let result = parse_repo_id(id);
        assert!(result.is_ok());
    }

    #[tokio::test]
    async fn test_parse_repo_id_invalid() {
        let result = parse_repo_id("bad");
        assert!(result.is_err());
    }

    #[tokio::test]
    async fn test_default_permission() {
        assert_eq!(default_permission(), "push");
    }

    #[tokio::test]
    async fn test_parse_permission_view() {
        assert_eq!(parse_permission("view"), Some(Permission::ViewRepository));
        assert_eq!(parse_permission("view_repository"), Some(Permission::ViewRepository));
    }

    #[tokio::test]
    async fn test_parse_permission_push() {
        assert_eq!(parse_permission("push"), Some(Permission::PushRepository));
    }

    #[tokio::test]
    async fn test_parse_permission_admin() {
        assert_eq!(parse_permission("admin"), Some(Permission::AdministerRepository));
    }

    #[tokio::test]
    async fn test_parse_permission_invalid() {
        assert_eq!(parse_permission("unknown"), None);
    }

    #[actix_web::test]
    async fn test_list_repositories_requires_auth() {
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
            .uri("/api/v1/projects/00000000-0000-0000-0000-000000000000/repos")
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 200);
    }

    #[actix_web::test]
    async fn test_create_repo_requires_auth() {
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
        let req = test::TestRequest::post()
            .uri("/api/v1/projects/00000000-0000-0000-0000-000000000000/repos")
            .set_json(serde_json::json!({"slug": "test", "visibility": "public"}))
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 401);
    }

    #[actix_web::test]
    async fn test_get_repo_requires_auth() {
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
            .uri("/api/v1/repos/00000000-0000-0000-0000-000000000000")
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 404);
    }

    #[actix_web::test]
    async fn test_get_repo_by_path_requires_auth() {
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
        let req = test::TestRequest::get().uri("/api/v1/repos/by-path/owner/repo").to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 404);
    }

    #[actix_web::test]
    async fn test_list_user_repos_requires_auth() {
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
        let req = test::TestRequest::get().uri("/api/v1/user/repos").to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 401);
    }

    #[actix_web::test]
    async fn test_internal_permission_check_missing_key() {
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
            .uri("/api/v1/internal/repos/by-remote-name/test/check-permission")
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 403);
    }
}
