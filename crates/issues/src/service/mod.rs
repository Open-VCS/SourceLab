//! Service traits and implementations for issue and comment management.
//!
//! These traits define the contract between the HTTP layer and the persistence
//! layer. They must not depend on SeaORM or any persistence-specific crate.

pub mod comment;
pub mod issue;

pub use comment::CommentService;
pub use issue::IssueService;
