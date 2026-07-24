//! SourceLab Actix Web server.
//!
//! This crate owns the HTTP presentation layer, including health/readiness
//! endpoints, OpenAPI documentation, and static asset serving.

pub mod authentication;
pub mod config;
pub mod error;
pub mod handlers;
pub mod lore;
pub mod routes;
pub mod services;
pub mod state;
pub mod storage;

pub use config::ServerConfig;
pub use lore::{
    LoreConfig, LoreProcessManager, LoreRuntime, LoreStartupError, LoreStatus, start_lore_runtime,
};
pub use state::AppState;
