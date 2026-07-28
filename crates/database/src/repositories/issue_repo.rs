//! Repository adapter for Issue entities.
//!
//! All operations are transactional. SeaORM is kept internal.

use chrono::Utc;
use sea_orm::{
    ActiveModelTrait, ColumnTrait, DatabaseConnection, EntityTrait, PaginatorTrait, QueryFilter,
    QueryOrder, Set,
};
use sourcelab_domain::{Issue, IssueState};
use sourcelab_primitives::{IssueId, RepositoryId, UserId};

use crate::entities::issue;
use crate::error::{DbError, Result};
use crate::mapping::issue as issue_map;

/// Repository for Issue CRUD operations.
pub struct IssueRepository<'a> {
    db: &'a DatabaseConnection,
}

impl<'a> IssueRepository<'a> {
    /// Create a new IssueRepository with the given database connection.
    pub fn new(db: &'a DatabaseConnection) -> Self {
        Self { db }
    }

    /// Insert a new issue. Returns the created issue.
    pub async fn create(
        &self,
        repository_id: RepositoryId,
        author_id: UserId,
        title: &str,
        body: &str,
    ) -> Result<Issue> {
        let id = IssueId::new();
        let active = issue_map::new_active_model(
            id,
            repository_id,
            author_id,
            title,
            body,
            IssueState::Open,
        );
        let model = active.insert(self.db).await.map_err(DbError::from)?;
        issue_map::model_to_domain(&model).map_err(DbError::Internal)
    }

    /// Find an issue by ID.
    pub async fn find_by_id(&self, id: IssueId) -> Result<Option<Issue>> {
        let model = issue::Entity::find_by_id(id.as_uuid().to_string())
            .one(self.db)
            .await
            .map_err(DbError::from)?;
        match model {
            Some(m) => Ok(Some(
                issue_map::model_to_domain(&m).map_err(DbError::Internal)?,
            )),
            None => Ok(None),
        }
    }

    /// List all issues for a repository, ordered by creation date (newest first).
    pub async fn list_by_repository(&self, repository_id: RepositoryId) -> Result<Vec<Issue>> {
        let models = issue::Entity::find()
            .filter(issue::Column::RepositoryId.eq(repository_id.as_uuid().to_string()))
            .order_by_desc(issue::Column::CreatedAt)
            .all(self.db)
            .await
            .map_err(DbError::from)?;
        models
            .iter()
            .map(|m| issue_map::model_to_domain(m).map_err(DbError::Internal))
            .collect()
    }

    /// List issues for a repository filtered by state, ordered by creation date.
    pub async fn list_by_repository_and_state(
        &self,
        repository_id: RepositoryId,
        state: IssueState,
    ) -> Result<Vec<Issue>> {
        let models = issue::Entity::find()
            .filter(issue::Column::RepositoryId.eq(repository_id.as_uuid().to_string()))
            .filter(issue::Column::State.eq(issue_map::state_to_string(state)))
            .order_by_desc(issue::Column::CreatedAt)
            .all(self.db)
            .await
            .map_err(DbError::from)?;
        models
            .iter()
            .map(|m| issue_map::model_to_domain(m).map_err(DbError::Internal))
            .collect()
    }

    /// Update an issue's title, body, and state.
    pub async fn update(
        &self,
        id: IssueId,
        title: &str,
        body: &str,
        state: IssueState,
    ) -> Result<Issue> {
        let model = issue::Entity::find_by_id(id.as_uuid().to_string())
            .one(self.db)
            .await
            .map_err(DbError::from)?
            .ok_or_else(|| DbError::NotFound(format!("issue {id:?}")))?;

        let mut active: issue::ActiveModel = model.into();
        active.title = Set(title.to_string());
        active.body = Set(body.to_string());
        active.state = Set(issue_map::state_to_string(state));
        if state == IssueState::Closed {
            active.closed_at = Set(Some(Utc::now()));
        }
        let updated = active.update(self.db).await.map_err(DbError::from)?;
        issue_map::model_to_domain(&updated).map_err(DbError::Internal)
    }

