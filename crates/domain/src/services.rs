//! Service traits for repository, issue, and comment management.
//!
//! These traits define the contract between the HTTP layer and the persistence
//! layer. They must not depend on SeaORM or any persistence-specific crate.

use async_trait::async_trait;

use crate::access::Repository;
use crate::access::RepositoryVisibility;
use sourcelab_primitives::DomainError;
use crate::issues::{Issue, IssueComment, IssueState};
use sourcelab_primitives::{IssueFilterParams, PaginatedResponse, PaginationParams};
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
    async fn get_repository(&self, id: RepositoryId) -> Result<Repository, DomainError>;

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
    async fn update_comment(&self, id: CommentId, body: &str) -> Result<IssueComment, DomainError>;

    /// Delete a comment.
    async fn delete_comment(&self, id: CommentId) -> Result<(), DomainError>;
}

#[cfg(test)]
mod tests {
    /// Compile-time check that trait bounds are satisfiable.
    ///
    /// These structs implement the service traits with minimal bodies
    /// to verify all trait methods have valid signatures.
    use std::sync::Arc;
    use async_trait::async_trait;
    use crate::*;

    struct MockRepoService;

    #[async_trait]
    impl super::RepositoryService for MockRepoService {
        async fn create_repository(
            &self,
            _project_id: ProjectId,
            _slug: &str,
            _visibility: RepositoryVisibility,
        ) -> std::result::Result<Repository, DomainError> {
            Err(DomainError::Internal("mock".to_string()))
        }
        async fn get_repository(&self, _id: RepositoryId) -> std::result::Result<Repository, DomainError> {
            Err(DomainError::Internal("mock".to_string()))
        }
        async fn list_repositories(
            &self,
            _project_id: ProjectId,
            _params: PaginationParams,
        ) -> std::result::Result<PaginatedResponse<Repository>, DomainError> {
            Err(DomainError::Internal("mock".to_string()))
        }
        async fn update_repository(
            &self,
            _id: RepositoryId,
            _slug: &str,
            _visibility: RepositoryVisibility,
        ) -> std::result::Result<Repository, DomainError> {
            Err(DomainError::Internal("mock".to_string()))
        }
        async fn delete_repository(&self, _id: RepositoryId) -> std::result::Result<(), DomainError> {
            Err(DomainError::Internal("mock".to_string()))
        }
    }

    struct MockIssueService;

    #[async_trait]
    impl super::IssueService for MockIssueService {
        async fn create_issue(
            &self,
            _repository_id: RepositoryId,
            _author_id: UserId,
            _title: &str,
            _body: &str,
        ) -> std::result::Result<Issue, DomainError> {
            Err(DomainError::Internal("mock".to_string()))
        }
        async fn get_issue(&self, _id: IssueId) -> std::result::Result<Issue, DomainError> {
            Err(DomainError::Internal("mock".to_string()))
        }
        async fn list_issues(
            &self,
            _repository_id: RepositoryId,
            _params: IssueFilterParams,
        ) -> std::result::Result<PaginatedResponse<Issue>, DomainError> {
            Err(DomainError::Internal("mock".to_string()))
        }
        async fn update_issue(
            &self,
            _id: IssueId,
            _title: &str,
            _body: &str,
            _state: IssueState,
        ) -> std::result::Result<Issue, DomainError> {
            Err(DomainError::Internal("mock".to_string()))
        }
        async fn close_issue(&self, _id: IssueId) -> std::result::Result<Issue, DomainError> {
            Err(DomainError::Internal("mock".to_string()))
        }
        async fn delete_issue(&self, _id: IssueId) -> std::result::Result<(), DomainError> {
            Err(DomainError::Internal("mock".to_string()))
        }
    }

    struct MockCommentService;

    #[async_trait]
    impl super::CommentService for MockCommentService {
        async fn create_comment(
            &self,
            _issue_id: IssueId,
            _author_id: UserId,
            _body: &str,
        ) -> std::result::Result<IssueComment, DomainError> {
            Err(DomainError::Internal("mock".to_string()))
        }
        async fn get_comment(&self, _id: CommentId) -> std::result::Result<IssueComment, DomainError> {
            Err(DomainError::Internal("mock".to_string()))
        }
        async fn list_comments(
            &self,
            _issue_id: IssueId,
            _params: PaginationParams,
        ) -> std::result::Result<PaginatedResponse<IssueComment>, DomainError> {
            Err(DomainError::Internal("mock".to_string()))
        }
        async fn update_comment(&self, _id: CommentId, _body: &str) -> std::result::Result<IssueComment, DomainError> {
            Err(DomainError::Internal("mock".to_string()))
        }
        async fn delete_comment(&self, _id: CommentId) -> std::result::Result<(), DomainError> {
            Err(DomainError::Internal("mock".to_string()))
        }
    }

    #[test]
    fn repository_service_trait_bounds_compile() {
        let _svc: Arc<dyn super::RepositoryService> = Arc::new(MockRepoService);
    }

    #[test]
    fn issue_service_trait_bounds_compile() {
        let _svc: Arc<dyn super::IssueService> = Arc::new(MockIssueService);
    }

    #[test]
    fn comment_service_trait_bounds_compile() {
        let _svc: Arc<dyn super::CommentService> = Arc::new(MockCommentService);
    }
}
