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

        let result = db
            .connection()
            .execute_raw(sea_orm::Statement::from_string(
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

        sourcelab_migration::run_migrations(db.connection())
            .await
            .unwrap();

        let result = db
            .connection()
            .execute_raw(sea_orm::Statement::from_string(
                sea_orm::DatabaseBackend::Sqlite,
                "SELECT name FROM sqlite_master WHERE type='table'".to_string(),
            ))
            .await;
        assert!(result.is_ok());
    }

    #[tokio::test]
    async fn test_domain_entity_roundtrips() {
        let db = create_test_db().await;
        db.apply_sqlite_pragmas().await.unwrap();
        sourcelab_migration::run_migrations(db.connection())
            .await
            .unwrap();

        let user_repo = sourcelab_database::UserRepository::new(db.connection());
        let user = user_repo
            .create("alice", "alice@example.com", "hashed_password")
            .await
            .unwrap();
        assert_eq!(user.username, "alice");
        assert_eq!(user.email, "alice@example.com");

        let found = user_repo.find_by_id(user.id).await.unwrap().unwrap();
        assert_eq!(found.username, "alice");

        let found = user_repo.find_by_username("alice").await.unwrap().unwrap();
        assert_eq!(found.id, user.id);

        let found = user_repo
            .find_by_email("alice@example.com")
            .await
            .unwrap()
            .unwrap();
        assert_eq!(found.id, user.id);

        let list = user_repo.list().await.unwrap();
        assert_eq!(list.len(), 1);

        let org_repo = sourcelab_database::OrganisationRepository::new(db.connection());
        let org = org_repo.create("acme", "Acme Corp").await.unwrap();
        assert_eq!(org.slug, "acme");
        assert_eq!(org.name, "Acme Corp");

        let project_repo = sourcelab_database::ProjectRepository::new(db.connection());
        let project = project_repo
            .create(org.id, "my-project", "My Project")
            .await
            .unwrap();
        assert_eq!(project.slug, "my-project");

        let repo_repo = sourcelab_database::RepositoryRepository::new(db.connection());
        let storage_id = sourcelab_domain::RepositoryStorageId::new();
        let repo = repo_repo
            .create(
                project.id,
                storage_id,
                "my-repo",
                sourcelab_domain::RepositoryVisibility::Private,
            )
            .await
            .unwrap();
        assert_eq!(repo.slug, "my-repo");

        let membership_repo = sourcelab_database::MembershipRepository::new(db.connection());
        let membership = membership_repo
            .create(org.id, user.id, sourcelab_domain::MembershipRole::Owner)
            .await
            .unwrap();
        assert_eq!(membership.role, sourcelab_domain::MembershipRole::Owner);

        let issue_repo = sourcelab_database::IssueRepository::new(db.connection());
        let issue = issue_repo
            .create(repo.id, user.id, "Test Issue", "Some body")
            .await
            .unwrap();
        assert_eq!(issue.title, "Test Issue");
        assert_eq!(issue.state, sourcelab_domain::IssueState::Open);

        let comment_repo = sourcelab_database::IssueCommentRepository::new(db.connection());
        let comment = comment_repo
            .create(issue.id, user.id, "A comment")
            .await
            .unwrap();
        assert_eq!(comment.body, "A comment");
    }

    #[tokio::test]
    async fn test_health_check_real_migration_state() {
        let db = create_test_db().await;
        db.apply_sqlite_pragmas().await.unwrap();
        sourcelab_migration::run_migrations(db.connection())
            .await
            .unwrap();

        let health = db.health_check().await.unwrap();
        assert!(health.connected);
        // Migration state should reflect applied migrations
        assert!(
            health.migration_state.contains("applied") || health.migration_state == "disconnected"
        );
    }

    #[tokio::test]
    async fn test_sqlite_fk_enforcement() {
        let db = create_test_db().await;
        db.apply_sqlite_pragmas().await.unwrap();
        sourcelab_migration::run_migrations(db.connection())
            .await
            .unwrap();

        let result = db
            .connection()
            .execute_raw(sea_orm::Statement::from_string(
                sea_orm::DatabaseBackend::Sqlite,
                "INSERT INTO memberships (id, organisation_id, user_id, role, created_at) VALUES ('fake-id', 'fake-org', 'fake-user', 'owner', '2026-01-01T00:00:00Z')".to_string(),
            ))
            .await;
        assert!(result.is_err(), "FK violation should fail");
    }
}
