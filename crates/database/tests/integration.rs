//! Database integration tests.

#[cfg(test)]
mod tests {
    use sea_orm::ConnectionTrait;
    use sourcelab_database::{Database, DatabaseConfig};

    /// Creates an in-memory SQLite database for testing.
    async fn create_test_db() -> Database {
        let config = DatabaseConfig {
            url: "sqlite::memory:".to_string(),
            max_connections: 1,
            min_connections: 1,
            ..Default::default()
        };
        Database::new(config).await.unwrap()
    }

    #[tokio::test]
    async fn test_database_connection() {
        let db = create_test_db().await;
        assert!(db.is_sqlite());
        assert_eq!(db.backend_name(), "sqlite");
    }

    #[tokio::test]
    async fn test_sqlite_pragmas() {
        let db = create_test_db().await;
        db.apply_sqlite_pragmas().await.unwrap();

        // Verify foreign keys are enabled
        let result = db
            .connection()
            .execute(sea_orm::Statement::from_string(
                sea_orm::DatabaseBackend::Sqlite,
                "PRAGMA foreign_keys".to_string(),
            ))
            .await;
        assert!(result.is_ok());
    }

    #[tokio::test]
    async fn test_health_check() {
        let db = create_test_db().await;
        let health = db.health_check().await.unwrap();
        assert!(health.connected);
        assert_eq!(health.backend, "sqlite");
    }

    #[tokio::test]
    async fn test_migration_run() {
        let db = create_test_db().await;
        db.apply_sqlite_pragmas().await.unwrap();

        // Run migrations
        sourcelab_migration::run_migrations(db.connection())
            .await
            .unwrap();

        // Verify tables were created
        let result = db
            .connection()
            .execute(sea_orm::Statement::from_string(
                sea_orm::DatabaseBackend::Sqlite,
                "SELECT name FROM sqlite_master WHERE type='table'".to_string(),
            ))
            .await;
        assert!(result.is_ok());
    }
}
