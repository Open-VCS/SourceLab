//! Database configuration.

use std::time::Duration;

/// Configuration for the database connection pool.
#[derive(Debug, Clone)]
pub struct DatabaseConfig {
    /// Database URL (e.g., `sqlite://./data/sourcelab.db?mode=rwc`).
    pub url: String,
    /// Maximum number of connections in the pool.
    pub max_connections: u32,
    /// Minimum number of idle connections.
    pub min_connections: u32,
    /// Timeout for acquiring a connection.
    pub acquire_timeout: Duration,
    /// Maximum lifetime of a connection.
    pub max_lifetime: Duration,
    /// Idle timeout for connections.
    pub idle_timeout: Duration,
    /// Whether to enable SQL logging.
    pub sqlx_logging: bool,
}

impl Default for DatabaseConfig {
    fn default() -> Self {
        Self {
            url: "sqlite://./.data/sourcelab.db?mode=rwc".to_string(),
            max_connections: 5,
            min_connections: 1,
            acquire_timeout: Duration::from_secs(30),
            max_lifetime: Duration::from_secs(1800),
            idle_timeout: Duration::from_secs(600),
            sqlx_logging: false,
        }
    }
}

impl DatabaseConfig {
    /// Creates a new `DatabaseConfig` from environment variables.
    ///
    /// # Environment Variables
    ///
    /// - `SOURCELAB_DATABASE_URL`: Database URL (required)
    /// - `SOURCELAB_DB_MAX_CONNECTIONS`: Maximum connections (default: 5)
    /// - `SOURCELAB_DB_MIN_CONNECTIONS`: Minimum connections (default: 1)
    /// - `SOURCELAB_DB_ACQUIRE_TIMEOUT_SECS`: Acquire timeout in seconds (default: 30)
    /// - `SOURCELAB_DB_MAX_LIFETIME_SECS`: Max connection lifetime in seconds (default: 1800)
    /// - `SOURCELAB_DB_IDLE_TIMEOUT_SECS`: Idle timeout in seconds (default: 600)
    /// - `SOURCELAB_DB_SQLX_LOGGING`: Enable SQL logging (default: false)
    pub fn from_env() -> Self {
        let url = std::env::var("SOURCELAB_DATABASE_URL")
            .unwrap_or_else(|_| "sqlite://./.data/sourcelab.db?mode=rwc".to_string());

        let max_connections = std::env::var("SOURCELAB_DB_MAX_CONNECTIONS")
            .ok()
            .and_then(|v| v.parse().ok())
            .unwrap_or(5);

        let min_connections = std::env::var("SOURCELAB_DB_MIN_CONNECTIONS")
            .ok()
            .and_then(|v| v.parse().ok())
            .unwrap_or(1);

        let acquire_timeout = std::env::var("SOURCELAB_DB_ACQUIRE_TIMEOUT_SECS")
            .ok()
            .and_then(|v| v.parse().ok())
            .map(Duration::from_secs)
            .unwrap_or(Duration::from_secs(30));

        let max_lifetime = std::env::var("SOURCELAB_DB_MAX_LIFETIME_SECS")
            .ok()
            .and_then(|v| v.parse().ok())
            .map(Duration::from_secs)
            .unwrap_or(Duration::from_secs(1800));

        let idle_timeout = std::env::var("SOURCELAB_DB_IDLE_TIMEOUT_SECS")
            .ok()
            .and_then(|v| v.parse().ok())
            .map(Duration::from_secs)
            .unwrap_or(Duration::from_secs(600));

        let sqlx_logging = std::env::var("SOURCELAB_DB_SQLX_LOGGING")
            .ok()
            .map(|v| v == "true" || v == "1")
            .unwrap_or(false);

        Self {
            url,
            max_connections,
            min_connections,
            acquire_timeout,
            max_lifetime,
            idle_timeout,
            sqlx_logging,
        }
    }

    /// Returns true if this is a SQLite database.
    pub fn is_sqlite(&self) -> bool {
        self.url.starts_with("sqlite:")
    }

    /// Returns the database backend name.
    pub fn backend_name(&self) -> &str {
        if self.url.starts_with("sqlite:") {
            "sqlite"
        } else if self.url.starts_with("postgres:") || self.url.starts_with("postgresql:") {
            "postgresql"
        } else if self.url.starts_with("mysql:") {
            "mysql"
        } else {
            "unknown"
        }
    }
}
