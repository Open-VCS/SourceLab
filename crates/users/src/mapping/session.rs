//! Mapping between domain Session and SeaORM session entity.

use chrono::Utc;
use sourcelab_primitives::{SessionId, UserId};

use crate::types::Session;
use sourcelab_database::entities::session;

/// Convert a domain Session to a SeaORM entity model.
pub fn domain_to_model(domain: &Session) -> session::Model {
    session::Model {
        id: domain.id.as_uuid().to_string(),
        user_id: domain.user_id.as_uuid().to_string(),
        session_token: String::new(), // Session token is not stored in domain model
        csrf_token: domain.csrf_token.clone(),
        created_at: domain.created_at,
        expires_at: domain.expires_at,
        last_rotated_at: domain.last_rotated_at,
    }
}

/// Convert a SeaORM entity model to a domain Session.
pub fn model_to_domain(model: &session::Model) -> Result<Session, String> {
    let id =
        uuid::Uuid::parse_str(&model.id).map_err(|e| format!("invalid session id UUID: {e}"))?;
    let user_id =
        uuid::Uuid::parse_str(&model.user_id).map_err(|e| format!("invalid user id UUID: {e}"))?;
    Ok(Session {
        id: SessionId::from_uuid(id),
        user_id: UserId::from_uuid(user_id),
        csrf_token: model.csrf_token.clone(),
        created_at: model.created_at,
        expires_at: model.expires_at,
        last_rotated_at: model.last_rotated_at,
    })
}

/// Create a new SeaORM ActiveModel from domain fields for insertion.
pub fn new_active_model(
    id: SessionId,
    user_id: UserId,
    session_token: &str,
    csrf_token: &str,
    expires_at: chrono::DateTime<Utc>,
) -> session::ActiveModel {
    let now = Utc::now();
    session::ActiveModel {
        id: sea_orm::ActiveValue::Set(id.as_uuid().to_string()),
        user_id: sea_orm::ActiveValue::Set(user_id.as_uuid().to_string()),
        session_token: sea_orm::ActiveValue::Set(session_token.to_string()),
        csrf_token: sea_orm::ActiveValue::Set(csrf_token.to_string()),
        created_at: sea_orm::ActiveValue::Set(now),
        expires_at: sea_orm::ActiveValue::Set(expires_at),
        last_rotated_at: sea_orm::ActiveValue::Set(now),
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn roundtrip_domain_to_model_and_back() {
        let session = Session {
            id: SessionId::new(),
            user_id: UserId::new(),
            csrf_token: "test_csrf_token".to_string(),
            created_at: Utc::now(),
            expires_at: Utc::now() + chrono::Duration::hours(24),
            last_rotated_at: Utc::now(),
        };
        let model = domain_to_model(&session);
        let back = model_to_domain(&model).unwrap();
        assert_eq!(session, back);
    }
}
