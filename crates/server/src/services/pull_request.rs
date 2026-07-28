//! Pull request service with permission checks.

use sourcelab_database::{Database, PullRequestRepository};
use sourcelab_domain::{DomainError, PullRequest, UserId};

/// Service for pull request operations.
pub struct PullRequestService<'a> {
    db: &'a Database,
}

impl<'a> PullRequestService<'a> {
    /// Create a new PullRequestService.
    pub fn new(db: &'a Database) -> Self {
        Self { db }
    }

    /// List all pull requests the user has access to across their repositories.
    pub async fn list_for_user(&self, caller_id: UserId) -> Result<Vec<PullRequest>, DomainError> {
        let conn = self.db.connection();
        let pr_repo = PullRequestRepository::new(conn);

        pr_repo
            .list_by_user(caller_id)
            .await
            .map_err(DomainError::from)
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use sourcelab_database::UserRepository;

    #[tokio::test]
    async fn test_list_for_user_empty() {
        let cfg = sourcelab_database::DatabaseConfig {
            url: "sqlite::memory:".to_string(), max_connections: 1, min_connections: 1, ..Default::default()
        };
        let database = Database::new(cfg).await.unwrap();
        database.apply_sqlite_pragmas().await.unwrap();
        sourcelab_migration::run_migrations(database.connection()).await.unwrap();
        let repo = UserRepository::new(database.connection());
        let user = repo.create("pruser", "pr@test.com", "hash").await.unwrap();
        let svc = PullRequestService::new(&database);
        let prs = svc.list_for_user(user.id).await.unwrap();
        assert!(prs.is_empty());
    }
}
