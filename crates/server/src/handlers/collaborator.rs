//! HTTP handlers for repository collaborator management.
//!
//! All handlers authenticate via session cookie and delegate to `RepositoryService`
//! which enforces permission checks.

use actix_web::{HttpResponse, delete, get, post, web};
use serde::{Deserialize, Serialize};
use sourcelab_domain::{DomainError, RepositoryId, UserId};
use sourcelab_repositories::{CollaboratorRole, RepositoryCollaborator};
use utoipa::ToSchema;

use crate::{error::AppError, services::RepositoryService, state::AppState};

/// Request body for adding a collaborator.
#[derive(Debug, Deserialize, Serialize, ToSchema)]
pub struct AddCollaboratorRequest {
    /// User ID to add.
    pub user_id: String,
    /// Role to assign.
    pub role: CollaboratorRole,
}

/// Collaborator response.
#[derive(Debug, Serialize, ToSchema)]
pub struct CollaboratorResponse {
    pub id: String,
    pub repository_id: String,
    pub user_id: String,
    pub role: CollaboratorRole,
    pub created_at: String,
}

impl From<RepositoryCollaborator> for CollaboratorResponse {
    fn from(c: RepositoryCollaborator) -> Self {
        Self {
            id: c.id.as_uuid().to_string(),
            repository_id: c.repository_id.as_uuid().to_string(),
            user_id: c.user_id.as_uuid().to_string(),
            role: c.role,
            created_at: c.created_at.to_rfc3339(),
        }
    }
}

/// List collaborators for a repository.
///
/// Requires a valid session cookie and ViewRepository permission.
#[utoipa::path(
    get,
    path = "/api/v1/repos/{repo_id}/collaborators",
    tag = "repositories",
    params(
        ("repo_id" = String, Path, description = "Repository ID")
    ),
    responses(
        (status = 200, description = "List of collaborators", body = Vec<CollaboratorResponse>),
        (status = 401, description = "Not authenticated"),
        (status = 403, description = "Not authorized"),
        (status = 404, description = "Repository not found")
    )
)]
#[get("/api/v1/repos/{repo_id}/collaborators")]
pub async fn list_collaborators(
    state: web::Data<AppState>,
    path: web::Path<String>,
    req: actix_web::HttpRequest,
) -> Result<HttpResponse, AppError> {
    let caller_id = state.authorize_request(&req).await?;
    let repo_id = parse_repo_id(&path)?;

    let service = RepositoryService::new(&state.database);
    let collaborators = service.list_collaborators(repo_id, caller_id).await?;

    let responses: Vec<CollaboratorResponse> = collaborators
        .into_iter()
        .map(CollaboratorResponse::from)
        .collect();
    Ok(HttpResponse::Ok().json(responses))
}

/// Add a collaborator to a repository.
///
/// Requires AdministerRepository permission.
/// Requires a valid session cookie.
#[utoipa::path(
    post,
    path = "/api/v1/repos/{repo_id}/collaborators",
    tag = "repositories",
    params(
        ("repo_id" = String, Path, description = "Repository ID")
    ),
    request_body = AddCollaboratorRequest,
    responses(
        (status = 201, description = "Collaborator added", body = CollaboratorResponse),
        (status = 400, description = "Invalid request"),
        (status = 401, description = "Not authenticated"),
        (status = 403, description = "Not authorized"),
        (status = 404, description = "Repository not found"),
        (status = 422, description = "User is already a collaborator")
    )
)]
#[post("/api/v1/repos/{repo_id}/collaborators")]
pub async fn add_collaborator(
    state: web::Data<AppState>,
    path: web::Path<String>,
    body: web::Json<AddCollaboratorRequest>,
    req: actix_web::HttpRequest,
) -> Result<HttpResponse, AppError> {
    let caller_id = state.authorize_request(&req).await?;
    let repo_id = parse_repo_id(&path)?;

    let user_id = uuid::Uuid::parse_str(&body.user_id)
        .map_err(|_| DomainError::InvalidOperation("invalid user ID".to_string()))?;
    let user_id = UserId::from_uuid(user_id);

    let service = RepositoryService::new(&state.database);
    let collaborator = service
        .add_collaborator(repo_id, user_id, body.role, caller_id)
        .await?;

    Ok(HttpResponse::Created().json(CollaboratorResponse::from(collaborator)))
}

/// Remove a collaborator from a repository.
///
/// Requires AdministerRepository permission.
/// Requires a valid session cookie.
#[utoipa::path(
    delete,
    path = "/api/v1/repos/{repo_id}/collaborators/{user_id}",
    tag = "repositories",
    params(
        ("repo_id" = String, Path, description = "Repository ID"),
        ("user_id" = String, Path, description = "User ID to remove")
    ),
    responses(
        (status = 204, description = "Collaborator removed"),
        (status = 401, description = "Not authenticated"),
        (status = 403, description = "Not authorized"),
        (status = 404, description = "Not found")
    )
)]
#[delete("/api/v1/repos/{repo_id}/collaborators/{user_id}")]
pub async fn remove_collaborator(
    state: web::Data<AppState>,
    path: web::Path<(String, String)>,
    req: actix_web::HttpRequest,
) -> Result<HttpResponse, AppError> {
    let caller_id = state.authorize_request(&req).await?;
    let (repo_id_str, user_id_str) = path.into_inner();

    let repo_id = parse_repo_id(&repo_id_str)?;
    let user_id = uuid::Uuid::parse_str(&user_id_str)
        .map_err(|_| DomainError::InvalidOperation("invalid user ID".to_string()))?;
    let user_id = UserId::from_uuid(user_id);

    let service = RepositoryService::new(&state.database);
    service
        .remove_collaborator(repo_id, user_id, caller_id)
        .await?;

    Ok(HttpResponse::NoContent().finish())
}

/// Parse repository ID from path parameter.
fn parse_repo_id(path: &str) -> Result<RepositoryId, AppError> {
    let uuid = uuid::Uuid::parse_str(path)
        .map_err(|_| DomainError::InvalidOperation("invalid repository ID".to_string()))?;
    Ok(RepositoryId::from_uuid(uuid))
}

#[cfg(test)]
mod tests {
    use actix_web::{App, test, web};
    use std::sync::Arc;
    use sourcelab_database::{Database, DatabaseConfig};
    use crate::{AppState, ServerConfig, routes};

    #[actix_web::test]
    async fn test_list_collaborators_requires_auth() {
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
            .uri("/api/v1/repos/00000000-0000-0000-0000-000000000000/collaborators")
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 401);
    }
}
