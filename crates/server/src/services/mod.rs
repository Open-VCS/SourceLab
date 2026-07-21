//! Service layer for business logic and permission checks.
//!
//! Services sit between HTTP handlers and database repositories,
//! enforcing business rules and permission checks.

pub mod membership;
pub mod organisation;
pub mod project;
pub mod comment;
pub mod issue;
pub mod repository;

pub use membership::MembershipService;
pub use organisation::OrganisationService;
pub use project::ProjectService;
pub use comment::CommentService;
pub use issue::IssueService;
pub use repository::RepositoryService;
