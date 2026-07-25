//! HTTP route handlers.
//!
//! Each handler is a thin adapter between HTTP and the service layer.
//! No business logic lives here.

pub mod auth;
pub mod comment;
pub mod health;
pub mod issue;
pub mod lore;
pub mod membership;
pub mod organisation;
pub mod project;
pub mod pull_request;
pub mod collaborator;
pub mod repository;
