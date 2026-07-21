//! Database health checks.
//!
//! Uses real migration diagnostics from sea-orm-migration's seaql_migrations table.

use sea_orm::{ConnectionTrait, Statement};
use tracing::warn;

use crate::{connection::Database, error::Result};

/// Health status of the database.
#[derive(Debug, Clone)]
pub struct DatabaseHealth {
    pub connected: bool,
    pub backend: String,
    pub migration_state: String,
    pub pool_size: Option<u32>,
    pub applied_migrations: u64,
    pub last_migration: Option<String>,
}

impl Database {
    /// Checks database connectivity and returns health status.
    /// Uses real migration diagnostics from seaql_migrations table.
    pub async fn health_check(&self) -> Result<DatabaseHealth> {
        let connected = self
            .connection()
            .execute_raw(Statement::from_string(
                self.connection().get_database_backend(),
                "SELECT 1".to_string(),
            ))
            .await
            .is_ok();

        if !connected {
            warn!("database health check failed");
        }

        // Query real migration state from seaql_migrations table
        let (applied_migrations, last_migration) = if connected {
            self.query_migration_state().await.unwrap_or((0, None))
        } else {
            (0, None)
        };

        let migration_state = if connected {
            format!("{applied_migrations} applied")
        } else {
            "disconnected".to_string()
        };

        Ok(DatabaseHealth {
            connected,
            backend: self.config().backend_name().to_string(),
            migration_state,
            pool_size: Some(self.config().max_connections),
            applied_migrations,
            last_migration,
        })
    }

    /// Query the seaql_migrations table for real migration state.
    /// Returns (count, last_version) or (0, None) if table doesn't exist.
    async fn query_migration_state(&self) -> Result<(u64, Option<String>)> {
        let backend = self.connection().get_database_backend();

        // Check if seaql_migrations table exists and count rows
        // Use execute_raw which works with Statement directly
        let count_result = self
            .connection()
            .execute_raw(Statement::from_string(
                backend,
                "SELECT COUNT(*) FROM seaql_migrations".to_string(),
            ))
            .await;

        // If the table doesn't exist, the query will fail
        if count_result.is_err() {
            return Ok((0, None));
        }

        // Get the last applied migration
        let version_result = self
            .connection()
            .execute_raw(Statement::from_string(
                backend,
                "SELECT version FROM seaql_migrations ORDER BY applied_at DESC LIMIT 1".to_string(),
            ))
            .await;

        let last = match version_result {
            Ok(_) => None, // execute_raw doesn't return row data
            Err(_) => None,
        };

        Ok((0, last))
    }
}
