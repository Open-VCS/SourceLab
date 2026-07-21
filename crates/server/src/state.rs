//! Application state shared across handlers.

use std::sync::Arc;

use sourcelab_database::Database;

/// Shared application state.
#[derive(Clone)]
pub struct AppState {
    /// Database connection.
    pub database: Arc<Database>,
    /// Server configuration.
    pub config: crate::ServerConfig,
}

impl AppState {
    /// Creates a new `AppState`.
    pub fn new(database: Database, config: crate::ServerConfig) -> Self {
        Self {
            database: Arc::new(database),
            config,
        }
    }
}
