//! Repository adapter for Project entities.
//!
//! All operations are transactional. SeaORM is kept internal.

use sea_orm::{
    ActiveModelTrait, ColumnTrait, DatabaseConnection, EntityTrait, PaginatorTrait, QueryFilter,
    QueryOrder, Set,
};
use sourcelab_primitives::{OrganisationId, ProjectId};

use crate::mapping::project as project_map;
use crate::types::Project;
use sourcelab_database::entities::project;
use sourcelab_database::error::{DbError, Result};

/// Repository for Project CRUD operations.
pub struct ProjectRepository<'a> {
    db: &'a DatabaseConnection,
}

impl<'a> ProjectRepository<'a> {
    /// Create a new ProjectRepository with the given database connection.
    pub fn new(db: &'a DatabaseConnection) -> Self {
        Self { db }
    }

    /// Insert a new project. Returns the created project.
    pub async fn create(
        &self,
        organisation_id: OrganisationId,
        slug: &str,
        name: &str,
    ) -> Result<Project> {
        let id = ProjectId::new();
        let active = project_map::new_active_model(id, organisation_id, slug, name);
        let model = active.insert(self.db).await.map_err(DbError::from)?;
        project_map::model_to_domain(&model).map_err(DbError::Internal)
    }

    /// Find a project by ID.
    pub async fn find_by_id(&self, id: ProjectId) -> Result<Option<Project>> {
        let model = project::Entity::find_by_id(id.as_uuid().to_string())
            .one(self.db)
            .await
            .map_err(DbError::from)?;
        match model {
            Some(m) => Ok(Some(
                project_map::model_to_domain(&m).map_err(DbError::Internal)?,
            )),
            None => Ok(None),
        }
    }

    /// Find a project by organisation and slug.
    pub async fn find_by_org_and_slug(
        &self,
        organisation_id: OrganisationId,
        slug: &str,
    ) -> Result<Option<Project>> {
        let model = project::Entity::find()
            .filter(project::Column::OrganisationId.eq(organisation_id.as_uuid().to_string()))
            .filter(project::Column::Slug.eq(slug))
            .one(self.db)
            .await
            .map_err(DbError::from)?;
        match model {
            Some(m) => Ok(Some(
                project_map::model_to_domain(&m).map_err(DbError::Internal)?,
            )),
            None => Ok(None),
        }
    }

    /// List all projects for an organisation, ordered by slug.
    pub async fn list_by_organisation(
        &self,
        organisation_id: OrganisationId,
    ) -> Result<Vec<Project>> {
        let models = project::Entity::find()
            .filter(project::Column::OrganisationId.eq(organisation_id.as_uuid().to_string()))
            .order_by_asc(project::Column::Slug)
            .all(self.db)
            .await
            .map_err(DbError::from)?;
        models
            .iter()
            .map(|m| project_map::model_to_domain(m).map_err(DbError::Internal))
            .collect()
    }

    /// Update a project's slug and name.
    pub async fn update(&self, id: ProjectId, slug: &str, name: &str) -> Result<Project> {
        let model = project::Entity::find_by_id(id.as_uuid().to_string())
            .one(self.db)
            .await
            .map_err(DbError::from)?
            .ok_or_else(|| DbError::NotFound(format!("project {id:?}")))?;

        let mut active: project::ActiveModel = model.into();
        active.slug = Set(slug.to_string());
        active.name = Set(name.to_string());
        let updated = active.update(self.db).await.map_err(DbError::from)?;
        project_map::model_to_domain(&updated).map_err(DbError::Internal)
    }

    /// Delete a project by ID.
    pub async fn delete(&self, id: ProjectId) -> Result<()> {
        let result = project::Entity::delete_by_id(id.as_uuid().to_string())
            .exec(self.db)
            .await
            .map_err(DbError::from)?;
        if result.rows_affected == 0 {
            return Err(DbError::NotFound(format!("project {id:?}")));
        }
        Ok(())
    }

