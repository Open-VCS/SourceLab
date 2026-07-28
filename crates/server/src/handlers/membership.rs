//! Membership HTTP handlers.

use actix_web::{HttpResponse, delete, get, post, put, web};
use serde::{Deserialize, Serialize};
use sourcelab_domain::{DomainError, OrganisationId};

use sourcelab_organisations::{Membership, MembershipId, MembershipRole};
use sourcelab_organisations::service::membership::MembershipService;
use crate::{error::AppError, state::AppState};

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
/// Requires a valid session cookie.
#[utoipa::path(
    get,
    path = "/api/v1/organisations/{org_id}/members",
    tag = "memberships",
    params(
        ("org_id" = String, Path, description = "Organisation ID")
    ),
    responses(
        (status = 200, description = "List of members", body = Vec<MembershipResponse>),
        (status = 401, description = "Not authenticated"),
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
    let caller_id = state.authorize_request(&req).await?;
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
/// Requires a valid session cookie.
#[utoipa::path(
    post,
    path = "/api/v1/organisations/{org_id}/members",
    tag = "memberships",
    params(
        ("org_id" = String, Path, description = "Organisation ID")
    ),
    request_body = AddMembershipRequest,
    responses(
        (status = 201, description = "Member added", body = MembershipResponse),
        (status = 400, description = "Invalid request"),
        (status = 401, description = "Not authenticated"),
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
    let caller_id = state.authorize_request(&req).await?;
    let org_id = parse_org_id(&path)?;

    let user_id = uuid::Uuid::parse_str(&body.user_id)
        .map_err(|_| DomainError::InvalidOperation("invalid user ID".to_string()))?;
    let user_id = sourcelab_domain::UserId::from_uuid(user_id);

    let service = MembershipService::new(&state.database);
    let membership = service.add(org_id, user_id, body.role, caller_id).await?;

    Ok(HttpResponse::Created().json(MembershipResponse::from(membership)))
}

/// Update a member's role.
///
/// Requires ManageMemberships permission.
/// Requires a valid session cookie.
#[utoipa::path(
    put,
    path = "/api/v1/organisations/{org_id}/members/{membership_id}",
    tag = "memberships",
    params(
        ("org_id" = String, Path, description = "Organisation ID"),
        ("membership_id" = String, Path, description = "Membership ID")
    ),
    request_body = UpdateMembershipRequest,
    responses(
        (status = 200, description = "Member role updated", body = MembershipResponse),
        (status = 401, description = "Not authenticated"),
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
    let caller_id = state.authorize_request(&req).await?;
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
/// Requires a valid session cookie.
#[utoipa::path(
    delete,
    path = "/api/v1/organisations/{org_id}/members/{membership_id}",
    tag = "memberships",
    params(
        ("org_id" = String, Path, description = "Organisation ID"),
        ("membership_id" = String, Path, description = "Membership ID")
    ),
    responses(
        (status = 204, description = "Member removed"),
        (status = 401, description = "Not authenticated"),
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
    let caller_id = state.authorize_request(&req).await?;
    let (_org_id, membership_id_str) = path.into_inner();

    let membership_id = uuid::Uuid::parse_str(&membership_id_str)
        .map_err(|_| DomainError::InvalidOperation("invalid membership ID".to_string()))?;
    let membership_id = MembershipId::from_uuid(membership_id);

    let service = MembershipService::new(&state.database);
    service.remove(membership_id, caller_id).await?;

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
    async fn test_list_members_requires_auth() {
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
        let req = test::TestRequest::get().uri("/api/v1/organisations/00000000-0000-0000-0000-000000000000/members").to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 401);
    }
}
