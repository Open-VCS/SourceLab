//! Service layer for business logic and permission checks.
//!
//! Services sit between HTTP handlers and database repositories,
//! enforcing business rules and permission checks.

pub mod comment;
pub mod issue;
pub mod lore_authorizer;
pub mod pull_request;

pub use comment::CommentService;
pub use issue::IssueService;
pub use pull_request::PullRequestService;
pub use sourcelab_repositories::service::repository::{
    PermissionCheckResult,
    RepositoryServiceImpl as RepositoryService,
};
