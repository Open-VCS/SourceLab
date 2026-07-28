//! Repository adapter for User entities.
//!
//! All operations are transactional. SeaORM is kept internal.

use sea_orm::{
    ActiveModelTrait, ColumnTrait, DatabaseConnection, EntityTrait, PaginatorTrait, QueryFilter,
    QueryOrder, Set,
};
use sourcelab_primitives::UserId;

use crate::mapping::user as user_map;
use crate::types::User;
use sourcelab_database::entities::user;
use sourcelab_database::error::{DbError, Result};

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

#[cfg(test)]
mod tests {
    use super::*;
    use sourcelab_database::{Database, DatabaseConfig};

    async fn create_test_db() -> Database {
        let config = DatabaseConfig {
            url: "sqlite::memory:".to_string(),
            max_connections: 1,
            min_connections: 1,
            ..Default::default()
        };
        let db = Database::new(config).await.unwrap();
        db.apply_sqlite_pragmas().await.unwrap();
        sourcelab_migration::run_migrations(db.connection()).await.unwrap();
        db
    }

    #[tokio::test]
    async fn test_create_user() {
        let db = create_test_db().await;
        let repo = UserRepository::new(db.connection());
        let user = repo.create("alice", "alice@test.com", "hash").await.unwrap();
        assert_eq!(user.username, "alice");
        assert_eq!(user.email, "alice@test.com");
    }

    #[tokio::test]
    async fn test_find_by_id() {
        let db = create_test_db().await;
        let repo = UserRepository::new(db.connection());
        let user = repo.create("bob", "bob@test.com", "hash").await.unwrap();
        let found = repo.find_by_id(user.id).await.unwrap().unwrap();
        assert_eq!(found.username, "bob");
    }

    #[tokio::test]
    async fn test_find_by_id_not_found() {
        let db = create_test_db().await;
        let repo = UserRepository::new(db.connection());
        let result = repo.find_by_id(UserId::new()).await.unwrap();
        assert!(result.is_none());
    }

    #[tokio::test]
    async fn test_find_by_username() {
        let db = create_test_db().await;
        let repo = UserRepository::new(db.connection());
        let user = repo.create("charlie", "charlie@test.com", "hash").await.unwrap();
        let found = repo.find_by_username("charlie").await.unwrap().unwrap();
        assert_eq!(found.id, user.id);
    }

    #[tokio::test]
    async fn test_find_by_username_not_found() {
        let db = create_test_db().await;
        let repo = UserRepository::new(db.connection());
        let result = repo.find_by_username("nobody").await.unwrap();
        assert!(result.is_none());
    }

    #[tokio::test]
    async fn test_find_by_email() {
        let db = create_test_db().await;
        let repo = UserRepository::new(db.connection());
        let user = repo.create("dave", "dave@test.com", "hash").await.unwrap();
        let found = repo.find_by_email("dave@test.com").await.unwrap().unwrap();
        assert_eq!(found.id, user.id);
    }

    #[tokio::test]
    async fn test_find_by_email_not_found() {
        let db = create_test_db().await;
        let repo = UserRepository::new(db.connection());
        let result = repo.find_by_email("none@test.com").await.unwrap();
        assert!(result.is_none());
    }

    #[tokio::test]
    async fn test_list_users() {
        let db = create_test_db().await;
        let repo = UserRepository::new(db.connection());
        repo.create("eve", "eve@test.com", "hash").await.unwrap();
        repo.create("frank", "frank@test.com", "hash").await.unwrap();
        let list = repo.list().await.unwrap();
        assert_eq!(list.len(), 2);
    }

    #[tokio::test]
    async fn test_update_user() {
        let db = create_test_db().await;
        let repo = UserRepository::new(db.connection());
        let user = repo.create("grace", "grace@test.com", "hash").await.unwrap();
        let updated = repo.update(user.id, "grace_updated", "grace_new@test.com").await.unwrap();
        assert_eq!(updated.username, "grace_updated");
        assert_eq!(updated.email, "grace_new@test.com");
    }

    #[tokio::test]
    async fn test_update_user_not_found() {
        let db = create_test_db().await;
        let repo = UserRepository::new(db.connection());
        let result = repo.update(UserId::new(), "nobody", "none@test.com").await;
        assert!(result.is_err());
        assert!(matches!(result.unwrap_err(), DbError::NotFound(_)));
    }

    #[tokio::test]
    async fn test_delete_user() {
        let db = create_test_db().await;
        let repo = UserRepository::new(db.connection());
        let user = repo.create("heidi", "heidi@test.com", "hash").await.unwrap();
        repo.delete(user.id).await.unwrap();
        let found = repo.find_by_id(user.id).await.unwrap();
        assert!(found.is_none());
    }

    #[tokio::test]
    async fn test_delete_user_not_found() {
        let db = create_test_db().await;
        let repo = UserRepository::new(db.connection());
        let result = repo.delete(UserId::new()).await;
        assert!(result.is_err());
    }

    #[tokio::test]
    async fn test_count_users() {
        let db = create_test_db().await;
        let repo = UserRepository::new(db.connection());
        assert_eq!(repo.count().await.unwrap(), 0);
        repo.create("ivan", "ivan@test.com", "hash").await.unwrap();
        repo.create("judy", "judy@test.com", "hash").await.unwrap();
        assert_eq!(repo.count().await.unwrap(), 2);
    }

    #[tokio::test]
    async fn test_get_password_hash_by_email() {
        let db = create_test_db().await;
        let repo = UserRepository::new(db.connection());
        let pw = "hashed_password_123";
        repo.create("karen", "karen@test.com", pw).await.unwrap();
        let found_hash = repo.get_password_hash_by_email("karen@test.com").await.unwrap().unwrap();
        assert_eq!(found_hash, pw);
    }

    #[tokio::test]
    async fn test_get_password_hash_not_found() {
        let db = create_test_db().await;
        let repo = UserRepository::new(db.connection());
        let result = repo.get_password_hash_by_email("missing@test.com").await.unwrap();
        assert!(result.is_none());
    }
}
