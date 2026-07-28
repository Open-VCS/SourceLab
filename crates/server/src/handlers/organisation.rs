//! Organisation HTTP handlers.

use actix_web::{HttpResponse, delete, get, post, put, web};
use serde::{Deserialize, Serialize};
use sourcelab_domain::{DomainError, OrganisationId};

use sourcelab_organisations::Organisation;
use sourcelab_organisations::service::organisation::OrganisationService;
use crate::{error::AppError, state::AppState};

/// Request body for creating an organisation.
#[derive(Debug, Deserialize, Serialize, utoipa::ToSchema)]
pub struct CreateOrganisationRequest {
    /// Organisation slug (URL-friendly identifier).
    pub slug: String,
    /// Human-readable organisation name.
    pub name: String,
}

/// Request body for updating an organisation.
#[derive(Debug, Deserialize, Serialize, utoipa::ToSchema)]
pub struct UpdateOrganisationRequest {
    /// Organisation slug (URL-friendly identifier).
    pub slug: String,
    /// Human-readable organisation name.
    pub name: String,
}

/// Organisation response.
#[derive(Debug, Serialize, utoipa::ToSchema)]
pub struct OrganisationResponse {
    pub id: String,
    pub slug: String,
    pub name: String,
    pub created_at: String,
}

impl From<Organisation> for OrganisationResponse {
    fn from(org: Organisation) -> Self {
        Self {
            id: org.id.as_uuid().to_string(),
            slug: org.slug,
            name: org.name,
            created_at: org.created_at.to_rfc3339(),
        }
    }
}

/// List organisations the caller is a member of.
///
/// Requires a valid session cookie.
#[utoipa::path(
    get,
    path = "/api/v1/organisations",
    tag = "organisations",
    responses(
        (status = 200, description = "List of organisations", body = Vec<OrganisationResponse>),
        (status = 401, description = "Not authenticated"),
        (status = 403, description = "Not authorized")
    )
)]
#[get("/api/v1/organisations")]
pub async fn list_organisations(
    state: web::Data<AppState>,
    req: actix_web::HttpRequest,
) -> Result<HttpResponse, AppError> {
    let caller_id = state.authorize_request(&req).await?;

    let service = OrganisationService::new(&state.database);
    let orgs = service.list(caller_id).await?;

    let responses: Vec<OrganisationResponse> =
        orgs.into_iter().map(OrganisationResponse::from).collect();
    Ok(HttpResponse::Ok().json(responses))
}

/// Create a new organisation.
///
/// The caller becomes the Owner.
/// Requires a valid session cookie.
#[utoipa::path(
    post,
    path = "/api/v1/organisations",
    tag = "organisations",
    request_body = CreateOrganisationRequest,
    responses(
        (status = 201, description = "Organisation created", body = OrganisationResponse),
        (status = 400, description = "Invalid request"),
        (status = 401, description = "Not authenticated"),
        (status = 422, description = "Validation error")
    )
)]
#[post("/api/v1/organisations")]
pub async fn create_organisation(
    state: web::Data<AppState>,
    body: web::Json<CreateOrganisationRequest>,
    req: actix_web::HttpRequest,
) -> Result<HttpResponse, AppError> {
    let caller_id = state.authorize_request(&req).await?;

    let service = OrganisationService::new(&state.database);
    let org = service.create(&body.slug, &body.name, caller_id).await?;

    Ok(HttpResponse::Created().json(OrganisationResponse::from(org)))
}

/// Get an organisation by ID.
///
/// Requires a valid session cookie.
#[utoipa::path(
    get,
    path = "/api/v1/organisations/{org_id}",
    tag = "organisations",
    params(
        ("org_id" = String, Path, description = "Organisation ID")
    ),
    responses(
        (status = 200, description = "Organisation found", body = OrganisationResponse),
        (status = 401, description = "Not authenticated"),
        (status = 403, description = "Not authorized"),
        (status = 404, description = "Not found")
    )
)]
#[get("/api/v1/organisations/{org_id}")]
pub async fn get_organisation(
    state: web::Data<AppState>,
    path: web::Path<String>,
    req: actix_web::HttpRequest,
) -> Result<HttpResponse, AppError> {
    let caller_id = state.authorize_request(&req).await?;
    let org_id = parse_org_id(&path)?;

    let service = OrganisationService::new(&state.database);
    let org = service.get(org_id, caller_id).await?;

    Ok(HttpResponse::Ok().json(OrganisationResponse::from(org)))
}

/// Update an organisation.
///
/// Requires ManageOrganisation permission.
/// Requires a valid session cookie.
#[utoipa::path(
    put,
    path = "/api/v1/organisations/{org_id}",
    tag = "organisations",
    params(
        ("org_id" = String, Path, description = "Organisation ID")
    ),
    request_body = UpdateOrganisationRequest,
    responses(
        (status = 200, description = "Organisation updated", body = OrganisationResponse),
        (status = 401, description = "Not authenticated"),
        (status = 403, description = "Not authorized"),
        (status = 404, description = "Not found"),
        (status = 422, description = "Validation error")
    )
)]
#[put("/api/v1/organisations/{org_id}")]
pub async fn update_organisation(
    state: web::Data<AppState>,
    path: web::Path<String>,
    body: web::Json<UpdateOrganisationRequest>,
    req: actix_web::HttpRequest,
) -> Result<HttpResponse, AppError> {
    let caller_id = state.authorize_request(&req).await?;
    let org_id = parse_org_id(&path)?;

    let service = OrganisationService::new(&state.database);
    let org = service
        .update(org_id, &body.slug, &body.name, caller_id)
        .await?;

    Ok(HttpResponse::Ok().json(OrganisationResponse::from(org)))
}

/// Delete an organisation.
///
/// Requires ManageOrganisation permission.
/// Requires a valid session cookie.
#[utoipa::path(
    delete,
    path = "/api/v1/organisations/{org_id}",
    tag = "organisations",
    params(
        ("org_id" = String, Path, description = "Organisation ID")
    ),
    responses(
        (status = 204, description = "Organisation deleted"),
        (status = 401, description = "Not authenticated"),
        (status = 403, description = "Not authorized"),
        (status = 404, description = "Not found")
    )
)]
#[delete("/api/v1/organisations/{org_id}")]
pub async fn delete_organisation(
    state: web::Data<AppState>,
    path: web::Path<String>,
    req: actix_web::HttpRequest,
) -> Result<HttpResponse, AppError> {
    let caller_id = state.authorize_request(&req).await?;
    let org_id = parse_org_id(&path)?;

    let service = OrganisationService::new(&state.database);
    service.delete(org_id, caller_id).await?;

    Ok(HttpResponse::NoContent().finish())
}

/// Parse organisation ID from path parameter.
fn parse_org_id(path: &str) -> Result<OrganisationId, AppError> {
    let uuid = uuid::Uuid::parse_str(path)
        .map_err(|_| DomainError::InvalidOperation("invalid organisation ID".to_string()))?;
    Ok(OrganisationId::from_uuid(uuid))
}
#[cfg(test)]
mod tests {
    use actix_web::{App, test, web};
    use std::sync::Arc;
    use sourcelab_database::{Database, DatabaseConfig};
    use crate::{AppState, ServerConfig, routes};

    #[actix_web::test]
    async fn test_list_organisations_requires_auth() {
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
        let req = test::TestRequest::get().uri("/api/v1/organisations").to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 401);
    }
}
