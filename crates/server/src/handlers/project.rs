//! Project HTTP handlers.

use actix_web::{HttpResponse, delete, get, post, put, web};
use serde::{Deserialize, Serialize};
use sourcelab_domain::{DomainError, OrganisationId, Project, ProjectId};

use crate::{error::AppError, services::ProjectService, state::AppState};

/// Request body for creating a project.
#[derive(Debug, Deserialize, Serialize, utoipa::ToSchema)]
pub struct CreateProjectRequest {
    /// Project slug (URL-friendly identifier).
    pub slug: String,
    /// Human-readable project name.
    pub name: String,
}

/// Request body for updating a project.
#[derive(Debug, Deserialize, Serialize, utoipa::ToSchema)]
pub struct UpdateProjectRequest {
    /// Project slug (URL-friendly identifier).
    pub slug: String,
    /// Human-readable project name.
    pub name: String,
}

/// Project response.
#[derive(Debug, Serialize, utoipa::ToSchema)]
pub struct ProjectResponse {
    pub id: String,
    pub organisation_id: String,
    pub slug: String,
    pub name: String,
    pub created_at: String,
}

impl From<Project> for ProjectResponse {
    fn from(p: Project) -> Self {
        Self {
            id: p.id.as_uuid().to_string(),
            organisation_id: p.organisation_id.as_uuid().to_string(),
            slug: p.slug,
            name: p.name,
            created_at: p.created_at.to_rfc3339(),
        }
    }
}

/// List projects in an organisation.
///
/// Requires a valid session cookie.
#[utoipa::path(
    get,
    path = "/api/v1/organisations/{org_id}/projects",
    tag = "projects",
    params(
        ("org_id" = String, Path, description = "Organisation ID")
    ),
    responses(
        (status = 200, description = "List of projects", body = Vec<ProjectResponse>),
        (status = 401, description = "Not authenticated"),
        (status = 403, description = "Not authorized"),
        (status = 404, description = "Organisation not found")
    )
)]
#[get("/api/v1/organisations/{org_id}/projects")]
pub async fn list_projects(
    state: web::Data<AppState>,
    path: web::Path<String>,
    req: actix_web::HttpRequest,
) -> Result<HttpResponse, AppError> {
    let caller_id = state.authorize_request(&req).await?;
    let org_id = parse_org_id(&path)?;

    let service = ProjectService::new(&state.database);
    let projects = service.list_by_organisation(org_id, caller_id).await?;

    let responses: Vec<ProjectResponse> = projects.into_iter().map(ProjectResponse::from).collect();
    Ok(HttpResponse::Ok().json(responses))
}

/// Create a new project in an organisation.
///
/// Requires ManageProject permission.
/// Requires a valid session cookie.
#[utoipa::path(
    post,
    path = "/api/v1/organisations/{org_id}/projects",
    tag = "projects",
    params(
        ("org_id" = String, Path, description = "Organisation ID")
    ),
    request_body = CreateProjectRequest,
    responses(
        (status = 201, description = "Project created", body = ProjectResponse),
        (status = 400, description = "Invalid request"),
        (status = 401, description = "Not authenticated"),
        (status = 403, description = "Not authorized"),
        (status = 404, description = "Organisation not found"),
        (status = 422, description = "Validation error")
    )
)]
#[post("/api/v1/organisations/{org_id}/projects")]
pub async fn create_project(
    state: web::Data<AppState>,
    path: web::Path<String>,
    body: web::Json<CreateProjectRequest>,
    req: actix_web::HttpRequest,
) -> Result<HttpResponse, AppError> {
    let caller_id = state.authorize_request(&req).await?;
    let org_id = parse_org_id(&path)?;

    let service = ProjectService::new(&state.database);
    let project = service
        .create(org_id, &body.slug, &body.name, caller_id)
        .await?;

    Ok(HttpResponse::Created().json(ProjectResponse::from(project)))
}

/// Get a project by ID.
///
/// Requires a valid session cookie.
#[utoipa::path(
    get,
    path = "/api/v1/organisations/{org_id}/projects/{project_id}",
    tag = "projects",
    params(
        ("org_id" = String, Path, description = "Organisation ID"),
        ("project_id" = String, Path, description = "Project ID")
    ),
    responses(
        (status = 200, description = "Project found", body = ProjectResponse),
        (status = 401, description = "Not authenticated"),
        (status = 403, description = "Not authorized"),
        (status = 404, description = "Not found")
    )
)]
#[get("/api/v1/organisations/{org_id}/projects/{project_id}")]
pub async fn get_project(
    state: web::Data<AppState>,
    path: web::Path<(String, String)>,
    req: actix_web::HttpRequest,
) -> Result<HttpResponse, AppError> {
    let caller_id = state.authorize_request(&req).await?;
    let (org_id, project_id_str) = path.into_inner();

    let project_id = uuid::Uuid::parse_str(&project_id_str)
        .map_err(|_| DomainError::InvalidOperation("invalid project ID".to_string()))?;
    let project_id = ProjectId::from_uuid(project_id);

    let service = ProjectService::new(&state.database);
    let project = service.get(project_id, caller_id).await?;

    // Validate org_id matches project's organisation (IDOR protection)
    if project.organisation_id.as_str() != org_id {
        return Err(DomainError::NotFound(format!("project {project_id:?}")).into());
    }

    Ok(HttpResponse::Ok().json(ProjectResponse::from(project)))
}