    /// Close an issue by setting its state and closed_at timestamp.
    pub async fn close(&self, id: IssueId) -> Result<Issue> {
        let model = issue::Entity::find_by_id(id.as_uuid().to_string())
            .one(self.db)
            .await
            .map_err(DbError::from)?
            .ok_or_else(|| DbError::NotFound(format!("issue {id:?}")))?;

        let mut active: issue::ActiveModel = model.into();
        active.state = Set(issue_map::state_to_string(IssueState::Closed));
        active.closed_at = Set(Some(Utc::now()));
        let updated = active.update(self.db).await.map_err(DbError::from)?;
        issue_map::model_to_domain(&updated).map_err(DbError::Internal)
    }

    /// Delete an issue by ID.
    pub async fn delete(&self, id: IssueId) -> Result<()> {
        let result = issue::Entity::delete_by_id(id.as_uuid().to_string())
            .exec(self.db)
            .await
            .map_err(DbError::from)?;
        if result.rows_affected == 0 {
            return Err(DbError::NotFound(format!("issue {id:?}")));
        }
        Ok(())
    }

    /// Count issues in a repository.
    pub async fn count_by_repository(&self, repository_id: RepositoryId) -> Result<u64> {
        let count = issue::Entity::find()
            .filter(issue::Column::RepositoryId.eq(repository_id.as_uuid().to_string()))
            .count(self.db)
            .await
            .map_err(DbError::from)?;
        Ok(count)
    }

    /// Count open issues in a repository.
    pub async fn count_open_by_repository(&self, repository_id: RepositoryId) -> Result<u64> {
        let count = issue::Entity::find()
            .filter(issue::Column::RepositoryId.eq(repository_id.as_uuid().to_string()))
            .filter(issue::Column::State.eq(issue_map::state_to_string(IssueState::Open)))
            .count(self.db)
            .await
            .map_err(DbError::from)?;
        Ok(count)
    }

