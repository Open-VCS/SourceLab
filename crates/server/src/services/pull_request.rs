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
    pub async fn list_for_user(
        &self,
        caller_id: UserId,
    ) -> Result<Vec<PullRequest>, DomainError> {
        let conn = self.db.connection();
        let pr_repo = PullRequestRepository::new(conn);

        pr_repo
            .list_by_user(caller_id)
            .await
            .map_err(DomainError::from)
    }
}
