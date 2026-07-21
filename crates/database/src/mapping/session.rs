//! Mapping between domain Session and SeaORM session entity.

use chrono::Utc;
use sourcelab_domain::{Session, SessionId, UserId};

use crate::entities::session;

/// Convert a domain Session to a SeaORM entity model.
pub fn domain_to_model(domain: &Session) -> session::Model {
    session::Model {
        id: domain.id.as_uuid().to_string(),
        user_id: domain.user_id.as_uuid().to_string(),
        session_token: String::new(), // Session token is not stored in domain model
        csrf_token: String::new(),    // CSRF token is not stored in domain model
        created_at: domain.created_at,
        expires_at: domain.expires_at,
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
        created_at: model.created_at,
        expires_at: model.expires_at,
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
    session::ActiveModel {
        id: sea_orm::ActiveValue::Set(id.as_uuid().to_string()),
        user_id: sea_orm::ActiveValue::Set(user_id.as_uuid().to_string()),
        session_token: sea_orm::ActiveValue::Set(session_token.to_string()),
        csrf_token: sea_orm::ActiveValue::Set(csrf_token.to_string()),
        created_at: sea_orm::ActiveValue::Set(Utc::now()),
        expires_at: sea_orm::ActiveValue::Set(expires_at),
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
            created_at: Utc::now(),
            expires_at: Utc::now() + chrono::Duration::hours(24),
        };
        let model = domain_to_model(&session);
        let back = model_to_domain(&model).unwrap();
        assert_eq!(session, back);
    }
}
