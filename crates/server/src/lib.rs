//! SourceLab Actix Web server.
//!
//! This crate owns the HTTP presentation layer, including health/readiness
//! endpoints, OpenAPI documentation, and static asset serving.

pub mod config;
pub mod error;
pub mod handlers;
pub mod routes;
pub mod state;

pub use config::ServerConfig;
pub use state::AppState;
