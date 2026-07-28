//! Mapping between domain Membership and SeaORM membership entity.

use chrono::Utc;
use sourcelab_primitives::{MembershipId, OrganisationId, UserId};

use sourcelab_database::entities::membership;
use crate::types::{Membership, MembershipRole};

/// Convert a domain Membership to a SeaORM entity model.
pub fn domain_to_model(domain: &Membership) -> membership::Model {
    membership::Model {
        id: domain.id.as_uuid().to_string(),
        organisation_id: domain.organisation_id.as_uuid().to_string(),
        user_id: domain.user_id.as_uuid().to_string(),
        role: role_to_string(domain.role),
        created_at: domain.created_at,
    }
}

/// Convert a SeaORM entity model to a domain Membership.
pub fn model_to_domain(model: &membership::Model) -> Result<Membership, String> {
    let id = uuid::Uuid::parse_str(&model.id)
        .map_err(|e| format!("invalid membership id UUID: {e}"))?;
    let org_id = uuid::Uuid::parse_str(&model.organisation_id)
        .map_err(|e| format!("invalid organisation id UUID: {e}"))?;
    let user_id = uuid::Uuid::parse_str(&model.user_id)
        .map_err(|e| format!("invalid user id UUID: {e}"))?;
    let role = string_to_role(&model.role)?;
    Ok(Membership {
        id: MembershipId::from_uuid(id),
        organisation_id: OrganisationId::from_uuid(org_id),
        user_id: UserId::from_uuid(user_id),
        role,
        created_at: model.created_at,
    })
}

/// Create a new SeaORM ActiveModel from domain fields for insertion.
pub fn new_active_model(
    id: MembershipId,
    organisation_id: OrganisationId,
    user_id: UserId,
    role: MembershipRole,
) -> membership::ActiveModel {
    membership::ActiveModel {
        id: sea_orm::ActiveValue::Set(id.as_uuid().to_string()),
        organisation_id: sea_orm::ActiveValue::Set(organisation_id.as_uuid().to_string()),
        user_id: sea_orm::ActiveValue::Set(user_id.as_uuid().to_string()),
        role: sea_orm::ActiveValue::Set(role_to_string(role)),
        created_at: sea_orm::ActiveValue::Set(Utc::now()),
    }
}

/// Convert MembershipRole to a database string.
pub fn role_to_string(role: MembershipRole) -> String {
    match role {
        MembershipRole::Guest => "guest".to_string(),
        MembershipRole::Reporter => "reporter".to_string(),
        MembershipRole::Developer => "developer".to_string(),
        MembershipRole::Maintainer => "maintainer".to_string(),
        MembershipRole::Owner => "owner".to_string(),
    }
}

/// Convert a database string to MembershipRole.
pub fn string_to_role(s: &str) -> Result<MembershipRole, String> {
    match s {
        "guest" => Ok(MembershipRole::Guest),
        "reporter" => Ok(MembershipRole::Reporter),
        "developer" => Ok(MembershipRole::Developer),
        "maintainer" => Ok(MembershipRole::Maintainer),
        "owner" => Ok(MembershipRole::Owner),
        _ => Err(format!("unknown membership role: {s}")),
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn roundtrip_domain_to_model_and_back() {
        let membership = Membership {
            id: MembershipId::new(),
            organisation_id: OrganisationId::new(),
            user_id: UserId::new(),
            role: MembershipRole::Developer,
            created_at: Utc::now(),
        };
        let model = domain_to_model(&membership);
        let back = model_to_domain(&model).unwrap();
        assert_eq!(membership, back);
    }

    #[test]
    fn role_string_roundtrip() {
        let roles = [
            MembershipRole::Guest,
            MembershipRole::Reporter,
            MembershipRole::Developer,
            MembershipRole::Maintainer,
            MembershipRole::Owner,
        ];
        for role in roles {
            let s = role_to_string(role);
            let back = string_to_role(&s).unwrap();
            assert_eq!(role, back);
        }
    }

    #[test]
    fn unknown_role_string_fails() {
        assert!(string_to_role("unknown").is_err());
    }
}
