//! Authentication module for SourceLab.
//!
//! Provides Argon2id password hashing, session management,
//! cookie handling, and CSRF protection.

pub mod cookie;
pub mod csrf;
pub mod error;
pub mod identity;
pub mod password;
pub mod session;

pub use error::{AuthError, Result};
