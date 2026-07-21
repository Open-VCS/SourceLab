//! HTTP route handlers.
//!
//! Each handler is a thin adapter between HTTP and the service layer.
//! No business logic lives here.

pub mod health;
pub mod membership;
pub mod organisation;
pub mod project;
pub mod comment;
pub mod issue;
pub mod repository;
