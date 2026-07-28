//! Project HTTP handlers.

use actix_web::{HttpResponse, delete, get, post, put, web};
use serde::{Deserialize, Serialize};
use sourcelab_domain::{DomainError, OrganisationId, ProjectId};
use sourcelab_organisations::{MembershipRepository, Permission};
use sourcelab_repositories::Project;

use crate::{error::AppError, state::AppState};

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
    let conn = state.database.connection();
    let project_repo = sourcelab_repositories::ProjectRepository::new(conn);
    let membership_repo = MembershipRepository::new(conn);
    let membership = membership_repo
        .find_by_org_and_user(org_id, caller_id)
        .await
        .map_err(DomainError::from)?
        .ok_or_else(|| {
            DomainError::PermissionDenied("not a member of this organisation".to_string())
        })?;
    if !membership.role.allows(Permission::ViewRepository) {
        return Err(DomainError::PermissionDenied("insufficient permissions".to_string()).into());
    }
    let projects = project_repo.list_by_organisation(org_id).await.map_err(DomainError::from)?;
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
    let conn = state.database.connection();
    let project_repo = sourcelab_repositories::ProjectRepository::new(conn);
    let membership_repo = MembershipRepository::new(conn);

    // Validate inputs
    if body.slug.is_empty() || body.slug.len() > 255 {
        return Err(AppError(DomainError::InvalidOperation(
            "slug must be between 1 and 255 characters".to_string(),
        )));
    }
    if body.name.is_empty() || body.name.len() > 255 {
        return Err(AppError(DomainError::InvalidOperation(
            "name must be between 1 and 255 characters".to_string(),
        )));
    }

    // Check caller permission
    let membership = membership_repo
        .find_by_org_and_user(org_id, caller_id)
        .await
        .map_err(DomainError::from)?
        .ok_or_else(|| {
            DomainError::PermissionDenied("not a member of this organisation".to_string())
        })?;
    if !membership.role.allows(Permission::ManageProject) {
        return Err(AppError(DomainError::PermissionDenied(
            "insufficient permissions to create projects".to_string(),
        )));
    }

    let project = project_repo.create(org_id, &body.slug, &body.name).await.map_err(DomainError::from)?;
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
    let conn = state.database.connection();
    let project_repo = sourcelab_repositories::ProjectRepository::new(conn);
    let membership_repo = MembershipRepository::new(conn);

    let project = project_repo
        .find_by_id(project_id)
        .await
        .map_err(DomainError::from)?
        .ok_or_else(|| DomainError::NotFound(format!("project {project_id:?}")))?;

    // Check caller is a member of the parent organisation
    let membership = membership_repo
        .find_by_org_and_user(project.organisation_id, caller_id)
        .await
        .map_err(DomainError::from)?
        .ok_or_else(|| {
            DomainError::PermissionDenied("not a member of this organisation".to_string())
        })?;
    if !membership.role.allows(Permission::ViewRepository) {
        return Err(AppError(DomainError::PermissionDenied("insufficient permissions".to_string())));
    }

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
    let conn = state.database.connection();
    let project_repo = sourcelab_repositories::ProjectRepository::new(conn);
    let membership_repo = MembershipRepository::new(conn);

    let project = project_repo
        .find_by_id(project_id)
        .await
        .map_err(DomainError::from)?
        .ok_or_else(|| DomainError::NotFound(format!("project {project_id:?}")))?;

    // Check caller permission
    let membership = membership_repo
        .find_by_org_and_user(project.organisation_id, caller_id)
        .await
        .map_err(DomainError::from)?
        .ok_or_else(|| {
            DomainError::PermissionDenied("not a member of this organisation".to_string())
        })?;
    if !membership.role.allows(Permission::ManageProject) {
        return Err(AppError(DomainError::PermissionDenied(
            "insufficient permissions to manage projects".to_string(),
        )));
    }

    // Validate org_id matches project's organisation (IDOR protection)
    if project.organisation_id.as_str() != org_id {
        return Err(DomainError::NotFound(format!("project {project_id:?}")).into());
    }

    let project = project_repo.update(project_id, &body.slug, &body.name).await.map_err(DomainError::from)?;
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
    let conn = state.database.connection();
    let project_repo = sourcelab_repositories::ProjectRepository::new(conn);
    let membership_repo = MembershipRepository::new(conn);

    let project = project_repo
        .find_by_id(project_id)
        .await
        .map_err(DomainError::from)?
        .ok_or_else(|| DomainError::NotFound(format!("project {project_id:?}")))?;

    // Check caller permission
    let membership = membership_repo
        .find_by_org_and_user(project.organisation_id, caller_id)
        .await
        .map_err(DomainError::from)?
        .ok_or_else(|| {
            DomainError::PermissionDenied("not a member of this organisation".to_string())
        })?;
    if !membership.role.allows(Permission::ManageProject) {
        return Err(AppError(DomainError::PermissionDenied(
            "insufficient permissions to manage projects".to_string(),
        )));
    }

    // Validate org_id matches project's organisation (IDOR protection)
    if project.organisation_id.as_str() != org_id {
        return Err(DomainError::NotFound(format!("project {project_id:?}")).into());
    }

    project_repo.delete(project_id).await.map_err(DomainError::from)?;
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
    let conn = state.database.connection();
    let project_repo = sourcelab_repositories::ProjectRepository::new(conn);
    let membership_repo = MembershipRepository::new(conn);
    let memberships = membership_repo.list_by_user(caller_id).await.map_err(DomainError::from)?;
    let mut all_projects = Vec::new();
    for mship in &memberships {
        let projects = project_repo
            .list_by_organisation(mship.organisation_id)
            .await
            .map_err(DomainError::from)?;
        all_projects.extend(projects);
    }
    let responses: Vec<ProjectResponse> = all_projects.into_iter().map(ProjectResponse::from).collect();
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
    let conn = state.database.connection();
    let project_repo = sourcelab_repositories::ProjectRepository::new(conn);
    let membership_repo = MembershipRepository::new(conn);
    let memberships = membership_repo.list_by_user(caller_id).await.map_err(DomainError::from)?;

    // Try to find an existing project for the user
    for mship in &memberships {
        let projects = project_repo
            .list_by_organisation(mship.organisation_id)
            .await
            .map_err(DomainError::from)?;
        if let Some(project) = projects.into_iter().next() {
            return Ok(HttpResponse::Ok().json(ProjectResponse::from(project)));
        }
    }

    // No projects found - create a default organisation and project
    let org_repo = sourcelab_organisations::OrganisationRepository::new(conn);
    let slug = format!("default-{}", caller_id.as_uuid().as_simple());
    let org = org_repo
        .create(&slug, "Default Organisation")
        .await
        .map_err(DomainError::from)?;

    membership_repo
        .create(org.id, caller_id, sourcelab_organisations::MembershipRole::Owner)
        .await
        .map_err(DomainError::from)?;

    let project = project_repo
        .create(org.id, "default", "Default Project")
        .await
        .map_err(DomainError::from)?;

    Ok(HttpResponse::Ok().json(ProjectResponse::from(project)))
}