    /// List all issues across repositories the user has access to.
    /// Returns issues ordered by created_at descending (most recent first).
    pub async fn list_by_user(&self, user_id: UserId) -> Result<Vec<Issue>> {
        let repo_repo = crate::repositories::RepositoryRepository::new(self.db);
        let repos = repo_repo.list_by_user(user_id).await?;

        let mut all_issues = Vec::new();
        for repo in repos {
            let issues = self.list_by_repository(repo.id).await?;
            all_issues.extend(issues);
        }

        all_issues.sort_by_key(|b| std::cmp::Reverse(b.created_at));

        Ok(all_issues)
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::{Database, DatabaseConfig};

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

    async fn seed_repo(db: &Database) -> (RepositoryId, UserId) {
        let user_id = UserId::new();
        let now = chrono::Utc::now();
        crate::entities::user::ActiveModel {
            id: Set(user_id.as_uuid().to_string()),
            username: Set("issue_user".to_string()),
            email: Set("issue@test.com".to_string()),
            password_hash: Set("hash".to_string()),
            created_at: Set(now),
        }.insert(db.connection()).await.unwrap();
        let org_repo = crate::OrganisationRepository::new(db.connection());
        let org = org_repo.create("issue-org", "Issue Org").await.unwrap();
        let proj_repo = crate::ProjectRepository::new(db.connection());
        let proj = proj_repo.create(org.id, "issue-proj", "Issue Proj").await.unwrap();
        let repo_repo = crate::RepositoryRepository::new(db.connection());
        let storage_id = sourcelab_domain::RepositoryStorageId::new();
        let r = repo_repo.create(proj.id, storage_id, user_id, "owner", "issues-repo", sourcelab_domain::RepositoryVisibility::Private).await.unwrap();
        (r.id, user_id)
    }

    #[tokio::test]
    async fn test_create_issue() {
        let db = create_test_db().await;
        let (repo_id, user_id) = seed_repo(&db).await;
        let repo = IssueRepository::new(db.connection());
        let issue = repo.create(repo_id, user_id, "Test Title", "Test body").await.unwrap();
        assert_eq!(issue.title, "Test Title");
        assert_eq!(issue.body, "Test body");
        assert_eq!(issue.state, IssueState::Open);
    }

    #[tokio::test]
    async fn test_find_by_id() {
        let db = create_test_db().await;
        let (repo_id, user_id) = seed_repo(&db).await;
        let repo = IssueRepository::new(db.connection());
        let issue = repo.create(repo_id, user_id, "Title", "Body").await.unwrap();
        let found = repo.find_by_id(issue.id).await.unwrap().unwrap();
        assert_eq!(found.title, "Title");
    }

    #[tokio::test]
    async fn test_find_by_id_not_found() {
        let db = create_test_db().await;
        let repo = IssueRepository::new(db.connection());
        let result = repo.find_by_id(IssueId::new()).await.unwrap();
        assert!(result.is_none());
    }

    #[tokio::test]
    async fn test_list_by_repository() {
        let db = create_test_db().await;
        let (repo_id, user_id) = seed_repo(&db).await;
        let repo = IssueRepository::new(db.connection());
        repo.create(repo_id, user_id, "A", "Body A").await.unwrap();
        repo.create(repo_id, user_id, "B", "Body B").await.unwrap();
        let list = repo.list_by_repository(repo_id).await.unwrap();
        assert_eq!(list.len(), 2);
    }

    #[tokio::test]
    async fn test_list_by_repository_and_state() {
        let db = create_test_db().await;
        let (repo_id, user_id) = seed_repo(&db).await;
        let repo = IssueRepository::new(db.connection());
        let open = repo.create(repo_id, user_id, "Open", "Body").await.unwrap();
        repo.close(open.id).await.unwrap();
        let open_list = repo.list_by_repository_and_state(repo_id, IssueState::Open).await.unwrap();
        let closed_list = repo.list_by_repository_and_state(repo_id, IssueState::Closed).await.unwrap();
        assert_eq!(open_list.len(), 0);
        assert_eq!(closed_list.len(), 1);
    }

    #[tokio::test]
    async fn test_update_issue() {
        let db = create_test_db().await;
        let (repo_id, user_id) = seed_repo(&db).await;
        let repo = IssueRepository::new(db.connection());
        let issue = repo.create(repo_id, user_id, "Old", "Old body").await.unwrap();
        let updated = repo.update(issue.id, "New", "New body", IssueState::Closed).await.unwrap();
        assert_eq!(updated.title, "New");
        assert_eq!(updated.state, IssueState::Closed);
    }

    #[tokio::test]
    async fn test_close_issue() {
        let db = create_test_db().await;
        let (repo_id, user_id) = seed_repo(&db).await;
        let repo = IssueRepository::new(db.connection());
        let issue = repo.create(repo_id, user_id, "Close Me", "Body").await.unwrap();
        let closed = repo.close(issue.id).await.unwrap();
        assert_eq!(closed.state, IssueState::Closed);
        assert!(closed.closed_at.is_some());
    }

    #[tokio::test]
    async fn test_close_issue_not_found() {
        let db = create_test_db().await;
        let repo = IssueRepository::new(db.connection());
        let result = repo.close(IssueId::new()).await;
        assert!(result.is_err());
    }

    #[tokio::test]
    async fn test_delete_issue() {
        let db = create_test_db().await;
        let (repo_id, user_id) = seed_repo(&db).await;
        let repo = IssueRepository::new(db.connection());
        let issue = repo.create(repo_id, user_id, "Del", "Body").await.unwrap();
        repo.delete(issue.id).await.unwrap();
        let found = repo.find_by_id(issue.id).await.unwrap();
        assert!(found.is_none());
    }

    #[tokio::test]
    async fn test_delete_issue_not_found() {
        let db = create_test_db().await;
        let repo = IssueRepository::new(db.connection());
        let result = repo.delete(IssueId::new()).await;
        assert!(result.is_err());
    }

    #[tokio::test]
    async fn test_count_by_repository() {
        let db = create_test_db().await;
        let (repo_id, user_id) = seed_repo(&db).await;
        let repo = IssueRepository::new(db.connection());
        assert_eq!(repo.count_by_repository(repo_id).await.unwrap(), 0);
        repo.create(repo_id, user_id, "C1", "B1").await.unwrap();
        assert_eq!(repo.count_by_repository(repo_id).await.unwrap(), 1);
    }

    #[tokio::test]
    async fn test_count_open_by_repository() {
        let db = create_test_db().await;
        let (repo_id, user_id) = seed_repo(&db).await;
        let repo = IssueRepository::new(db.connection());
        let i = repo.create(repo_id, user_id, "C", "B").await.unwrap();
        assert_eq!(repo.count_open_by_repository(repo_id).await.unwrap(), 1);
        repo.close(i.id).await.unwrap();
        assert_eq!(repo.count_open_by_repository(repo_id).await.unwrap(), 0);
    }
}
