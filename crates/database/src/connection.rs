//! Database connection management.

use sea_orm::{ConnectOptions, ConnectionTrait, DatabaseConnection};
use tracing::info;

use crate::{config::DatabaseConfig, error::Result};

/// Database connection wrapper.
#[derive(Debug)]
pub struct Database {
    connection: DatabaseConnection,
    config: DatabaseConfig,
}

impl Database {
    /// Creates a new database connection from the given configuration.
    pub async fn new(config: DatabaseConfig) -> Result<Self> {
        let mut options = ConnectOptions::new(&config.url);
        options
            .max_connections(config.max_connections)
            .min_connections(config.min_connections)
            .connect_timeout(config.acquire_timeout)
            .max_lifetime(config.max_lifetime)
            .idle_timeout(config.idle_timeout)
            .sqlx_logging(config.sqlx_logging);

        let connection = sea_orm::Database::connect(options)
            .await
            .map_err(|e| crate::error::DbError::Connection(e.to_string()))?;

        info!(
            backend = config.backend_name(),
            "database connection established"
        );

        Ok(Self { connection, config })
    }

    /// Returns a reference to the underlying SeaORM connection.
    pub fn connection(&self) -> &DatabaseConnection {
        &self.connection
    }

    /// Returns the database configuration.
    pub fn config(&self) -> &DatabaseConfig {
        &self.config
    }

    /// Returns the database backend name.
    pub fn backend_name(&self) -> &str {
        self.config.backend_name()
    }

    /// Returns true if this is a SQLite database.
    pub fn is_sqlite(&self) -> bool {
        self.config.is_sqlite()
    }

    /// Applies SQLite-specific pragmas for foreign keys, WAL, and busy timeout.
    ///
    /// This should be called after connecting to a SQLite database.
    pub async fn apply_sqlite_pragmas(&self) -> Result<()> {
        if !self.is_sqlite() {
            return Ok(());
        }

        let db = self.connection();
        let sql = [
            "PRAGMA foreign_keys = ON",
            "PRAGMA journal_mode = WAL",
            "PRAGMA busy_timeout = 5000",
        ];

        for pragma in &sql {
            db.execute_raw(sea_orm::Statement::from_string(
                sea_orm::DatabaseBackend::Sqlite,
                pragma.to_string(),
            ))
            .await
            .map_err(|e| crate::error::DbError::Connection(format!("pragma failed: {e}")))?;
        }

        info!("sqlite pragmas applied: foreign_keys=ON, journal_mode=WAL, busy_timeout=5000");
        Ok(())
    }
}
