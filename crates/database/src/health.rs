//! Database health checks.

use sea_orm::{ConnectionTrait, Statement};
use tracing::warn;

use crate::{config::DatabaseConfig, connection::Database, error::Result};

/// Health status of the database.
#[derive(Debug, Clone)]
pub struct DatabaseHealth {
    pub connected: bool,
    pub backend: String,
    pub migration_state: String,
    pub pool_size: Option<u32>,
}

impl Database {
    /// Checks database connectivity and returns health status.
    pub async fn health_check(&self) -> Result<DatabaseHealth> {
        let connected = self
            .connection()
            .execute(Statement::from_string(
                self.connection()
                    .get_database_backend(),
                "SELECT 1".to_string(),
            ))
            .await
            .is_ok();

        if !connected {
            warn!("database health check failed");
        }

        Ok(DatabaseHealth {
            connected,
            backend: self.config().backend_name().to_string(),
            migration_state: "applied".to_string(),
            pool_size: Some(self.config().max_connections),
        })
    }
}
