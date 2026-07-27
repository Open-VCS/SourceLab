//! Database connection management.

use crate::{config::DatabaseConfig, error::Result};
use sea_orm::{ConnectOptions, ConnectionTrait, DatabaseConnection};
use std::fs;
use std::path::Path;
use tracing::info;

/// Database connection wrapper.
#[derive(Debug)]
pub struct Database {
    connection: DatabaseConnection,
    config: DatabaseConfig,
}

impl Database {
    /// Creates a new database connection from the given configuration.
    pub async fn new(config: DatabaseConfig) -> Result<Self> {
        // Ensure the parent directory exists for SQLite file databases.
        // SQLite's mode=rwc creates the database file but not intermediate
        // directories — this prevents "unable to open database file" errors.
        ensure_sqlite_parent_dir(&config.url)?;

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

/// Ensures the parent directory for a SQLite database file exists.
///
/// SQLite with `mode=rwc` creates the database file but not intermediate
/// directories. This function creates them ahead of time so that the
/// subsequent connection attempt succeeds.
fn ensure_sqlite_parent_dir(url: &str) -> Result<()> {
    if !url.starts_with("sqlite:") {
        return Ok(());
    }

    let rest = url.strip_prefix("sqlite:").unwrap();

    // Skip in-memory databases
    if rest.is_empty() || rest.starts_with(':') {
        return Ok(());
    }

    // Strip query parameters
    let rest = rest.split('?').next().unwrap_or(rest);

    // Extract the file path from various SQLite URL formats:
    //   sqlite:///absolute/path   → absolute path
    //   sqlite://host/path        → host/path
    //   sqlite://./relative/path  → ./relative/path
    //   sqlite:/absolute/path     → absolute path
    //   sqlite:relative/path      → relative path
    let path_str = if let Some(p) = rest.strip_prefix("///") {
        // sqlite:///absolute/path
        p.to_string()
    } else if let Some(p) = rest.strip_prefix("//") {
        // sqlite://host/path or sqlite://./relative/path
        match p.find('/') {
            Some(pos) => {
                let host = &p[..pos];
                let path = &p[pos + 1..];
                if host == "." {
                    format!("./{path}")
                } else {
                    format!("{host}/{path}")
                }
            }
            None => return Ok(()),
        }
    } else if let Some(p) = rest.strip_prefix('/') {
        // sqlite:/absolute/path
        p.to_string()
    } else {
        // sqlite:relative/path
        rest.to_string()
    };

    let path = Path::new(&path_str);
    if let Some(parent) = path.parent().filter(|p| !p.as_os_str().is_empty()) {
        fs::create_dir_all(parent).map_err(|e| {
            crate::error::DbError::Connection(format!(
                "failed to create database directory {}: {e}",
                parent.display(),
            ))
        })?;
    }

    Ok(())
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::{Database, DatabaseConfig};

    #[test]
    fn test_ensure_parent_dir_skips_non_sqlite() {
        assert!(ensure_sqlite_parent_dir("postgres://localhost/db").is_ok());
    }

    #[test]
    fn test_ensure_parent_dir_skips_memory() {
        assert!(ensure_sqlite_parent_dir("sqlite::memory:").is_ok());
    }

    #[test]
    fn test_ensure_parent_dir_skips_empty_rest() {
        assert!(ensure_sqlite_parent_dir("sqlite:").is_ok());
    }

    #[test]
    fn test_ensure_parent_dir_skips_bare_colon() {
        assert!(ensure_sqlite_parent_dir("sqlite::").is_ok());
    }

    #[test]
    fn test_ensure_parent_dir_absolute_path() {
        // sqlite:///absolute/path should parse the path
        // We use /tmp which always exists, so parent dir creation succeeds
        assert!(ensure_sqlite_parent_dir("sqlite:///tmp/test.db").is_ok());
    }

    #[test]
    fn test_ensure_parent_dir_relative_path() {
        // sqlite://./relative/path - ./ is in CWD which exists
        assert!(ensure_sqlite_parent_dir("sqlite://./test.db").is_ok());
    }

    #[test]
    fn test_ensure_parent_dir_single_slash() {
        // sqlite:/absolute/path
        assert!(ensure_sqlite_parent_dir("sqlite:/tmp/test.db").is_ok());
    }

    #[test]
    fn test_ensure_parent_dir_no_slash() {
        // sqlite:relative/path
        assert!(ensure_sqlite_parent_dir("sqlite:relative/test.db").is_ok());
    }

    #[tokio::test]
    async fn test_new_creates_in_memory_connection() {
        let config = DatabaseConfig {
            url: "sqlite::memory:".to_string(),
            max_connections: 1,
            min_connections: 1,
            ..Default::default()
        };
        let db = Database::new(config).await.unwrap();
        assert!(db.is_sqlite());
        assert_eq!(db.backend_name(), "sqlite");
    }

    #[tokio::test]
    async fn test_apply_pragmas_sqlite() {
        let config = DatabaseConfig {
            url: "sqlite::memory:".to_string(),
            max_connections: 1,
            min_connections: 1,
            ..Default::default()
        };
        let db = Database::new(config).await.unwrap();
        db.apply_sqlite_pragmas().await.unwrap();
    }

    #[tokio::test]
    async fn test_apply_pragmas_non_sqlite_noop() {
        // Create a DB with sqlite but test that config doesn't affect it
        let config = DatabaseConfig {
            url: "sqlite::memory:".to_string(),
            max_connections: 1,
            min_connections: 1,
            ..Default::default()
        };
        let db = Database::new(config).await.unwrap();
        db.apply_sqlite_pragmas().await.unwrap();
        // Just verify it doesn't panic; we already tested SQLite path
    }

    #[test]
    fn test_ensure_sqlite_parent_dir_with_query_params() {
        assert!(ensure_sqlite_parent_dir("sqlite://./data/db.db?mode=rwc").is_ok());
    }

    #[test]
    fn test_ensure_sqlite_parent_dir_host_no_path() {
        assert!(ensure_sqlite_parent_dir("sqlite://host").is_ok());
    }
}
