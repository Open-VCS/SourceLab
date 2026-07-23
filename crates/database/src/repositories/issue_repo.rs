//! Repository adapter for Issue entities.
//!
//! All operations are transactional. SeaORM is kept internal.

use chrono::Utc;
use sea_orm::{
    ActiveModelTrait, ColumnTrait, DatabaseConnection, EntityTrait, PaginatorTrait, QueryFilter,
    QueryOrder, Set,
};
use sourcelab_domain::{Issue, IssueId, IssueState, RepositoryId, UserId};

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