/// Update a project.
///
/// Requires ManageProject permission.
/// Requires a valid session cookie.
#[utoipa::path(
    put,
    path = "/api/v1/organisations/{org_id}/projects/{project_id}",
    tag = "projects",
    params(
        ("org_id" = String, Path, description = "Organisation ID"),
        ("project_id" = String, Path, description = "Project ID")
    ),
    request_body = UpdateProjectRequest,
    responses(
        (status = 200, description = "Project updated", body = ProjectResponse),
        (status = 401, description = "Not authenticated"),
        (status = 403, description = "Not authorized"),
        (status = 404, description = "Not found"),
        (status = 422, description = "Validation error")
    )
)]
#[put("/api/v1/organisations/{org_id}/projects/{project_id}")]
pub async fn update_project(
    state: web::Data<AppState>,
    path: web::Path<(String, String)>,
    body: web::Json<UpdateProjectRequest>,
    req: actix_web::HttpRequest,
) -> Result<HttpResponse, AppError> {
    let caller_id = state.authorize_request(&req).await?;
    let (org_id, project_id_str) = path.into_inner();

    let project_id = uuid::Uuid::parse_str(&project_id_str)
        .map_err(|_| DomainError::InvalidOperation("invalid project ID".to_string()))?;
    let project_id = ProjectId::from_uuid(project_id);

    let service = ProjectService::new(&state.database);
    let project = service.get(project_id, caller_id).await?;

    // Validate org_id matches project's organisation (IDOR protection)
    if project.organisation_id.as_str() != org_id {
        return Err(DomainError::NotFound(format!("project {project_id:?}")).into());
    }

    let project = service
        .update(project_id, &body.slug, &body.name, caller_id)
        .await?;

    Ok(HttpResponse::Ok().json(ProjectResponse::from(project)))
}

/// Delete a project.
///
/// Requires ManageProject permission.
/// Requires a valid session cookie.
#[utoipa::path(
    delete,
    path = "/api/v1/organisations/{org_id}/projects/{project_id}",
    tag = "projects",
    params(
        ("org_id" = String, Path, description = "Organisation ID"),
        ("project_id" = String, Path, description = "Project ID")
    ),
    responses(
        (status = 204, description = "Project deleted"),
        (status = 401, description = "Not authenticated"),
        (status = 403, description = "Not authorized"),
        (status = 404, description = "Not found")
    )
)]
#[delete("/api/v1/organisations/{org_id}/projects/{project_id}")]
pub async fn delete_project(
    state: web::Data<AppState>,
    path: web::Path<(String, String)>,
    req: actix_web::HttpRequest,
) -> Result<HttpResponse, AppError> {
    let caller_id = state.authorize_request(&req).await?;
    let (org_id, project_id_str) = path.into_inner();

    let project_id = uuid::Uuid::parse_str(&project_id_str)
        .map_err(|_| DomainError::InvalidOperation("invalid project ID".to_string()))?;
    let project_id = ProjectId::from_uuid(project_id);

    let service = ProjectService::new(&state.database);
    let project = service.get(project_id, caller_id).await?;

    // Validate org_id matches project's organisation (IDOR protection)
    if project.organisation_id.as_str() != org_id {
        return Err(DomainError::NotFound(format!("project {project_id:?}")).into());
    }

    service.delete(project_id, caller_id).await?;

    Ok(HttpResponse::NoContent().finish())
}

/// List projects the authenticated user has access to.
///
/// Requires a valid session cookie.
#[utoipa::path(
    get,
    path = "/api/v1/user/projects",
    tag = "projects",
    responses(
        (status = 200, description = "List of projects", body = Vec<ProjectResponse>),
        (status = 401, description = "Not authenticated")
    )
)]
#[get("/api/v1/user/projects")]
pub async fn list_user_projects(
    state: web::Data<AppState>,
    req: actix_web::HttpRequest,
) -> Result<HttpResponse, AppError> {
    let caller_id = state.authorize_request(&req).await?;

    let service = ProjectService::new(&state.database);
    let projects = service.list_for_user(caller_id).await?;

    let responses: Vec<ProjectResponse> = projects.into_iter().map(ProjectResponse::from).collect();
    Ok(HttpResponse::Ok().json(responses))
}

/// Get or create a default project for the authenticated user.
///
/// If the user has no projects, creates a default organisation and project.
/// Requires a valid session cookie.
#[utoipa::path(
    get,
    path = "/api/v1/user/default-project",
    tag = "projects",
    responses(
        (status = 200, description = "Default project", body = ProjectResponse),
        (status = 401, description = "Not authenticated")
    )
)]
#[get("/api/v1/user/default-project")]
pub async fn get_or_create_default_project(
    state: web::Data<AppState>,
    req: actix_web::HttpRequest,
) -> Result<HttpResponse, AppError> {
    let caller_id = state.authorize_request(&req).await?;

    let service = ProjectService::new(&state.database);
    let project = service.get_or_create_default(caller_id).await?;

    Ok(HttpResponse::Ok().json(ProjectResponse::from(project)))
}

/// Parse organisation ID from path parameter.
fn parse_org_id(path: &str) -> Result<OrganisationId, AppError> {
    let uuid = uuid::Uuid::parse_str(path)
        .map_err(|_| DomainError::InvalidOperation("invalid organisation ID".to_string()))?;
    Ok(OrganisationId::from_uuid(uuid))
}
mod tests {
    use super::*;
    use actix_web::{App, test, web};
    use std::sync::Arc;
    use sourcelab_database::{Database, DatabaseConfig};
    use crate::{AppState, ServerConfig, routes};

    #[tokio::test]
    async fn test_parse_org_id_valid() {
        assert!(parse_org_id("00000000-0000-0000-0000-000000000001").is_ok());
    }

    #[tokio::test]
    async fn test_parse_org_id_invalid() {
        assert!(parse_org_id("bad").is_err());
    }

    #[actix_web::test]
    async fn test_list_projects_requires_auth() {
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
            .uri("/api/v1/organisations/00000000-0000-0000-0000-000000000000/projects")
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 401);
    }
}
