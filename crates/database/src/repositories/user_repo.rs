//! Repository adapter for User entities.
//!
//! All operations are transactional. SeaORM is kept internal.

use sea_orm::{
    ActiveModelTrait, ColumnTrait, DatabaseConnection, EntityTrait, PaginatorTrait, QueryFilter,
    QueryOrder, Set,
};
use sourcelab_domain::{User, UserId};

use crate::entities::user;
use crate::error::{DbError, Result};
use crate::mapping::user as user_map;

/// Repository for User CRUD operations.
pub struct UserRepository<'a> {
    db: &'a DatabaseConnection,
}

impl<'a> UserRepository<'a> {
    /// Create a new UserRepository with the given database connection.
    pub fn new(db: &'a DatabaseConnection) -> Self {
        Self { db }
    }

    /// Insert a new user. Returns the created user.
    pub async fn create(&self, username: &str, email: &str, password_hash: &str) -> Result<User> {
        let id = UserId::new();
        let active = user_map::new_active_model(id, username, email, password_hash);
        let model = active.insert(self.db).await.map_err(DbError::from)?;
        user_map::model_to_domain(&model).map_err(DbError::Internal)
    }

    /// Find a user by ID.
    pub async fn find_by_id(&self, id: UserId) -> Result<Option<User>> {
        let model = user::Entity::find_by_id(id.as_uuid().to_string())
            .one(self.db)
            .await
            .map_err(DbError::from)?;
        match model {
            Some(m) => Ok(Some(
                user_map::model_to_domain(&m).map_err(DbError::Internal)?,
            )),
            None => Ok(None),
        }
    }

    /// Find a user by username.
    pub async fn find_by_username(&self, username: &str) -> Result<Option<User>> {
        let model = user::Entity::find()
            .filter(user::Column::Username.eq(username))
            .one(self.db)
            .await
            .map_err(DbError::from)?;
        match model {
            Some(m) => Ok(Some(
                user_map::model_to_domain(&m).map_err(DbError::Internal)?,
            )),
            None => Ok(None),
        }
    }

    /// Find a user by email.
    pub async fn find_by_email(&self, email: &str) -> Result<Option<User>> {
        let model = user::Entity::find()
            .filter(user::Column::Email.eq(email))
            .one(self.db)
            .await
            .map_err(DbError::from)?;
        match model {
            Some(m) => Ok(Some(
                user_map::model_to_domain(&m).map_err(DbError::Internal)?,
            )),
            None => Ok(None),
        }
    }

    /// List all users ordered by username.
    pub async fn list(&self) -> Result<Vec<User>> {
        let models = user::Entity::find()
            .order_by_asc(user::Column::Username)
            .all(self.db)
            .await
            .map_err(DbError::from)?;
        models
            .iter()
            .map(|m| user_map::model_to_domain(m).map_err(DbError::Internal))
            .collect()
    }

    /// Update a user's username and email.
    pub async fn update(&self, id: UserId, username: &str, email: &str) -> Result<User> {
        let model = user::Entity::find_by_id(id.as_uuid().to_string())
            .one(self.db)
            .await
            .map_err(DbError::from)?
            .ok_or_else(|| DbError::NotFound(format!("user {id:?}")))?;

        let mut active: user::ActiveModel = model.into();
        active.username = Set(username.to_string());
        active.email = Set(email.to_string());
        let updated = active.update(self.db).await.map_err(DbError::from)?;
        user_map::model_to_domain(&updated).map_err(DbError::Internal)
    }

    /// Delete a user by ID.
    pub async fn delete(&self, id: UserId) -> Result<()> {
        let result = user::Entity::delete_by_id(id.as_uuid().to_string())
            .exec(self.db)
            .await
            .map_err(DbError::from)?;
        if result.rows_affected == 0 {
            return Err(DbError::NotFound(format!("user {id:?}")));
        }
        Ok(())
    }

    /// Count all users.
    pub async fn count(&self) -> Result<u64> {
        let count = user::Entity::find()
            .count(self.db)
            .await
            .map_err(DbError::from)?;
        Ok(count)
    }

    /// Get password hash by email.
    pub async fn get_password_hash_by_email(&self, email: &str) -> Result<Option<String>> {
        let model = user::Entity::find()
            .filter(user::Column::Email.eq(email))
            .one(self.db)
            .await
            .map_err(DbError::from)?;
        
        Ok(model.map(|m| m.password_hash))
    }
}
