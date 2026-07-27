//! SourceLab database layer.
//!
//! This crate owns SeaORM connection creation, entity definitions, persistence
//! repository implementations, transactions, and migration invocation.
//!
//! Domain code must not depend on this crate's entity types.

pub mod auth;
pub mod config;
pub mod connection;
pub mod entities;
pub mod error;
pub mod health;
pub mod mapping;
pub mod repositories;

pub use config::DatabaseConfig;
pub use connection::Database;
pub use error::{DbError, Result};
pub use repositories::{
    IssueCommentRepository, IssueRepository, LoreTokenRepository, MembershipRepository,
    OrganisationRepository, ProjectRepository, PullRequestRepository, RepositoryRepository,
    SessionRepository, UserRepository,
};
