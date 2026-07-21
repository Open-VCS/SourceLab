//! Repository adapter for Membership entities.
//!
//! All operations are transactional. SeaORM is kept internal.

use sea_orm::{
    ActiveModelTrait, ColumnTrait, DatabaseConnection, EntityTrait, PaginatorTrait, QueryFilter,
    QueryOrder, Set,
};
use sourcelab_domain::{Membership, MembershipId, MembershipRole, OrganisationId, UserId};

use crate::entities::membership;
use crate::error::{DbError, Result};
use crate::mapping::membership as membership_map;

/// Repository for Membership CRUD operations.
pub struct MembershipRepository<'a> {
    db: &'a DatabaseConnection,
}

impl<'a> MembershipRepository<'a> {
    /// Create a new MembershipRepository with the given database connection.
    pub fn new(db: &'a DatabaseConnection) -> Self {
        Self { db }
    }

    /// Insert a new membership. Returns the created membership.
    pub async fn create(
        &self,
        organisation_id: OrganisationId,
        user_id: UserId,
        role: MembershipRole,
    ) -> Result<Membership> {
        let id = MembershipId::new();
        let active = membership_map::new_active_model(id, organisation_id, user_id, role);
        let model = active.insert(self.db).await.map_err(DbError::from)?;
        membership_map::model_to_domain(&model).map_err(DbError::Internal)
    }

    /// Find a membership by ID.
    pub async fn find_by_id(&self, id: MembershipId) -> Result<Option<Membership>> {
        let model = membership::Entity::find_by_id(id.as_uuid().to_string())
            .one(self.db)
            .await
            .map_err(DbError::from)?;
        match model {
            Some(m) => Ok(Some(
                membership_map::model_to_domain(&m).map_err(DbError::Internal)?,
            )),
            None => Ok(None),
        }
    }

    /// Find membership by organisation and user.
    pub async fn find_by_org_and_user(
        &self,
        organisation_id: OrganisationId,
        user_id: UserId,
    ) -> Result<Option<Membership>> {
        let model = membership::Entity::find()
            .filter(membership::Column::OrganisationId.eq(organisation_id.as_uuid().to_string()))
            .filter(membership::Column::UserId.eq(user_id.as_uuid().to_string()))
            .one(self.db)
            .await
            .map_err(DbError::from)?;
        match model {
            Some(m) => Ok(Some(
                membership_map::model_to_domain(&m).map_err(DbError::Internal)?,
            )),
            None => Ok(None),
        }
    }

    /// List all memberships for an organisation, ordered by role.
    pub async fn list_by_organisation(
        &self,
        organisation_id: OrganisationId,
    ) -> Result<Vec<Membership>> {
        let models = membership::Entity::find()
            .filter(membership::Column::OrganisationId.eq(organisation_id.as_uuid().to_string()))
            .order_by_asc(membership::Column::Role)
            .all(self.db)
            .await
            .map_err(DbError::from)?;
        models
            .iter()
            .map(|m| membership_map::model_to_domain(m).map_err(DbError::Internal))
            .collect()
    }

    /// List all memberships for a user, ordered by creation date.
    pub async fn list_by_user(&self, user_id: UserId) -> Result<Vec<Membership>> {
        let models = membership::Entity::find()
            .filter(membership::Column::UserId.eq(user_id.as_uuid().to_string()))
            .order_by_asc(membership::Column::CreatedAt)
            .all(self.db)
            .await
            .map_err(DbError::from)?;
        models
            .iter()
            .map(|m| membership_map::model_to_domain(m).map_err(DbError::Internal))
            .collect()
    }

    /// Update a membership's role.
    pub async fn update_role(&self, id: MembershipId, role: MembershipRole) -> Result<Membership> {
        let model = membership::Entity::find_by_id(id.as_uuid().to_string())
            .one(self.db)
            .await
            .map_err(DbError::from)?
            .ok_or_else(|| DbError::NotFound(format!("membership {id:?}")))?;

        let mut active: membership::ActiveModel = model.into();
        active.role = Set(membership_map::role_to_string(role));
        let updated = active.update(self.db).await.map_err(DbError::from)?;
        membership_map::model_to_domain(&updated).map_err(DbError::Internal)
    }

    /// Delete a membership by ID.
    pub async fn delete(&self, id: MembershipId) -> Result<()> {
        let result = membership::Entity::delete_by_id(id.as_uuid().to_string())
            .exec(self.db)
            .await
            .map_err(DbError::from)?;
        if result.rows_affected == 0 {
            return Err(DbError::NotFound(format!("membership {id:?}")));
        }
        Ok(())
    }

    /// Count memberships for an organisation.
    pub async fn count_by_organisation(&self, organisation_id: OrganisationId) -> Result<u64> {
        let count = membership::Entity::find()
            .filter(membership::Column::OrganisationId.eq(organisation_id.as_uuid().to_string()))
            .count(self.db)
            .await
            .map_err(DbError::from)?;
        Ok(count)
    }
}
