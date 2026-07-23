//! Issue service with permission checks.

use sourcelab_database::{
    Database, IssueRepository, MembershipRepository, ProjectRepository, RepositoryRepository,
};
use sourcelab_domain::{DomainError, Issue, IssueId, IssueState, Permission, RepositoryId, UserId};

/// Service for issue operations with permission checks.
pub struct IssueService<'a> {
    db: &'a Database,
}

impl<'a> IssueService<'a> {
    /// Create a new IssueService.
    pub fn new(db: &'a Database) -> Self {
        Self { db }
    }

    /// Create a new issue. Caller must have CreateIssue permission.
    pub async fn create(
        &self,
        repository_id: RepositoryId,
        author_id: UserId,
        title: &str,
        body: &str,
    ) -> Result<Issue, DomainError> {
        let conn = self.db.connection();
        let repo_repo = RepositoryRepository::new(conn);
        let project_repo = ProjectRepository::new(conn);
        let membership_repo = MembershipRepository::new(conn);
        let issue_repo = IssueRepository::new(conn);

        if title.is_empty() || title.len() > 255 {
            return Err(DomainError::InvalidOperation(
                "title must be between 1 and 255 characters".to_string(),
            ));
        }

        // Get the repository to find its org
        let repo = repo_repo
            .find_by_id(repository_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| DomainError::NotFound(format!("repository {repository_id:?}")))?;

        let project = project_repo
            .find_by_id(repo.project_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| DomainError::NotFound(format!("project {:?}", repo.project_id)))?;

        let caller_membership = membership_repo
            .find_by_org_and_user(project.organisation_id, author_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| {
                DomainError::PermissionDenied("not a member of this organisation".to_string())
            })?;

        if !caller_membership.role.allows(Permission::CreateIssue) {
            return Err(DomainError::PermissionDenied(
                "insufficient permissions to create issues".to_string(),
            ));
        }

        issue_repo
            .create(repository_id, author_id, title, body)
            .await
            .map_err(DomainError::from)
    }

    /// Get an issue by ID. Caller must have ViewRepository permission on the parent repo.
    pub async fn get(&self, issue_id: IssueId, caller_id: UserId) -> Result<Issue, DomainError> {
        let conn = self.db.connection();
        let issue_repo = IssueRepository::new(conn);
        let repo_repo = RepositoryRepository::new(conn);
        let project_repo = ProjectRepository::new(conn);
        let membership_repo = MembershipRepository::new(conn);

        let issue = issue_repo
            .find_by_id(issue_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| DomainError::NotFound(format!("issue {issue_id:?}")))?;

        let repo = repo_repo
            .find_by_id(issue.repository_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| {
                DomainError::NotFound(format!("repository {:?}", issue.repository_id))
            })?;

        let project = project_repo
            .find_by_id(repo.project_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| DomainError::NotFound(format!("project {:?}", repo.project_id)))?;

        let caller_membership = membership_repo
            .find_by_org_and_user(project.organisation_id, caller_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| {
                DomainError::PermissionDenied("not a member of this organisation".to_string())
            })?;

        if !caller_membership.role.allows(Permission::ViewRepository) {
            return Err(DomainError::PermissionDenied(
                "insufficient permissions".to_string(),
            ));
        }

        Ok(issue)
    }

    /// List issues for a repository. Caller must have ViewRepository permission.
    pub async fn list_by_repository(
        &self,
        repository_id: RepositoryId,
        state_filter: Option<IssueState>,
        caller_id: UserId,
    ) -> Result<Vec<Issue>, DomainError> {
        let conn = self.db.connection();
        let issue_repo = IssueRepository::new(conn);
        let repo_repo = RepositoryRepository::new(conn);
        let project_repo = ProjectRepository::new(conn);
        let membership_repo = MembershipRepository::new(conn);

        let repo = repo_repo
            .find_by_id(repository_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| DomainError::NotFound(format!("repository {repository_id:?}")))?;

        let project = project_repo
            .find_by_id(repo.project_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| DomainError::NotFound(format!("project {:?}", repo.project_id)))?;

        let caller_membership = membership_repo
            .find_by_org_and_user(project.organisation_id, caller_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| {
                DomainError::PermissionDenied("not a member of this organisation".to_string())
            })?;

        if !caller_membership.role.allows(Permission::ViewRepository) {
            return Err(DomainError::PermissionDenied(
                "insufficient permissions".to_string(),
            ));
        }

        match state_filter {
            Some(state) => issue_repo
                .list_by_repository_and_state(repository_id, state)
                .await
                .map_err(DomainError::from),
            None => issue_repo
                .list_by_repository(repository_id)
                .await
                .map_err(DomainError::from),
        }
    }

