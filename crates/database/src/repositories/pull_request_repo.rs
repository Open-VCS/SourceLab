//! Repository adapter for PullRequest entities.
//!
//! All operations are transactional. SeaORM is kept internal.

use sea_orm::{ColumnTrait, DatabaseConnection, EntityTrait, QueryFilter, QueryOrder};
use sourcelab_domain::{PullRequest, RepositoryId, UserId};

use crate::entities::pull_request;
use crate::error::{DbError, Result};
use crate::mapping::pull_request as pr_map;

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

    /// List all pull requests across repositories the user has access to.
    /// Returns pull requests ordered by updated_at descending (most recent first).
    pub async fn list_by_user(&self, user_id: UserId) -> Result<Vec<PullRequest>> {
        let repo_repo = crate::repositories::RepositoryRepository::new(self.db);
        let repos = repo_repo.list_by_user(user_id).await?;

        let mut all_prs = Vec::new();
        for repo in repos {
            let prs = self.list_by_repository(repo.id).await?;
            all_prs.extend(prs);
        }

        all_prs.sort_by_key(|b| std::cmp::Reverse(b.updated_at));

        Ok(all_prs)
    }
}
