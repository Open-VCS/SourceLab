//! Membership HTTP handlers.

use actix_web::{HttpResponse, delete, get, post, put, web};
use serde::{Deserialize, Serialize};
use sourcelab_domain::{
    DomainError, Membership, MembershipId, MembershipRole, OrganisationId, UserId,
};

use crate::{error::AppError, services::MembershipService, state::AppState};

/// Request body for adding a member.
#[derive(Debug, Deserialize, Serialize, utoipa::ToSchema)]
pub struct AddMembershipRequest {
    /// User ID to add.
    pub user_id: String,
    /// Role to assign.
    pub role: MembershipRole,
}

/// Request body for updating a member's role.
#[derive(Debug, Deserialize, Serialize, utoipa::ToSchema)]
pub struct UpdateMembershipRequest {
    /// New role to assign.
    pub role: MembershipRole,
}

/// Membership response.
#[derive(Debug, Serialize, utoipa::ToSchema)]
pub struct MembershipResponse {
    pub id: String,
    pub organisation_id: String,
    pub user_id: String,
    pub role: MembershipRole,
    pub created_at: String,
}

impl From<Membership> for MembershipResponse {
    fn from(m: Membership) -> Self {
        Self {
            id: m.id.as_uuid().to_string(),
            organisation_id: m.organisation_id.as_uuid().to_string(),
            user_id: m.user_id.as_uuid().to_string(),
            role: m.role,
            created_at: m.created_at.to_rfc3339(),
        }
    }
}

/// List members of an organisation.
///
/// Requires `X-User-Id` header.
#[utoipa::path(
    get,
    path = "/api/v1/organisations/{org_id}/members",
    tag = "memberships",
    params(
        ("org_id" = String, Path, description = "Organisation ID"),
        ("X-User-Id" = String, Header, description = "Current user ID")
    ),
    responses(
        (status = 200, description = "List of members", body = Vec<MembershipResponse>),
        (status = 401, description = "Missing user ID"),
        (status = 403, description = "Not authorized"),
        (status = 404, description = "Organisation not found")
    )
)]
#[get("/api/v1/organisations/{org_id}/members")]
pub async fn list_memberships(
    state: web::Data<AppState>,
    path: web::Path<String>,
    req: actix_web::HttpRequest,
) -> Result<HttpResponse, AppError> {
    let caller_id = extract_user_id(&req)?;
    let org_id = parse_org_id(&path)?;

    let service = MembershipService::new(&state.database);
    let memberships = service.list_by_organisation(org_id, caller_id).await?;

    let responses: Vec<MembershipResponse> = memberships
        .into_iter()
        .map(MembershipResponse::from)
        .collect();
    Ok(HttpResponse::Ok().json(responses))
}

/// Add a member to an organisation.
///
/// Requires ManageMemberships permission.
/// Requires `X-User-Id` header.
#[utoipa::path(
    post,
    path = "/api/v1/organisations/{org_id}/members",
    tag = "memberships",
    params(
        ("org_id" = String, Path, description = "Organisation ID"),
        ("X-User-Id" = String, Header, description = "Current user ID")
    ),
    request_body = AddMembershipRequest,
    responses(
        (status = 201, description = "Member added", body = MembershipResponse),
        (status = 400, description = "Invalid request"),
        (status = 401, description = "Missing user ID"),
        (status = 403, description = "Not authorized"),
        (status = 404, description = "Organisation not found"),
        (status = 422, description = "Validation error")
    )
)]
#[post("/api/v1/organisations/{org_id}/members")]
pub async fn add_membership(
    state: web::Data<AppState>,
    path: web::Path<String>,
    body: web::Json<AddMembershipRequest>,
    req: actix_web::HttpRequest,
) -> Result<HttpResponse, AppError> {
    let caller_id = extract_user_id(&req)?;
    let org_id = parse_org_id(&path)?;

    let user_id = uuid::Uuid::parse_str(&body.user_id)
        .map_err(|_| DomainError::InvalidOperation("invalid user ID".to_string()))?;
    let user_id = UserId::from_uuid(user_id);

    let service = MembershipService::new(&state.database);
    let membership = service.add(org_id, user_id, body.role, caller_id).await?;

    Ok(HttpResponse::Created().json(MembershipResponse::from(membership)))
}

/// Update a member's role.
///
/// Requires ManageMemberships permission.
/// Requires `X-User-Id` header.
#[utoipa::path(
    put,
    path = "/api/v1/organisations/{org_id}/members/{membership_id}",
    tag = "memberships",
    params(
        ("org_id" = String, Path, description = "Organisation ID"),
        ("membership_id" = String, Path, description = "Membership ID"),
        ("X-User-Id" = String, Header, description = "Current user ID")
    ),
    request_body = UpdateMembershipRequest,
    responses(
        (status = 200, description = "Member role updated", body = MembershipResponse),
        (status = 401, description = "Missing user ID"),
        (status = 403, description = "Not authorized"),
        (status = 404, description = "Not found"),
        (status = 422, description = "Validation error")
    )
)]
#[put("/api/v1/organisations/{org_id}/members/{membership_id}")]
pub async fn update_membership_role(
    state: web::Data<AppState>,
    path: web::Path<(String, String)>,
    body: web::Json<UpdateMembershipRequest>,
    req: actix_web::HttpRequest,
) -> Result<HttpResponse, AppError> {
    let caller_id = extract_user_id(&req)?;
    let (_org_id, membership_id_str) = path.into_inner();

    let membership_id = uuid::Uuid::parse_str(&membership_id_str)
        .map_err(|_| DomainError::InvalidOperation("invalid membership ID".to_string()))?;
    let membership_id = MembershipId::from_uuid(membership_id);

    let service = MembershipService::new(&state.database);
    let membership = service
        .update_role(membership_id, body.role, caller_id)
        .await?;

    Ok(HttpResponse::Ok().json(MembershipResponse::from(membership)))
}

/// Remove a member from an organisation.
///
/// Requires ManageMemberships permission.
/// Requires `X-User-Id` header.
#[utoipa::path(
    delete,
    path = "/api/v1/organisations/{org_id}/members/{membership_id}",
    tag = "memberships",
    params(
        ("org_id" = String, Path, description = "Organisation ID"),
        ("membership_id" = String, Path, description = "Membership ID"),
        ("X-User-Id" = String, Header, description = "Current user ID")
    ),
    responses(
        (status = 204, description = "Member removed"),
        (status = 401, description = "Missing user ID"),
        (status = 403, description = "Not authorized"),
        (status = 404, description = "Not found")
    )
)]
#[delete("/api/v1/organisations/{org_id}/members/{membership_id}")]
pub async fn remove_membership(
    state: web::Data<AppState>,
    path: web::Path<(String, String)>,
    req: actix_web::HttpRequest,
) -> Result<HttpResponse, AppError> {
    let caller_id = extract_user_id(&req)?;
    let (_org_id, membership_id_str) = path.into_inner();

    let membership_id = uuid::Uuid::parse_str(&membership_id_str)
        .map_err(|_| DomainError::InvalidOperation("invalid membership ID".to_string()))?;
    let membership_id = MembershipId::from_uuid(membership_id);

    let service = MembershipService::new(&state.database);
    service.remove(membership_id, caller_id).await?;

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
