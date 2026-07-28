//! Repository adapter for Organisation entities.
//!
//! All operations are transactional. SeaORM is kept internal.

use sea_orm::{
    ActiveModelTrait, ColumnTrait, DatabaseConnection, EntityTrait, PaginatorTrait, QueryFilter,
    QueryOrder, Set,
};
use sourcelab_primitives::OrganisationId;

use sourcelab_database::entities::organisation;
use sourcelab_database::error::{DbError, Result};
use crate::mapping::organisation as org_map;
use crate::types::Organisation;

/// Repository for Organisation CRUD operations.
pub struct OrganisationRepository<'a> {
    db: &'a DatabaseConnection,
}

impl<'a> OrganisationRepository<'a> {
    /// Create a new OrganisationRepository with the given database connection.
    pub fn new(db: &'a DatabaseConnection) -> Self {
        Self { db }
    }

    /// Insert a new organisation. Returns the created organisation.
    pub async fn create(&self, slug: &str, name: &str) -> Result<Organisation> {
        let id = OrganisationId::new();
        let active = org_map::new_active_model(id, slug, name);
        let model = active.insert(self.db).await.map_err(DbError::from)?;
        org_map::model_to_domain(&model).map_err(DbError::Internal)
    }

    /// Find an organisation by ID.
    pub async fn find_by_id(&self, id: OrganisationId) -> Result<Option<Organisation>> {
        let model = organisation::Entity::find_by_id(id.as_uuid().to_string())
            .one(self.db)
            .await
            .map_err(DbError::from)?;
        match model {
            Some(m) => Ok(Some(
                org_map::model_to_domain(&m).map_err(DbError::Internal)?,
            )),
            None => Ok(None),
        }
    }

    /// Find an organisation by slug.
    pub async fn find_by_slug(&self, slug: &str) -> Result<Option<Organisation>> {
        let model = organisation::Entity::find()
            .filter(organisation::Column::Slug.eq(slug))
            .one(self.db)
            .await
            .map_err(DbError::from)?;
        match model {
            Some(m) => Ok(Some(
                org_map::model_to_domain(&m).map_err(DbError::Internal)?,
            )),
            None => Ok(None),
        }
    }

    /// List all organisations ordered by slug.
    pub async fn list(&self) -> Result<Vec<Organisation>> {
        let models = organisation::Entity::find()
            .order_by_asc(organisation::Column::Slug)
            .all(self.db)
            .await
            .map_err(DbError::from)?;
        models
            .iter()
            .map(|m| org_map::model_to_domain(m).map_err(DbError::Internal))
            .collect()
    }

    /// Update an organisation's slug and name.
    pub async fn update(&self, id: OrganisationId, slug: &str, name: &str) -> Result<Organisation> {
        let model = organisation::Entity::find_by_id(id.as_uuid().to_string())
            .one(self.db)
            .await
            .map_err(DbError::from)?
            .ok_or_else(|| DbError::NotFound(format!("organisation {id:?}")))?;

        let mut active: organisation::ActiveModel = model.into();
        active.slug = Set(slug.to_string());
        active.name = Set(name.to_string());
        let updated = active.update(self.db).await.map_err(DbError::from)?;
        org_map::model_to_domain(&updated).map_err(DbError::Internal)
    }

    /// Delete an organisation by ID.
    pub async fn delete(&self, id: OrganisationId) -> Result<()> {
        let result = organisation::Entity::delete_by_id(id.as_uuid().to_string())
            .exec(self.db)
            .await
            .map_err(DbError::from)?;
        if result.rows_affected == 0 {
            return Err(DbError::NotFound(format!("organisation {id:?}")));
        }
        Ok(())
    }

    /// Count all organisations.
    pub async fn count(&self) -> Result<u64> {
        let count = organisation::Entity::find()
            .count(self.db)
            .await
            .map_err(DbError::from)?;
        Ok(count)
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
    async fn test_create_organisation() {
        let db = create_test_db().await;
        let repo = OrganisationRepository::new(db.connection());
        let org = repo.create("acme", "Acme Corp").await.unwrap();
        assert_eq!(org.slug, "acme");
        assert_eq!(org.name, "Acme Corp");
    }

    #[tokio::test]
    async fn test_find_by_id() {
        let db = create_test_db().await;
        let repo = OrganisationRepository::new(db.connection());
        let org = repo.create("beta", "Beta Inc").await.unwrap();
        let found = repo.find_by_id(org.id).await.unwrap().unwrap();
        assert_eq!(found.slug, "beta");
    }

    #[tokio::test]
    async fn test_find_by_id_not_found() {
        let db = create_test_db().await;
        let repo = OrganisationRepository::new(db.connection());
        let result = repo.find_by_id(OrganisationId::new()).await.unwrap();
        assert!(result.is_none());
    }

    #[tokio::test]
    async fn test_find_by_slug() {
        let db = create_test_db().await;
        let repo = OrganisationRepository::new(db.connection());
        repo.create("gamma", "Gamma LLC").await.unwrap();
        let found = repo.find_by_slug("gamma").await.unwrap().unwrap();
        assert_eq!(found.name, "Gamma LLC");
    }

    #[tokio::test]
    async fn test_find_by_slug_not_found() {
        let db = create_test_db().await;
        let repo = OrganisationRepository::new(db.connection());
        let result = repo.find_by_slug("nonexistent").await.unwrap();
        assert!(result.is_none());
    }

    #[tokio::test]
    async fn test_list_organisations() {
        let db = create_test_db().await;
        let repo = OrganisationRepository::new(db.connection());
        repo.create("a", "A").await.unwrap();
        repo.create("b", "B").await.unwrap();
        let list = repo.list().await.unwrap();
        assert_eq!(list.len(), 2);
    }

    #[tokio::test]
    async fn test_update_organisation() {
        let db = create_test_db().await;
        let repo = OrganisationRepository::new(db.connection());
        let org = repo.create("old", "Old Name").await.unwrap();
        let updated = repo.update(org.id, "new", "New Name").await.unwrap();
        assert_eq!(updated.slug, "new");
        assert_eq!(updated.name, "New Name");
    }

    #[tokio::test]
    async fn test_update_organisation_not_found() {
        let db = create_test_db().await;
        let repo = OrganisationRepository::new(db.connection());
        let result = repo.update(OrganisationId::new(), "x", "X").await;
        assert!(result.is_err());
        assert!(matches!(result.unwrap_err(), DbError::NotFound(_)));
    }

    #[tokio::test]
    async fn test_delete_organisation() {
        let db = create_test_db().await;
        let repo = OrganisationRepository::new(db.connection());
        let org = repo.create("tmp", "Tmp").await.unwrap();
        repo.delete(org.id).await.unwrap();
        let found = repo.find_by_id(org.id).await.unwrap();
        assert!(found.is_none());
    }

    #[tokio::test]
    async fn test_delete_organisation_not_found() {
        let db = create_test_db().await;
        let repo = OrganisationRepository::new(db.connection());
        let result = repo.delete(OrganisationId::new()).await;
        assert!(result.is_err());
    }

    #[tokio::test]
    async fn test_count_organisations() {
        let db = create_test_db().await;
        let repo = OrganisationRepository::new(db.connection());
        assert_eq!(repo.count().await.unwrap(), 0);
        repo.create("x", "X").await.unwrap();
        assert_eq!(repo.count().await.unwrap(), 1);
    }
}