    /// Update an issue. Caller must have ViewRepository permission (reporter role).
    pub async fn update(
        &self,
        issue_id: IssueId,
        title: &str,
        body: &str,
        state: IssueState,
        caller_id: UserId,
    ) -> Result<Issue, DomainError> {
        let conn = self.db.connection();
        let issue_repo = IssueRepository::new(conn);
        let repo_repo = RepositoryRepository::new(conn);
        let project_repo = ProjectRepository::new(conn);
        let membership_repo = MembershipRepository::new(conn);

        if title.is_empty() || title.len() > 255 {
            return Err(DomainError::InvalidOperation(
                "title must be between 1 and 255 characters".to_string(),
            ));
        }

        let issue = issue_repo
            .find_by_id(issue_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| DomainError::NotFound(format!("issue {issue_id:?}")))?;

        let repo = repo_repo
            .find_by_id(issue.repository_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| {
                DomainError::NotFound(format!("repository {:?}", issue.repository_id))
            })?;

        let project = project_repo
            .find_by_id(repo.project_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| DomainError::NotFound(format!("project {:?}", repo.project_id)))?;

        let caller_membership = membership_repo
            .find_by_org_and_user(project.organisation_id, caller_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| {
                DomainError::PermissionDenied("not a member of this organisation".to_string())
            })?;

        if !caller_membership.role.allows(Permission::CommentOnIssue) {
            return Err(DomainError::PermissionDenied(
                "insufficient permissions to update issues".to_string(),
            ));
        }

        issue_repo
            .update(issue_id, title, body, state)
            .await
            .map_err(DomainError::from)
    }

    /// Close an issue. Caller must have ViewRepository permission.
    pub async fn close(&self, issue_id: IssueId, caller_id: UserId) -> Result<Issue, DomainError> {
        let conn = self.db.connection();
        let issue_repo = IssueRepository::new(conn);
        let repo_repo = RepositoryRepository::new(conn);
        let project_repo = ProjectRepository::new(conn);
        let membership_repo = MembershipRepository::new(conn);

        let issue = issue_repo
            .find_by_id(issue_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| DomainError::NotFound(format!("issue {issue_id:?}")))?;

        let repo = repo_repo
            .find_by_id(issue.repository_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| {
                DomainError::NotFound(format!("repository {:?}", issue.repository_id))
            })?;

        let project = project_repo
            .find_by_id(repo.project_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| DomainError::NotFound(format!("project {:?}", repo.project_id)))?;

        let caller_membership = membership_repo
            .find_by_org_and_user(project.organisation_id, caller_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| {
                DomainError::PermissionDenied("not a member of this organisation".to_string())
            })?;

        if !caller_membership.role.allows(Permission::CommentOnIssue) {
            return Err(DomainError::PermissionDenied(
                "insufficient permissions to close issues".to_string(),
            ));
        }

        issue_repo.close(issue_id).await.map_err(DomainError::from)
    }

    /// Delete an issue. Caller must have AdministerRepository permission.
    pub async fn delete(&self, issue_id: IssueId, caller_id: UserId) -> Result<(), DomainError> {
        let conn = self.db.connection();
        let issue_repo = IssueRepository::new(conn);
        let repo_repo = RepositoryRepository::new(conn);
        let project_repo = ProjectRepository::new(conn);
        let membership_repo = MembershipRepository::new(conn);

        let issue = issue_repo
            .find_by_id(issue_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| DomainError::NotFound(format!("issue {issue_id:?}")))?;

        let repo = repo_repo
            .find_by_id(issue.repository_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| {
                DomainError::NotFound(format!("repository {:?}", issue.repository_id))
            })?;

        let project = project_repo
            .find_by_id(repo.project_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| DomainError::NotFound(format!("project {:?}", repo.project_id)))?;

        let caller_membership = membership_repo
            .find_by_org_and_user(project.organisation_id, caller_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| {
                DomainError::PermissionDenied("not a member of this organisation".to_string())
            })?;

        if !caller_membership
            .role
            .allows(Permission::AdministerRepository)
        {
            return Err(DomainError::PermissionDenied(
                "insufficient permissions to delete issues".to_string(),
            ));
        }

        issue_repo.delete(issue_id).await.map_err(DomainError::from)
    }

    /// List all issues the user has access to across their repositories.
    pub async fn list_for_user(
        &self,
        caller_id: UserId,
    ) -> Result<Vec<Issue>, DomainError> {
        let conn = self.db.connection();
        let issue_repo = IssueRepository::new(conn);

        issue_repo
            .list_by_user(caller_id)
            .await
            .map_err(DomainError::from)
    }
}