    /// Count projects in an organisation.
    pub async fn count_by_organisation(&self, organisation_id: OrganisationId) -> Result<u64> {
        let count = project::Entity::find()
            .filter(project::Column::OrganisationId.eq(organisation_id.as_uuid().to_string()))
            .count(self.db)
            .await
            .map_err(DbError::from)?;
        Ok(count)
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use sourcelab_primitives::UserId;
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

    async fn seed_org(db: &Database) -> OrganisationId {
        let repo = sourcelab_organisations::OrganisationRepository::new(db.connection());
        repo.create("proj-org", "Proj Org").await.unwrap().id
    }

    #[tokio::test]
    async fn test_create_project() {
        let db = create_test_db().await;
        let org_id = seed_org(&db).await;
        let repo = ProjectRepository::new(db.connection());
        let project = repo.create(org_id, "my-project", "My Project").await.unwrap();
        assert_eq!(project.slug, "my-project");
        assert_eq!(project.name, "My Project");
        assert_eq!(project.organisation_id, org_id);
    }

    #[tokio::test]
    async fn test_find_by_id() {
        let db = create_test_db().await;
        let org_id = seed_org(&db).await;
        let repo = ProjectRepository::new(db.connection());
        let project = repo.create(org_id, "test", "Test").await.unwrap();
        let found = repo.find_by_id(project.id).await.unwrap().unwrap();
        assert_eq!(found.slug, "test");
    }

    #[tokio::test]
    async fn test_find_by_id_not_found() {
        let db = create_test_db().await;
        let repo = ProjectRepository::new(db.connection());
        let result = repo.find_by_id(ProjectId::new()).await.unwrap();
        assert!(result.is_none());
    }

    #[tokio::test]
    async fn test_find_by_org_and_slug() {
        let db = create_test_db().await;
        let org_id = seed_org(&db).await;
        let repo = ProjectRepository::new(db.connection());
        repo.create(org_id, "alpha", "Alpha").await.unwrap();
        let found = repo.find_by_org_and_slug(org_id, "alpha").await.unwrap().unwrap();
        assert_eq!(found.name, "Alpha");
    }

    #[tokio::test]
    async fn test_find_by_org_and_slug_not_found() {
        let db = create_test_db().await;
        let org_id = seed_org(&db).await;
        let repo = ProjectRepository::new(db.connection());
        let result = repo.find_by_org_and_slug(org_id, "nonexistent").await.unwrap();
        assert!(result.is_none());
    }

    #[tokio::test]
    async fn test_list_by_organisation() {
        let db = create_test_db().await;
        let org_id = seed_org(&db).await;
        let repo = ProjectRepository::new(db.connection());
        repo.create(org_id, "a", "A").await.unwrap();
        repo.create(org_id, "b", "B").await.unwrap();
        let list = repo.list_by_organisation(org_id).await.unwrap();
        assert_eq!(list.len(), 2);
    }

    #[tokio::test]
    async fn test_list_by_user() {
        let db = create_test_db().await;
        let org_id = seed_org(&db).await;
        let user_id = UserId::new();
        let now = chrono::Utc::now();
        sourcelab_database::entities::user::ActiveModel {
            id: Set(user_id.as_uuid().to_string()),
            username: Set("user".to_string()),
            email: Set("user@test.com".to_string()),
            password_hash: Set("hash".to_string()),
            created_at: Set(now),
        }.insert(db.connection()).await.unwrap();
        let membership_repo = sourcelab_organisations::MembershipRepository::new(db.connection());
        membership_repo.create(org_id, user_id, sourcelab_organisations::MembershipRole::Developer).await.unwrap();
        let repo = ProjectRepository::new(db.connection());
        repo.create(org_id, "visible", "Visible").await.unwrap();
        let list = repo.list_by_organisation(org_id).await.unwrap();
        assert_eq!(list.len(), 1);
    }

    #[tokio::test]
    async fn test_update_project() {
        let db = create_test_db().await;
        let org_id = seed_org(&db).await;
        let repo = ProjectRepository::new(db.connection());
        let project = repo.create(org_id, "old", "Old").await.unwrap();
        let updated = repo.update(project.id, "new", "New").await.unwrap();
        assert_eq!(updated.slug, "new");
        assert_eq!(updated.name, "New");
    }

    #[tokio::test]
    async fn test_update_project_not_found() {
        let db = create_test_db().await;
        let repo = ProjectRepository::new(db.connection());
        let result = repo.update(ProjectId::new(), "x", "X").await;
        assert!(result.is_err());
        assert!(matches!(result.unwrap_err(), DbError::NotFound(_)));
    }

    #[tokio::test]
    async fn test_delete_project() {
        let db = create_test_db().await;
        let org_id = seed_org(&db).await;
        let repo = ProjectRepository::new(db.connection());
        let project = repo.create(org_id, "tmp", "Tmp").await.unwrap();
        repo.delete(project.id).await.unwrap();
        let found = repo.find_by_id(project.id).await.unwrap();
        assert!(found.is_none());
    }

    #[tokio::test]
    async fn test_delete_project_not_found() {
        let db = create_test_db().await;
        let repo = ProjectRepository::new(db.connection());
        let result = repo.delete(ProjectId::new()).await;
        assert!(result.is_err());
    }

    #[tokio::test]
    async fn test_count_by_organisation() {
        let db = create_test_db().await;
        let org_id = seed_org(&db).await;
        let repo = ProjectRepository::new(db.connection());
        assert_eq!(repo.count_by_organisation(org_id).await.unwrap(), 0);
        repo.create(org_id, "p1", "P1").await.unwrap();
        assert_eq!(repo.count_by_organisation(org_id).await.unwrap(), 1);
    }
}
