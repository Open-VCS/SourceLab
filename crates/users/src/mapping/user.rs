//! Mapping between domain User and SeaORM user entity.

use chrono::Utc;
use sourcelab_primitives::UserId;

use crate::types::User;
use sourcelab_database::entities::user;

/// Convert a domain User to a SeaORM entity model.
pub fn domain_to_model(domain: &User) -> user::Model {
    user::Model {
        id: domain.id.as_uuid().to_string(),
        username: domain.username.clone(),
        email: domain.email.clone(),
        password_hash: String::new(), // Password hash is not stored in domain model
        created_at: domain.created_at,
    }
}

/// Convert a SeaORM entity model to a domain User.
pub fn model_to_domain(model: &user::Model) -> Result<User, String> {
    let uuid =
        uuid::Uuid::parse_str(&model.id).map_err(|e| format!("invalid user id UUID: {e}"))?;
    Ok(User {
        id: UserId::from_uuid(uuid),
        username: model.username.clone(),
        email: model.email.clone(),
        created_at: model.created_at,
    })
}

/// Create a new SeaORM ActiveModel from domain fields for insertion.
pub fn new_active_model(
    id: UserId,
    username: &str,
    email: &str,
    password_hash: &str,
) -> user::ActiveModel {
    user::ActiveModel {
        id: sea_orm::ActiveValue::Set(id.as_uuid().to_string()),
        username: sea_orm::ActiveValue::Set(username.to_string()),
        email: sea_orm::ActiveValue::Set(email.to_string()),
        password_hash: sea_orm::ActiveValue::Set(password_hash.to_string()),
        created_at: sea_orm::ActiveValue::Set(Utc::now()),
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn roundtrip_domain_to_model_and_back() {
        let user = User {
            id: UserId::new(),
            username: "alice".to_string(),
            email: "alice@example.com".to_string(),
            created_at: Utc::now(),
        };
        let model = domain_to_model(&user);
        let back = model_to_domain(&model).unwrap();
        assert_eq!(user, back);
    }

    #[test]
    fn new_active_model_sets_timestamp() {
        let before = Utc::now();
        let am = new_active_model(UserId::new(), "bob", "bob@example.com", "hashed_password");
        let after = Utc::now();
        let created = am.created_at.unwrap();
        assert!(created >= before && created <= after);
    }
}
