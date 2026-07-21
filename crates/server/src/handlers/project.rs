//! Project HTTP handlers.

use actix_web::{HttpResponse, delete, get, post, put, web};
use serde::{Deserialize, Serialize};
use sourcelab_domain::{DomainError, OrganisationId, Project, ProjectId, UserId};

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
/// Requires `X-User-Id` header.
#[utoipa::path(
    get,
    path = "/api/v1/organisations/{org_id}/projects",
    tag = "projects",
    params(
        ("org_id" = String, Path, description = "Organisation ID"),
        ("X-User-Id" = String, Header, description = "Current user ID")
    ),
    responses(
        (status = 200, description = "List of projects", body = Vec<ProjectResponse>),
        (status = 401, description = "Missing user ID"),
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
    let caller_id = extract_user_id(&req)?;
    let org_id = parse_org_id(&path)?;

    let service = ProjectService::new(&state.database);
    let projects = service.list_by_organisation(org_id, caller_id).await?;

    let responses: Vec<ProjectResponse> = projects.into_iter().map(ProjectResponse::from).collect();
    Ok(HttpResponse::Ok().json(responses))
}

/// Create a new project in an organisation.
///
/// Requires ManageProject permission.
/// Requires `X-User-Id` header.
#[utoipa::path(
    post,
    path = "/api/v1/organisations/{org_id}/projects",
    tag = "projects",
    params(
        ("org_id" = String, Path, description = "Organisation ID"),
        ("X-User-Id" = String, Header, description = "Current user ID")
    ),
    request_body = CreateProjectRequest,
    responses(
        (status = 201, description = "Project created", body = ProjectResponse),
        (status = 400, description = "Invalid request"),
        (status = 401, description = "Missing user ID"),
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
    let caller_id = extract_user_id(&req)?;
    let org_id = parse_org_id(&path)?;

    let service = ProjectService::new(&state.database);
    let project = service
        .create(org_id, &body.slug, &body.name, caller_id)
        .await?;

    Ok(HttpResponse::Created().json(ProjectResponse::from(project)))
}

/// Get a project by ID.
///
/// Requires `X-User-Id` header.
#[utoipa::path(
    get,
    path = "/api/v1/organisations/{org_id}/projects/{project_id}",
    tag = "projects",
    params(
        ("org_id" = String, Path, description = "Organisation ID"),
        ("project_id" = String, Path, description = "Project ID"),
        ("X-User-Id" = String, Header, description = "Current user ID")
    ),
    responses(
        (status = 200, description = "Project found", body = ProjectResponse),
        (status = 401, description = "Missing user ID"),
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
    let caller_id = extract_user_id(&req)?;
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
/// Requires `X-User-Id` header.
#[utoipa::path(
    put,
    path = "/api/v1/organisations/{org_id}/projects/{project_id}",
    tag = "projects",
    params(
        ("org_id" = String, Path, description = "Organisation ID"),
        ("project_id" = String, Path, description = "Project ID"),
        ("X-User-Id" = String, Header, description = "Current user ID")
    ),
    request_body = UpdateProjectRequest,
    responses(
        (status = 200, description = "Project updated", body = ProjectResponse),
        (status = 401, description = "Missing user ID"),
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
    let caller_id = extract_user_id(&req)?;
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
/// Requires `X-User-Id` header.
#[utoipa::path(
    delete,
    path = "/api/v1/organisations/{org_id}/projects/{project_id}",
    tag = "projects",
    params(
        ("org_id" = String, Path, description = "Organisation ID"),
        ("project_id" = String, Path, description = "Project ID"),
        ("X-User-Id" = String, Header, description = "Current user ID")
    ),
    responses(
        (status = 204, description = "Project deleted"),
        (status = 401, description = "Missing user ID"),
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
    let caller_id = extract_user_id(&req)?;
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

/// Parse organisation ID from path parameter.
fn parse_org_id(path: &str) -> Result<OrganisationId, AppError> {
    let uuid = uuid::Uuid::parse_str(path)
        .map_err(|_| DomainError::InvalidOperation("invalid organisation ID".to_string()))?;
    Ok(OrganisationId::from_uuid(uuid))
}
