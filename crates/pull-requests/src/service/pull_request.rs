//! Pull request service with permission checks.

use sourcelab_database::Database;
use sourcelab_organisations::MembershipRepository;
use sourcelab_primitives::{DomainError, UserId};
use sourcelab_repositories::RepositoryRepository;

use crate::repo::PullRequestRepository;
use crate::types::PullRequest;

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
        let membership_repo = MembershipRepository::new(conn);
        let memberships = membership_repo.list_by_user(caller_id).await.map_err(DomainError::from)?;

        let mut all_prs = Vec::new();
        for mship in &memberships {
            let projects = sourcelab_repositories::ProjectRepository::new(conn)
                .list_by_organisation(mship.organisation_id)
                .await
                .map_err(DomainError::from)?;
            for project in &projects {
                let repos = RepositoryRepository::new(conn)
                    .list_by_project(project.id)
                    .await
                    .map_err(DomainError::from)?;
                for repo in &repos {
                    let prs = pr_repo.list_by_repository(repo.id).await.map_err(DomainError::from)?;
                    all_prs.extend(prs);
                }
            }
        }

        all_prs.sort_by_key(|b| std::cmp::Reverse(b.updated_at));
        Ok(all_prs)
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use sourcelab_users::UserRepository;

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
