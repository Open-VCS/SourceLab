//! Mapping between Lore token domain values and SeaORM models.

use chrono::{DateTime, Utc};
use sea_orm::ActiveValue::Set;
use sourcelab_primitives::{LoreTokenId, UserId};

use crate::types::{LoreScopeSet, LoreToken};

use sourcelab_database::entities::lore_token;

/// Creates an insert model for a managed Lore token.
pub fn new_active_model(
    id: LoreTokenId,
    user_id: UserId,
    name: &str,
    jti: &str,
    scopes: LoreScopeSet,
    expires_at: DateTime<Utc>,
) -> lore_token::ActiveModel {
    lore_token::ActiveModel {
        id: Set(id.as_str()),
        user_id: Set(user_id.as_str()),
        name: Set(name.to_string()),
        jti: Set(jti.to_string()),
        scopes: Set(scopes.as_str().to_string()),
        created_at: Set(Utc::now()),
        expires_at: Set(expires_at),
        revoked_at: Set(None),
        last_used_at: Set(None),
    }
}

/// Converts a persistence model to a domain token.
pub fn model_to_domain(model: &lore_token::Model) -> Result<LoreToken, String> {
    let id =
        uuid::Uuid::parse_str(&model.id).map_err(|error| format!("invalid token ID: {error}"))?;
    let user_id = uuid::Uuid::parse_str(&model.user_id)
        .map_err(|error| format!("invalid token user ID: {error}"))?;
    let scopes = LoreScopeSet::parse(&model.scopes).map_err(|error| error.to_string())?;
    Ok(LoreToken {
        id: LoreTokenId::from_uuid(id),
        user_id: UserId::from_uuid(user_id),
        name: model.name.clone(),
        jti: model.jti.clone(),
        scopes,
        created_at: model.created_at,
        expires_at: model.expires_at,
        revoked_at: model.revoked_at,
        last_used_at: model.last_used_at,
    })
}
