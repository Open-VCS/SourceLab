//! Issue comment service with permission checks.

use sourcelab_database::{
    Database, IssueCommentRepository, IssueRepository, MembershipRepository,
    ProjectRepository, RepositoryRepository,
};
use sourcelab_domain::{
    CommentId, DomainError, IssueComment, IssueId, Permission, UserId,
};

/// Service for issue comment operations with permission checks.
pub struct CommentService<'a> {
    db: &'a Database,
}

impl<'a> CommentService<'a> {
    /// Create a new CommentService.
    pub fn new(db: &'a Database) -> Self {
        Self { db }
    }

    /// Create a new comment on an issue. Caller must have CommentOnIssue permission.
    pub async fn create(
        &self,
        issue_id: IssueId,
        author_id: UserId,
        body: &str,
    ) -> Result<IssueComment, DomainError> {
        let conn = self.db.connection();
        let comment_repo = IssueCommentRepository::new(conn);
        let issue_repo = IssueRepository::new(conn);
        let repo_repo = RepositoryRepository::new(conn);
        let project_repo = ProjectRepository::new(conn);
        let membership_repo = MembershipRepository::new(conn);

        if body.is_empty() {
            return Err(DomainError::InvalidOperation(
                "comment body must not be empty".to_string(),
            ));
        }

        // Get the issue to find its repository
        let issue = issue_repo
            .find_by_id(issue_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| DomainError::NotFound(format!("issue {issue_id:?}")))?;

        // Walk up to check permissions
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
            .find_by_org_and_user(project.organisation_id, author_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| {
                DomainError::InvalidOperation("not a member of this organisation".to_string())
            })?;

        if !caller_membership.role.allows(Permission::CommentOnIssue) {
            return Err(DomainError::InvalidOperation(
                "insufficient permissions to comment on issues".to_string(),
            ));
        }

        comment_repo
            .create(issue_id, author_id, body)
            .await
            .map_err(DomainError::from)
    }

    /// Get a comment by ID. Caller must have ViewRepository permission.
    pub async fn get(
        &self,
        comment_id: CommentId,
        caller_id: UserId,
    ) -> Result<IssueComment, DomainError> {
        let conn = self.db.connection();
        let comment_repo = IssueCommentRepository::new(conn);
        let issue_repo = IssueRepository::new(conn);
        let repo_repo = RepositoryRepository::new(conn);
        let project_repo = ProjectRepository::new(conn);
        let membership_repo = MembershipRepository::new(conn);

        let comment = comment_repo
            .find_by_id(comment_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| DomainError::NotFound(format!("comment {comment_id:?}")))?;

        let issue = issue_repo
            .find_by_id(comment.issue_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| DomainError::NotFound(format!("issue {:?}", comment.issue_id)))?;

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
                DomainError::InvalidOperation("not a member of this organisation".to_string())
            })?;

        if !caller_membership.role.allows(Permission::ViewRepository) {
            return Err(DomainError::InvalidOperation(
                "insufficient permissions".to_string(),
            ));
        }

        Ok(comment)
    }

    /// List comments for an issue. Caller must have ViewRepository permission.
    pub async fn list_by_issue(
        &self,
        issue_id: IssueId,
        caller_id: UserId,
    ) -> Result<Vec<IssueComment>, DomainError> {
        let conn = self.db.connection();
        let comment_repo = IssueCommentRepository::new(conn);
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
                DomainError::InvalidOperation("not a member of this organisation".to_string())
            })?;

        if !caller_membership.role.allows(Permission::ViewRepository) {
            return Err(DomainError::InvalidOperation(
                "insufficient permissions".to_string(),
            ));
        }

        comment_repo
            .list_by_issue(issue_id)
            .await
            .map_err(DomainError::from)
    }

    /// Update a comment's body. Caller must be the author or have AdministerRepository.
    pub async fn update(
        &self,
        comment_id: CommentId,
        body: &str,
        caller_id: UserId,
    ) -> Result<IssueComment, DomainError> {
        let conn = self.db.connection();
        let comment_repo = IssueCommentRepository::new(conn);
        let issue_repo = IssueRepository::new(conn);
        let repo_repo = RepositoryRepository::new(conn);
        let project_repo = ProjectRepository::new(conn);
        let membership_repo = MembershipRepository::new(conn);

        if body.is_empty() {
            return Err(DomainError::InvalidOperation(
                "comment body must not be empty".to_string(),
            ));
        }

        let comment = comment_repo
            .find_by_id(comment_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| DomainError::NotFound(format!("comment {comment_id:?}")))?;

        let issue = issue_repo
            .find_by_id(comment.issue_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| DomainError::NotFound(format!("issue {:?}", comment.issue_id)))?;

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
                DomainError::InvalidOperation("not a member of this organisation".to_string())
            })?;

        // Only the author or someone with AdministerRepository can update
        if comment.author_id != caller_id
            && !caller_membership
                .role
                .allows(Permission::AdministerRepository)
        {
            return Err(DomainError::InvalidOperation(
                "only the author or an admin can edit comments".to_string(),
            ));
        }

        comment_repo
            .update(comment_id, body)
            .await
            .map_err(DomainError::from)
    }

    /// Delete a comment. Caller must be the author or have AdministerRepository.
    pub async fn delete(
        &self,
        comment_id: CommentId,
        caller_id: UserId,
    ) -> Result<(), DomainError> {
        let conn = self.db.connection();
        let comment_repo = IssueCommentRepository::new(conn);
        let issue_repo = IssueRepository::new(conn);
        let repo_repo = RepositoryRepository::new(conn);
        let project_repo = ProjectRepository::new(conn);
        let membership_repo = MembershipRepository::new(conn);

        let comment = comment_repo
            .find_by_id(comment_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| DomainError::NotFound(format!("comment {comment_id:?}")))?;

        let issue = issue_repo
            .find_by_id(comment.issue_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| DomainError::NotFound(format!("issue {:?}", comment.issue_id)))?;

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
                DomainError::InvalidOperation("not a member of this organisation".to_string())
            })?;

        if comment.author_id != caller_id
            && !caller_membership
                .role
                .allows(Permission::AdministerRepository)
        {
            return Err(DomainError::InvalidOperation(
                "only the author or an admin can delete comments".to_string(),
            ));
        }

        comment_repo
            .delete(comment_id)
            .await
            .map_err(DomainError::from)
    }
}
