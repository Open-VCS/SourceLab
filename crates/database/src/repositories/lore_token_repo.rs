//! Repository adapter for managed Lore token metadata.

use chrono::{DateTime, Utc};
use sea_orm::{
    ActiveModelTrait, ColumnTrait, DatabaseConnection, EntityTrait, QueryFilter, QueryOrder, Set,
};
use sourcelab_domain::{LoreScopeSet, LoreToken, LoreTokenId, UserId};

use crate::entities::lore_token;
use crate::error::{DbError, Result};
use crate::mapping::lore_token as lore_token_map;

/// Persists revocable Lore token metadata without retaining raw JWTs.
pub struct LoreTokenRepository<'a> {
    db: &'a DatabaseConnection,
}

impl<'a> LoreTokenRepository<'a> {
    /// Creates a repository over the supplied connection.
    pub fn new(db: &'a DatabaseConnection) -> Self {
        Self { db }
    }

    /// Inserts a token record.
    pub async fn create(
        &self,
        user_id: UserId,
        name: &str,
        jti: &str,
        scopes: LoreScopeSet,
        expires_at: DateTime<Utc>,
    ) -> Result<LoreToken> {
        let active = lore_token_map::new_active_model(
            LoreTokenId::new(),
            user_id,
            name,
            jti,
            scopes,
            expires_at,
        );
        let model = active.insert(self.db).await.map_err(DbError::from)?;
        lore_token_map::model_to_domain(&model).map_err(DbError::Internal)
    }

    /// Lists a user's token metadata, newest first.
    pub async fn list_by_user(&self, user_id: UserId) -> Result<Vec<LoreToken>> {
        let models = lore_token::Entity::find()
            .filter(lore_token::Column::UserId.eq(user_id.as_str()))
            .order_by_desc(lore_token::Column::CreatedAt)
            .all(self.db)
            .await
            .map_err(DbError::from)?;
        models
            .iter()
            .map(|model| lore_token_map::model_to_domain(model).map_err(DbError::Internal))
            .collect()
    }

    /// Finds an active token record by JWT ID.
    pub async fn find_active_by_jti(
        &self,
        jti: &str,
        now: DateTime<Utc>,
    ) -> Result<Option<LoreToken>> {
        let model = lore_token::Entity::find()
            .filter(lore_token::Column::Jti.eq(jti))
            .filter(lore_token::Column::RevokedAt.is_null())
            .filter(lore_token::Column::ExpiresAt.gt(now))
            .one(self.db)
            .await
            .map_err(DbError::from)?;
        model
            .as_ref()
            .map(|value| lore_token_map::model_to_domain(value).map_err(DbError::Internal))
            .transpose()
    }

    /// Revokes an owned token. Repeated revocations succeed without changing the timestamp.
    pub async fn revoke(&self, id: LoreTokenId, user_id: UserId, now: DateTime<Utc>) -> Result<()> {
        let model = lore_token::Entity::find_by_id(id.as_str())
            .filter(lore_token::Column::UserId.eq(user_id.as_str()))
            .one(self.db)
            .await
            .map_err(DbError::from)?
            .ok_or_else(|| DbError::NotFound(format!("Lore token {id}")))?;
        if model.revoked_at.is_none() {
            let mut active: lore_token::ActiveModel = model.into();
            active.revoked_at = Set(Some(now));
            active.update(self.db).await.map_err(DbError::from)?;
        }
        Ok(())
    }

    /// Records the most recent successful use of an active token.
    pub async fn touch_last_used(&self, jti: &str, now: DateTime<Utc>) -> Result<()> {
        let model = lore_token::Entity::find()
            .filter(lore_token::Column::Jti.eq(jti))
            .filter(lore_token::Column::RevokedAt.is_null())
            .one(self.db)
            .await
            .map_err(DbError::from)?
            .ok_or_else(|| DbError::NotFound("active Lore token".to_string()))?;
        let mut active: lore_token::ActiveModel = model.into();
        active.last_used_at = Set(Some(now));
        active.update(self.db).await.map_err(DbError::from)?;
        Ok(())
    }
}
