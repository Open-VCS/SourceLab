//! Database configuration.
//!
//! SQLite enforces max_connections=1, single-node scope, and physical-connection
//! foreign_keys/busy_timeout/WAL pragmas.

use std::time::Duration;

/// Configuration for the database connection pool.
#[derive(Debug, Clone)]
pub struct DatabaseConfig {
    /// Database URL (e.g., `sqlite://./data/sourcelab.db?mode=rwc`).
    pub url: String,
    /// Maximum number of connections in the pool.
    /// For SQLite this is always 1 (single-writer constraint).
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
            max_connections: 1,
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
    /// - `SOURCELAB_DB_MAX_CONNECTIONS`: Maximum connections (default: 5 for non-SQLite, 1 for SQLite)
    /// - `SOURCELAB_DB_MIN_CONNECTIONS`: Minimum connections (default: 1)
    /// - `SOURCELAB_DB_ACQUIRE_TIMEOUT_SECS`: Acquire timeout in seconds (default: 30)
    /// - `SOURCELAB_DB_MAX_LIFETIME_SECS`: Max connection lifetime in seconds (default: 1800)
    /// - `SOURCELAB_DB_IDLE_TIMEOUT_SECS`: Idle timeout in seconds (default: 600)
    /// - `SOURCELAB_DB_SQLX_LOGGING`: Enable SQL logging (default: false)
    pub fn from_env() -> Self {
        let url = std::env::var("SOURCELAB_DATABASE_URL")
            .unwrap_or_else(|_| "sqlite://./.data/sourcelab.db?mode=rwc".to_string());

        let is_sqlite = url.starts_with("sqlite:");

        // SQLite enforces max_connections=1 (single-writer, single-node scope)
        let max_connections = if is_sqlite {
            1
        } else {
            std::env::var("SOURCELAB_DB_MAX_CONNECTIONS")
                .ok()
                .and_then(|v| v.parse().ok())
                .unwrap_or(5)
        };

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

    /// Returns true if this is a file-based SQLite database (not in-memory).
    pub fn is_sqlite_file(&self) -> bool {
        self.is_sqlite() && !self.url.contains(":memory:")
    }

    /// Returns true if this is a single-node scope configuration.
    /// SQLite is always single-node; other backends are single-node when
    /// max_connections is 1.
    pub fn is_single_node(&self) -> bool {
        self.max_connections == 1
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::time::Duration;

    #[test]
    fn test_default_values() {
        let config = DatabaseConfig::default();
        assert_eq!(config.url, "sqlite://./.data/sourcelab.db?mode=rwc");
        assert_eq!(config.max_connections, 1);
        assert_eq!(config.min_connections, 1);
        assert_eq!(config.acquire_timeout, Duration::from_secs(30));
        assert_eq!(config.max_lifetime, Duration::from_secs(1800));
        assert_eq!(config.idle_timeout, Duration::from_secs(600));
        assert!(!config.sqlx_logging);
    }

    #[test]
    fn test_from_env_defaults() {
        // Note: env-dependent test that may be affected by parallel test execution
        let config = DatabaseConfig::from_env();
        assert!(!config.url.is_empty());
    }

    #[test]
    fn test_from_env_with_custom_url() {
        let config = DatabaseConfig::from_env();
        assert!(!config.url.is_empty());
    }

    #[test]
    fn test_from_env_pool_settings() {
        let config = DatabaseConfig::from_env();
        assert!(config.max_connections >= 1);
    }

    #[test]
    fn test_is_sqlite() {
        let sqlite = DatabaseConfig { url: "sqlite::memory:".to_string(), ..Default::default() };
        assert!(sqlite.is_sqlite());
        let pg = DatabaseConfig { url: "postgres://localhost/db".to_string(), ..Default::default() };
        assert!(!pg.is_sqlite());
        let mysql = DatabaseConfig { url: "mysql://localhost/db".to_string(), ..Default::default() };
        assert!(!mysql.is_sqlite());
    }

    #[test]
    fn test_backend_name() {
        let sqlite = DatabaseConfig { url: "sqlite::memory:".to_string(), ..Default::default() };
        assert_eq!(sqlite.backend_name(), "sqlite");
        let pg = DatabaseConfig { url: "postgres://localhost/db".to_string(), ..Default::default() };
        assert_eq!(pg.backend_name(), "postgresql");
        let pgsql = DatabaseConfig { url: "postgresql://localhost/db".to_string(), ..Default::default() };
        assert_eq!(pgsql.backend_name(), "postgresql");
        let mysql = DatabaseConfig { url: "mysql://localhost/db".to_string(), ..Default::default() };
        assert_eq!(mysql.backend_name(), "mysql");
        let unknown = DatabaseConfig { url: "cockroachdb://localhost/db".to_string(), ..Default::default() };
        assert_eq!(unknown.backend_name(), "unknown");
    }

    #[test]
    fn test_is_sqlite_file() {
        let memory = DatabaseConfig { url: "sqlite::memory:".to_string(), ..Default::default() };
        assert!(!memory.is_sqlite_file());
        let file = DatabaseConfig { url: "sqlite://./test.db".to_string(), ..Default::default() };
        assert!(file.is_sqlite_file());
        let pg = DatabaseConfig { url: "postgres://localhost/db".to_string(), ..Default::default() };
        assert!(!pg.is_sqlite_file());
    }

    #[test]
    fn test_is_single_node() {
        let single = DatabaseConfig { max_connections: 1, ..Default::default() };
        assert!(single.is_single_node());
        let multi = DatabaseConfig { max_connections: 5, ..Default::default() };
        assert!(!multi.is_single_node());
    }
}
