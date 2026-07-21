//! SourceLab domain types and traits.
//!
//! This crate contains the core domain model, error types, and repository traits.
//! It must not depend on SeaORM, actix-web, or any persistence-specific crate.

pub mod error;
pub mod health;

pub use error::{DomainError, Result};
