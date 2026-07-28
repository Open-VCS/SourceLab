//! SourceLab issues crate.
//!
//! This crate owns the Issue and IssueComment types, mapping, repository
//! adapters, and service traits/implementations.

pub mod mapping;
pub mod repo;
pub mod service;
pub mod types;

pub use repo::{IssueCommentRepository, IssueRepository};
pub use service::{CommentService, IssueService};
pub use types::{Issue, IssueComment, IssueState};
pub use sourcelab_primitives::{CommentId, IssueId};
