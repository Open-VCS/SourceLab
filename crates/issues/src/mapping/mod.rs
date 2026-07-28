//! Mapping between domain Issue/Comment types and SeaORM entities.
//!
//! All conversions are explicit and bidirectional. SeaORM types never leak
//! outside this module's public interface.

pub mod issue;
pub mod issue_comment;