/// Parse organisation ID from path parameter.
fn parse_org_id(path: &str) -> Result<OrganisationId, AppError> {
    let uuid = uuid::Uuid::parse_str(path)
        .map_err(|_| DomainError::InvalidOperation("invalid organisation ID".to_string()))?;
    Ok(OrganisationId::from_uuid(uuid))
}

#[cfg(test)]
mod tests {
    use super::*;
    use actix_web::{App, test};
    use std::sync::Arc;
    use sourcelab_database::{Database, DatabaseConfig};
    use crate::{ServerConfig, routes};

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

    #[actix_web::test]
    async fn test_list_projects_success_empty() {
        let db_config = DatabaseConfig {
            url: "sqlite::memory:".to_string(), max_connections: 1, min_connections: 1, ..Default::default()
        };
        let database = Database::new(db_config).await.unwrap();
        database.apply_sqlite_pragmas().await.unwrap();
        sourcelab_migration::run_migrations(database.connection()).await.unwrap();
        let config = ServerConfig {
            public_url: "http://localhost:8080".to_string(),
            allowed_origins: vec!["http://localhost:8080".to_string()],
            ..Default::default()
        };
        let state = AppState::new(Arc::new(database), config, None);
        let app = test::init_service(
            App::new().app_data(web::Data::new(state)).configure(routes::configure)
        ).await;

        // Register user
        let body = serde_json::json!({
            "username": "projuser",
            "email": "projuser@test.com",
            "password": "testpassword123"
        });
        let req = test::TestRequest::post()
            .uri("/api/v1/auth/register")
            .insert_header(("Origin", "http://localhost:8080"))
            .set_json(&body)
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 201);
        let all_cookies: Vec<String> = resp
            .headers()
            .get_all("set-cookie")
            .filter_map(|v| v.to_str().ok().map(|s| s.to_string()))
            .collect();
        let session = all_cookies.iter().find(|c| c.contains("sourcelab_session")).unwrap()
            .split(';').next().unwrap().split_once('=').unwrap().1.to_string();
        let csrf = all_cookies.iter().find(|c| c.contains("sourcelab_csrf")).unwrap()
            .split(';').next().unwrap().split_once('=').unwrap().1.to_string();

