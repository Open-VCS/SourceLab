//! Service traits for repository, issue, and comment management.
//!
//! These traits define the contract between the HTTP layer and the persistence
//! layer. They must not depend on SeaORM or any persistence-specific crate.

use async_trait::async_trait;

use crate::access::RepositoryVisibility;
use crate::error::DomainError;
use crate::issues::{Issue, IssueComment, IssueState};
use crate::pagination::{IssueFilterParams, PaginatedResponse, PaginationParams};
use crate::access::Repository;
use crate::{CommentId, IssueId, ProjectId, RepositoryId, UserId};

/// Service for repository metadata operations.
#[async_trait]
pub trait RepositoryService: Send + Sync {
    /// Create a new repository.
    async fn create_repository(
        &self,
        project_id: ProjectId,
        slug: &str,
        visibility: RepositoryVisibility,
    ) -> Result<Repository, DomainError>;

    /// Get a repository by ID.
    async fn get_repository(&self, id: RepositoryId)
        -> Result<Repository, DomainError>;

    /// List repositories for a project with pagination.
    async fn list_repositories(
        &self,
        project_id: ProjectId,
        params: PaginationParams,
    ) -> Result<PaginatedResponse<Repository>, DomainError>;

    /// Update a repository's metadata (slug, visibility).
    async fn update_repository(
        &self,
        id: RepositoryId,
        slug: &str,
        visibility: RepositoryVisibility,
    ) -> Result<Repository, DomainError>;

    /// Delete a repository.
    async fn delete_repository(&self, id: RepositoryId) -> Result<(), DomainError>;
}

/// Service for issue operations.
#[async_trait]
pub trait IssueService: Send + Sync {
    /// Create a new issue.
    async fn create_issue(
        &self,
        repository_id: RepositoryId,
        author_id: UserId,
        title: &str,
        body: &str,
    ) -> Result<Issue, DomainError>;

    /// Get an issue by ID.
    async fn get_issue(&self, id: IssueId) -> Result<Issue, DomainError>;

    /// List issues for a repository with pagination and optional state filter.
    async fn list_issues(
        &self,
        repository_id: RepositoryId,
        params: IssueFilterParams,
    ) -> Result<PaginatedResponse<Issue>, DomainError>;

    /// Update an issue's title, body, and state.
    async fn update_issue(
        &self,
        id: IssueId,
        title: &str,
        body: &str,
        state: IssueState,
    ) -> Result<Issue, DomainError>;

    /// Close an issue.
    async fn close_issue(&self, id: IssueId) -> Result<Issue, DomainError>;

    /// Delete an issue.
    async fn delete_issue(&self, id: IssueId) -> Result<(), DomainError>;
}

/// Service for issue comment operations.
#[async_trait]
pub trait CommentService: Send + Sync {
    /// Create a new comment on an issue.
    async fn create_comment(
        &self,
        issue_id: IssueId,
        author_id: UserId,
        body: &str,
    ) -> Result<IssueComment, DomainError>;

    /// Get a comment by ID.
    async fn get_comment(&self, id: CommentId) -> Result<IssueComment, DomainError>;

    /// List comments for an issue with pagination.
    async fn list_comments(
        &self,
        issue_id: IssueId,
        params: PaginationParams,
    ) -> Result<PaginatedResponse<IssueComment>, DomainError>;

    /// Update a comment's body.
    async fn update_comment(
        &self,
        id: CommentId,
        body: &str,
    ) -> Result<IssueComment, DomainError>;

    /// Delete a comment.
    async fn delete_comment(&self, id: CommentId) -> Result<(), DomainError>;
}
