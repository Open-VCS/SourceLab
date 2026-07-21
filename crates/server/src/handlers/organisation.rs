//! Organisation HTTP handlers.

use actix_web::{HttpResponse, delete, get, post, put, web};
use serde::{Deserialize, Serialize};
use sourcelab_domain::{DomainError, Organisation, OrganisationId, UserId};

use crate::{error::AppError, services::OrganisationService, state::AppState};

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
/// Requires `X-User-Id` header.
#[utoipa::path(
    get,
    path = "/api/v1/organisations",
    tag = "organisations",
    params(
        ("X-User-Id" = String, Header, description = "Current user ID")
    ),
    responses(
        (status = 200, description = "List of organisations", body = Vec<OrganisationResponse>),
        (status = 401, description = "Missing user ID"),
        (status = 403, description = "Not authorized")
    )
)]
#[get("/api/v1/organisations")]
pub async fn list_organisations(
    state: web::Data<AppState>,
    req: actix_web::HttpRequest,
) -> Result<HttpResponse, AppError> {
    let caller_id = extract_user_id(&req)?;

    let service = OrganisationService::new(&state.database);
    let orgs = service.list(caller_id).await?;

    let responses: Vec<OrganisationResponse> =
        orgs.into_iter().map(OrganisationResponse::from).collect();
    Ok(HttpResponse::Ok().json(responses))
}

/// Create a new organisation.
///
/// The caller becomes the Owner.
/// Requires `X-User-Id` header.
#[utoipa::path(
    post,
    path = "/api/v1/organisations",
    tag = "organisations",
    params(
        ("X-User-Id" = String, Header, description = "Current user ID")
    ),
    request_body = CreateOrganisationRequest,
    responses(
        (status = 201, description = "Organisation created", body = OrganisationResponse),
        (status = 400, description = "Invalid request"),
        (status = 401, description = "Missing user ID"),
        (status = 422, description = "Validation error")
    )
)]
#[post("/api/v1/organisations")]
pub async fn create_organisation(
    state: web::Data<AppState>,
    body: web::Json<CreateOrganisationRequest>,
    req: actix_web::HttpRequest,
) -> Result<HttpResponse, AppError> {
    let caller_id = extract_user_id(&req)?;

    let service = OrganisationService::new(&state.database);
    let org = service.create(&body.slug, &body.name, caller_id).await?;

    Ok(HttpResponse::Created().json(OrganisationResponse::from(org)))
}

/// Get an organisation by ID.
///
/// Requires `X-User-Id` header.
#[utoipa::path(
    get,
    path = "/api/v1/organisations/{org_id}",
    tag = "organisations",
    params(
        ("org_id" = String, Path, description = "Organisation ID"),
        ("X-User-Id" = String, Header, description = "Current user ID")
    ),
    responses(
        (status = 200, description = "Organisation found", body = OrganisationResponse),
        (status = 401, description = "Missing user ID"),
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
    let caller_id = extract_user_id(&req)?;
    let org_id = parse_org_id(&path)?;

    let service = OrganisationService::new(&state.database);
    let org = service.get(org_id, caller_id).await?;

    Ok(HttpResponse::Ok().json(OrganisationResponse::from(org)))
}

/// Update an organisation.
///
/// Requires ManageOrganisation permission.
/// Requires `X-User-Id` header.
#[utoipa::path(
    put,
    path = "/api/v1/organisations/{org_id}",
    tag = "organisations",
    params(
        ("org_id" = String, Path, description = "Organisation ID"),
        ("X-User-Id" = String, Header, description = "Current user ID")
    ),
    request_body = UpdateOrganisationRequest,
    responses(
        (status = 200, description = "Organisation updated", body = OrganisationResponse),
        (status = 401, description = "Missing user ID"),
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
    let caller_id = extract_user_id(&req)?;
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
/// Requires `X-User-Id` header.
#[utoipa::path(
    delete,
    path = "/api/v1/organisations/{org_id}",
    tag = "organisations",
    params(
        ("org_id" = String, Path, description = "Organisation ID"),
        ("X-User-Id" = String, Header, description = "Current user ID")
    ),
    responses(
        (status = 204, description = "Organisation deleted"),
        (status = 401, description = "Missing user ID"),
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
    let caller_id = extract_user_id(&req)?;
    let org_id = parse_org_id(&path)?;

    let service = OrganisationService::new(&state.database);
    service.delete(org_id, caller_id).await?;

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
