//! Repository adapters for Issue and IssueComment entities.
//!
//! All repository operations are transactional. SeaORM types are kept internal.
//! Domain types are the only public interface.

pub mod issue_comment_repo;
pub mod issue_repo;

pub use issue_comment_repo::IssueCommentRepository;
pub use issue_repo::IssueRepository;