        // Create org
        let org_body = serde_json::json!({"slug": "test-org", "name": "Test Org"});
        let req = test::TestRequest::post()
            .uri("/api/v1/organisations")
            .insert_header(("Origin", "http://localhost:8080"))
            .insert_header(("X-CSRF-Token", csrf.clone()))
            .cookie(actix_web::cookie::Cookie::new("sourcelab_session", session.clone()))
            .set_json(&org_body)
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 201);
        let org: serde_json::Value = test::read_body_json(resp).await;
        let org_id = org["id"].as_str().unwrap().to_string();

        // Create a project in that org
        let proj_body = serde_json::json!({"slug": "my-project", "name": "My Project"});
        let uri = format!("/api/v1/organisations/{}/projects", org_id);
        let req = test::TestRequest::post()
            .uri(&uri)
            .insert_header(("Origin", "http://localhost:8080"))
            .insert_header(("X-CSRF-Token", csrf.clone()))
            .cookie(actix_web::cookie::Cookie::new("sourcelab_session", session.clone()))
            .set_json(&proj_body)
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 201);
        let created: serde_json::Value = test::read_body_json(resp).await;
        assert_eq!(created["slug"], "my-project");
        assert_eq!(created["name"], "My Project");
    }

    #[actix_web::test]
    async fn test_list_projects_invalid_org_id() {
        let db_config = DatabaseConfig {
            url: "sqlite::memory:".to_string(), max_connections: 1, min_connections: 1, ..Default::default()
        };
        let database = Database::new(db_config).await.unwrap();
        database.apply_sqlite_pragmas().await.unwrap();
        sourcelab_migration::run_migrations(database.connection()).await.unwrap();
        let config = ServerConfig {
            public_url: "http://localhost:8080".to_string(),
            allowed_origins: vec!["http://localhost:8080".to_string()],
            ..Default::default()
        };
        let state = AppState::new(Arc::new(database), config, None);
        let app = test::init_service(
            App::new().app_data(web::Data::new(state)).configure(routes::configure)
        ).await;

        // Register user
        let body = serde_json::json!({
            "username": "projuser2",
            "email": "projuser2@test.com",
            "password": "testpassword123"
        });
        let req = test::TestRequest::post()
            .uri("/api/v1/auth/register")
            .insert_header(("Origin", "http://localhost:8080"))
            .set_json(&body)
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 201);
        let all_cookies: Vec<String> = resp
            .headers()
            .get_all("set-cookie")
            .filter_map(|v| v.to_str().ok().map(|s| s.to_string()))
            .collect();
        let session = all_cookies.iter().find(|c| c.contains("sourcelab_session")).unwrap()
            .split(';').next().unwrap().split_once('=').unwrap().1.to_string();

        // Invalid org ID in path
        let req = test::TestRequest::get()
            .uri("/api/v1/organisations/invalid-org-id/projects")
            .cookie(actix_web::cookie::Cookie::new("sourcelab_session", session))
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 422);
    }

    #[actix_web::test]
    async fn test_create_project_requires_csrf() {
        let db_config = DatabaseConfig {
            url: "sqlite::memory:".to_string(), max_connections: 1, min_connections: 1, ..Default::default()
        };
        let database = Database::new(db_config).await.unwrap();
        database.apply_sqlite_pragmas().await.unwrap();
        sourcelab_migration::run_migrations(database.connection()).await.unwrap();
        let config = ServerConfig {
            public_url: "http://localhost:8080".to_string(),
            allowed_origins: vec!["http://localhost:8080".to_string()],
            ..Default::default()
        };
        let state = AppState::new(Arc::new(database), config, None);
        let app = test::init_service(
            App::new().app_data(web::Data::new(state)).configure(routes::configure)
        ).await;

        // Register user and create org
        let body = serde_json::json!({"username": "projuser3", "email": "projuser3@test.com", "password": "testpassword123"});
        let req = test::TestRequest::post().uri("/api/v1/auth/register")
            .insert_header(("Origin", "http://localhost:8080")).set_json(&body).to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 201);
        let all_cookies: Vec<String> = resp.headers().get_all("set-cookie")
            .filter_map(|v| v.to_str().ok().map(|s| s.to_string())).collect();
        let session = all_cookies.iter().find(|c| c.contains("sourcelab_session")).unwrap()
            .split(';').next().unwrap().split_once('=').unwrap().1.to_string();
        let csrf = all_cookies.iter().find(|c| c.contains("sourcelab_csrf")).unwrap()
            .split(';').next().unwrap().split_once('=').unwrap().1.to_string();

        // Create org
        let org_body = serde_json::json!({"slug": "test-org2", "name": "Test Org 2"});
        let req = test::TestRequest::post().uri("/api/v1/organisations")
            .insert_header(("Origin", "http://localhost:8080"))
            .insert_header(("X-CSRF-Token", csrf.clone()))
            .cookie(actix_web::cookie::Cookie::new("sourcelab_session", session.clone()))
            .set_json(&org_body).to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 201);
        let org: serde_json::Value = test::read_body_json(resp).await;
        let org_id = org["id"].as_str().unwrap().to_string();

        // Create project WITHOUT CSRF - should get 403
        let proj_body = serde_json::json!({"slug": "no-csrf", "name": "No CSRF"});
        let uri = format!("/api/v1/organisations/{}/projects", org_id);
        let req = test::TestRequest::post().uri(&uri)
            .insert_header(("Origin", "http://localhost:8080"))
            .cookie(actix_web::cookie::Cookie::new("sourcelab_session", session.clone()))
            .set_json(&proj_body).to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 403);
    }

    #[actix_web::test]
    async fn test_get_project_invalid_id() {
        let db_config = DatabaseConfig {
            url: "sqlite::memory:".to_string(), max_connections: 1, min_connections: 1, ..Default::default()
        };
        let database = Database::new(db_config).await.unwrap();
        database.apply_sqlite_pragmas().await.unwrap();
        sourcelab_migration::run_migrations(database.connection()).await.unwrap();
        let config = ServerConfig {
            public_url: "http://localhost:8080".to_string(),
            allowed_origins: vec!["http://localhost:8080".to_string()],
            ..Default::default()
        };
        let state = AppState::new(Arc::new(database), config, None);
        let app = test::init_service(
            App::new().app_data(web::Data::new(state)).configure(routes::configure)
        ).await;

        // Register user
        let body = serde_json::json!({"username": "getuser", "email": "getuser@test.com", "password": "testpassword123"});
        let req = test::TestRequest::post().uri("/api/v1/auth/register")
            .insert_header(("Origin", "http://localhost:8080")).set_json(&body).to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 201);
        let all_cookies: Vec<String> = resp.headers().get_all("set-cookie")
            .filter_map(|v| v.to_str().ok().map(|s| s.to_string())).collect();
        let session = all_cookies.iter().find(|c| c.contains("sourcelab_session")).unwrap()
            .split(';').next().unwrap().split_once('=').unwrap().1.to_string();

        // Get non-existent project with valid org_id
        let req = test::TestRequest::get()
            .uri("/api/v1/organisations/00000000-0000-0000-0000-000000000001/projects/00000000-0000-0000-0000-000000009999")
            .cookie(actix_web::cookie::Cookie::new("sourcelab_session", session))
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 404);
    }

    #[actix_web::test]
    async fn test_delete_project_requires_csrf() {
        let db_config = DatabaseConfig {
            url: "sqlite::memory:".to_string(), max_connections: 1, min_connections: 1, ..Default::default()
        };
        let database = Database::new(db_config).await.unwrap();
        database.apply_sqlite_pragmas().await.unwrap();
        sourcelab_migration::run_migrations(database.connection()).await.unwrap();
        let config = ServerConfig {
            public_url: "http://localhost:8080".to_string(),
            allowed_origins: vec!["http://localhost:8080".to_string()],
            ..Default::default()
        };
        let state = AppState::new(Arc::new(database), config, None);
        let app = test::init_service(
            App::new().app_data(web::Data::new(state)).configure(routes::configure)
        ).await;

        // Register, create org, create project
        let body = serde_json::json!({"username": "deluser", "email": "deluser@test.com", "password": "testpassword123"});
        let req = test::TestRequest::post().uri("/api/v1/auth/register")
            .insert_header(("Origin", "http://localhost:8080")).set_json(&body).to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 201);
        let all_cookies: Vec<String> = resp.headers().get_all("set-cookie")
            .filter_map(|v| v.to_str().ok().map(|s| s.to_string())).collect();
        let session = all_cookies.iter().find(|c| c.contains("sourcelab_session")).unwrap()
            .split(';').next().unwrap().split_once('=').unwrap().1.to_string();
        let csrf = all_cookies.iter().find(|c| c.contains("sourcelab_csrf")).unwrap()
            .split(';').next().unwrap().split_once('=').unwrap().1.to_string();

        let org_body = serde_json::json!({"slug": "del-org", "name": "Del Org"});
        let req = test::TestRequest::post().uri("/api/v1/organisations")
            .insert_header(("Origin", "http://localhost:8080"))
            .insert_header(("X-CSRF-Token", csrf.clone()))
            .cookie(actix_web::cookie::Cookie::new("sourcelab_session", session.clone()))
            .set_json(&org_body).to_request();
        let resp = test::call_service(&app, req).await;
        let org: serde_json::Value = test::read_body_json(resp).await;
        let org_id = org["id"].as_str().unwrap().to_string();

        let proj_body = serde_json::json!({"slug": "del-proj", "name": "Del Proj"});
        let uri = format!("/api/v1/organisations/{}/projects", org_id);
        let req = test::TestRequest::post().uri(&uri)
            .insert_header(("Origin", "http://localhost:8080"))
            .insert_header(("X-CSRF-Token", csrf.clone()))
            .cookie(actix_web::cookie::Cookie::new("sourcelab_session", session.clone()))
            .set_json(&proj_body).to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 201);
        let proj: serde_json::Value = test::read_body_json(resp).await;
        let proj_id = proj["id"].as_str().unwrap().to_string();

        // DELETE without CSRF should fail
        let uri = format!("/api/v1/organisations/{}/projects/{}", org_id, proj_id);
        let req = test::TestRequest::delete().uri(&uri)
            .insert_header(("Origin", "http://localhost:8080"))
            .cookie(actix_web::cookie::Cookie::new("sourcelab_session", session))
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 403);
    }

    #[actix_web::test]
    async fn test_get_or_create_default_project_success() {
        let db_config = DatabaseConfig {
            url: "sqlite::memory:".to_string(), max_connections: 1, min_connections: 1, ..Default::default()
        };
        let database = Database::new(db_config).await.unwrap();
        database.apply_sqlite_pragmas().await.unwrap();
        sourcelab_migration::run_migrations(database.connection()).await.unwrap();
        let config = ServerConfig {
            public_url: "http://localhost:8080".to_string(),
            allowed_origins: vec!["http://localhost:8080".to_string()],
            ..Default::default()
        };
        let state = AppState::new(Arc::new(database), config, None);
        let app = test::init_service(
            App::new().app_data(web::Data::new(state)).configure(routes::configure)
        ).await;

        let body = serde_json::json!({"username": "defaultuser", "email": "defaultuser@test.com", "password": "testpassword123"});
        let req = test::TestRequest::post().uri("/api/v1/auth/register")
            .insert_header(("Origin", "http://localhost:8080")).set_json(&body).to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 201);
        let all_cookies: Vec<String> = resp.headers().get_all("set-cookie")
            .filter_map(|v| v.to_str().ok().map(|s| s.to_string())).collect();
        let session = all_cookies.iter().find(|c| c.contains("sourcelab_session")).unwrap()
            .split(';').next().unwrap().split_once('=').unwrap().1.to_string();

        let req = test::TestRequest::get()
            .uri("/api/v1/user/default-project")
            .cookie(actix_web::cookie::Cookie::new("sourcelab_session", session))
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 200);
        let body: serde_json::Value = test::read_body_json(resp).await;
        assert!(body["id"].is_string());
        assert_eq!(body["slug"], "default");
    }

    #[actix_web::test]
    async fn test_list_user_projects_success_empty() {
        let db_config = DatabaseConfig {
            url: "sqlite::memory:".to_string(), max_connections: 1, min_connections: 1, ..Default::default()
        };
        let database = Database::new(db_config).await.unwrap();
        database.apply_sqlite_pragmas().await.unwrap();
        sourcelab_migration::run_migrations(database.connection()).await.unwrap();
        let config = ServerConfig {
            public_url: "http://localhost:8080".to_string(),
            allowed_origins: vec!["http://localhost:8080".to_string()],
            ..Default::default()
        };
        let state = AppState::new(Arc::new(database), config, None);
        let app = test::init_service(
            App::new().app_data(web::Data::new(state)).configure(routes::configure)
        ).await;

        let body = serde_json::json!({"username": "listuser", "email": "listuser@test.com", "password": "testpassword123"});
        let req = test::TestRequest::post().uri("/api/v1/auth/register")
            .insert_header(("Origin", "http://localhost:8080")).set_json(&body).to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 201);
        let all_cookies: Vec<String> = resp.headers().get_all("set-cookie")
            .filter_map(|v| v.to_str().ok().map(|s| s.to_string())).collect();
        let session = all_cookies.iter().find(|c| c.contains("sourcelab_session")).unwrap()
            .split(';').next().unwrap().split_once('=').unwrap().1.to_string();

        let req = test::TestRequest::get()
            .uri("/api/v1/user/projects")
            .cookie(actix_web::cookie::Cookie::new("sourcelab_session", session))
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 200);
        let body: serde_json::Value = test::read_body_json(resp).await;
        assert_eq!(body, serde_json::json!([]), "expected empty project list");
    }
}
