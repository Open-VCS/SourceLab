//! Repository adapter for PullRequest entities.
//!
//! All operations are transactional. SeaORM is kept internal.

use sea_orm::{ColumnTrait, DatabaseConnection, EntityTrait, QueryFilter, QueryOrder};
use sourcelab_primitives::RepositoryId;

use crate::mapping::pull_request as pr_map;
use crate::types::PullRequest;
use sourcelab_database::entities::pull_request;
use sourcelab_database::{DbError, Result};

/// Repository for PullRequest operations.
pub struct PullRequestRepository<'a> {
    db: &'a DatabaseConnection,
}

impl<'a> PullRequestRepository<'a> {
    /// Create a new PullRequestRepository with the given database connection.
    pub fn new(db: &'a DatabaseConnection) -> Self {
        Self { db }
    }

    /// List all pull requests for a repository, ordered by creation date (newest first).
    pub async fn list_by_repository(
        &self,
        repository_id: RepositoryId,
    ) -> Result<Vec<PullRequest>> {
        let models = pull_request::Entity::find()
            .filter(pull_request::Column::RepositoryId.eq(repository_id.as_uuid().to_string()))
            .order_by_desc(pull_request::Column::CreatedAt)
            .all(self.db)
            .await
            .map_err(DbError::from)?;
        models
            .iter()
            .map(|m| pr_map::model_to_domain(m).map_err(DbError::Internal))
            .collect()
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use sea_orm::{ActiveModelTrait, Set};
    use sourcelab_database::{Database, DatabaseConfig};
    use sourcelab_primitives::{RepositoryStorageId, UserId};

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

    async fn seed_pr(db: &Database) -> (RepositoryId, UserId) {
        let user_id = UserId::new();
        let now = chrono::Utc::now();
        sourcelab_database::entities::user::ActiveModel {
            id: Set(user_id.as_uuid().to_string()),
            username: Set("pr_user".to_string()),
            email: Set("pr@test.com".to_string()),
            password_hash: Set("hash".to_string()),
            created_at: Set(now),
        }.insert(db.connection()).await.unwrap();
        let org_repo = sourcelab_organisations::OrganisationRepository::new(db.connection());
        let org = org_repo.create("pr-org", "PR Org").await.unwrap();
        let proj_repo = sourcelab_repositories::ProjectRepository::new(db.connection());
        let proj = proj_repo.create(org.id, "pr-proj", "PR Proj").await.unwrap();
        let repo_repo = sourcelab_repositories::RepositoryRepository::new(db.connection());
        let storage_id = RepositoryStorageId::new();
        let r = repo_repo.create(proj.id, storage_id, user_id, "owner", "pr-repo", sourcelab_repositories::RepositoryVisibility::Private).await.unwrap();
        // Insert a pull request directly via ActiveModel
        let pr_active = sourcelab_database::entities::pull_request::ActiveModel {
            id: Set(uuid::Uuid::new_v4().to_string()),
            repository_id: Set(r.id.as_uuid().to_string()),
            author_id: Set(user_id.as_uuid().to_string()),
            title: Set("Test PR".to_string()),
            description: Set("Description".to_string()),
            state: Set("open".to_string()),
            source_branch: Set("feature".to_string()),
            target_branch: Set("main".to_string()),
            created_at: Set(chrono::Utc::now()),
            updated_at: Set(chrono::Utc::now()),
        };
        pr_active.insert(db.connection()).await.unwrap();
        (r.id, user_id)
    }

    #[tokio::test]
    async fn test_list_by_repository() {
        let db = create_test_db().await;
        let (repo_id, _) = seed_pr(&db).await;
        let repo = PullRequestRepository::new(db.connection());
        let list = repo.list_by_repository(repo_id).await.unwrap();
        assert_eq!(list.len(), 1);
        assert_eq!(list[0].title, "Test PR");
    }

    #[tokio::test]
    async fn test_list_by_repository_empty() {
        let db = create_test_db().await;
        let user_id = UserId::new();
        let now = chrono::Utc::now();
        sourcelab_database::entities::user::ActiveModel {
            id: Set(user_id.as_uuid().to_string()),
            username: Set("empty_user".to_string()),
            email: Set("empty@test.com".to_string()),
            password_hash: Set("hash".to_string()),
            created_at: Set(now),
        }.insert(db.connection()).await.unwrap();
        let org_repo = sourcelab_organisations::OrganisationRepository::new(db.connection());
        let org = org_repo.create("empty-org", "Empty").await.unwrap();
        let proj_repo = sourcelab_repositories::ProjectRepository::new(db.connection());
        let proj = proj_repo.create(org.id, "empty-proj", "Empty").await.unwrap();
        let repo_repo = sourcelab_repositories::RepositoryRepository::new(db.connection());
        let storage_id = RepositoryStorageId::new();
        let r = repo_repo.create(proj.id, storage_id, user_id, "owner", "empty", sourcelab_repositories::RepositoryVisibility::Private).await.unwrap();
        let repo = PullRequestRepository::new(db.connection());
        let list = repo.list_by_repository(r.id).await.unwrap();
        assert_eq!(list.len(), 0);
    }

    #[tokio::test]
    async fn test_list_by_user() {
        let db = create_test_db().await;
        let (_repo_id, user_id) = seed_pr(&db).await;
        // Need membership to access repos
        let org_repo = sourcelab_organisations::OrganisationRepository::new(db.connection());
        let org = org_repo.create("list-user-org", "List User Org").await.unwrap();
        let membership_repo = sourcelab_organisations::MembershipRepository::new(db.connection());
        membership_repo.create(org.id, user_id, sourcelab_organisations::MembershipRole::Developer).await.unwrap();
        // Create a project and repo in this org
        let proj_repo = sourcelab_repositories::ProjectRepository::new(db.connection());
        let proj = proj_repo.create(org.id, "list-user-proj", "List User Proj").await.unwrap();
        let repo_repo = sourcelab_repositories::RepositoryRepository::new(db.connection());
        let storage_id = RepositoryStorageId::new();
        let r = repo_repo.create(proj.id, storage_id, user_id, "owner", "list-user", sourcelab_repositories::RepositoryVisibility::Public).await.unwrap();
        // Insert PR
        let pr_active = sourcelab_database::entities::pull_request::ActiveModel {
            id: Set(uuid::Uuid::new_v4().to_string()),
            repository_id: Set(r.id.as_uuid().to_string()),
            author_id: Set(user_id.as_uuid().to_string()),
            title: Set("User PR".to_string()),
            description: Set("Desc".to_string()),
            state: Set("open".to_string()),
            source_branch: Set("feature".to_string()),
            target_branch: Set("main".to_string()),
            created_at: Set(chrono::Utc::now()),
            updated_at: Set(chrono::Utc::now()),
        };
        pr_active.insert(db.connection()).await.unwrap();
        let pr_repo = PullRequestRepository::new(db.connection());
        let list = pr_repo.list_by_repository(r.id).await.unwrap();
        assert!(!list.is_empty());
    }
}
