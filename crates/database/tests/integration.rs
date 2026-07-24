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
                "owner",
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

        // Verify new Lore identity fields on created repository.
        assert_eq!(
            repo.lore_repository_id, None,
            "new repository should have no lore ID"
        );
        assert!(
            repo.lore_remote_name.contains('/'),
            "remote name must be owner/slug format"
        );
        assert_eq!(
            repo.lore_remote_name,
            format!("owner/{}", "my-repo")
        );
        assert_eq!(
            repo.provisioning_state,
            sourcelab_domain::RepositoryProvisioningState::Provisioning
        );

        // Reload by ID preserves fields.
        let found = repo_repo.find_by_id(repo.id).await.unwrap().unwrap();
        assert_eq!(found.lore_repository_id, None);
        assert_eq!(found.lore_remote_name, repo.lore_remote_name);
        assert_eq!(found.provisioning_state, repo.provisioning_state);

        // Reload by remote name.
        let found = repo_repo
            .find_by_lore_remote_name(&repo.lore_remote_name)
            .await
            .unwrap()
            .unwrap();
        assert_eq!(found.id, repo.id);
    }

    #[tokio::test]
    async fn test_provisioning_state_transition() {
        let db = create_test_db().await;
        db.apply_sqlite_pragmas().await.unwrap();
        sourcelab_migration::run_migrations(db.connection())
            .await
            .unwrap();

        // Setup: create org, project, repository.
        let org_repo = sourcelab_database::OrganisationRepository::new(db.connection());
        let org = org_repo.create("acme", "Acme Corp").await.unwrap();
        let project_repo = sourcelab_database::ProjectRepository::new(db.connection());
        let project = project_repo.create(org.id, "proj", "Proj").await.unwrap();
        let repo_repo = sourcelab_database::RepositoryRepository::new(db.connection());
        let storage_id = sourcelab_domain::RepositoryStorageId::new();
        let repo = repo_repo
            .create(
                project.id,
                storage_id,
                "owner",
                "repo",
                sourcelab_domain::RepositoryVisibility::Private,
            )
            .await
            .unwrap();

        // Initial state is provisioning.
        assert_eq!(
            repo.provisioning_state,
            sourcelab_domain::RepositoryProvisioningState::Provisioning
        );

        // Legal transition: provisioning → active.
        let repo = repo_repo
            .transition_provisioning_state(
                repo.id,
                sourcelab_domain::RepositoryProvisioningState::Provisioning,
                sourcelab_domain::RepositoryProvisioningState::Active,
            )
            .await
            .unwrap();
        assert_eq!(
            repo.provisioning_state,
            sourcelab_domain::RepositoryProvisioningState::Active
        );

        // Legal transition: active → deleting.
        let repo = repo_repo
            .transition_provisioning_state(
                repo.id,
                sourcelab_domain::RepositoryProvisioningState::Active,
                sourcelab_domain::RepositoryProvisioningState::Deleting,
            )
            .await
            .unwrap();
        assert_eq!(
            repo.provisioning_state,
            sourcelab_domain::RepositoryProvisioningState::Deleting
        );

        // Illegal transition: deleting → active should fail.
        let result = repo_repo
            .transition_provisioning_state(
                repo.id,
                sourcelab_domain::RepositoryProvisioningState::Deleting,
                sourcelab_domain::RepositoryProvisioningState::Active,
            )
            .await;
        assert!(result.is_err(), "illegal transition should fail");

        // Legal transition: deleting → failed (cleanup after error).
        let repo = repo_repo
            .transition_provisioning_state(
                repo.id,
                sourcelab_domain::RepositoryProvisioningState::Deleting,
                sourcelab_domain::RepositoryProvisioningState::Failed,
            )
            .await
            .unwrap();
        assert_eq!(
            repo.provisioning_state,
            sourcelab_domain::RepositoryProvisioningState::Failed
        );

        // Legal transition: failed → provisioning (retry).
        let repo = repo_repo
            .transition_provisioning_state(
                repo.id,
                sourcelab_domain::RepositoryProvisioningState::Failed,
                sourcelab_domain::RepositoryProvisioningState::Provisioning,
            )
            .await
            .unwrap();
        assert_eq!(
            repo.provisioning_state,
            sourcelab_domain::RepositoryProvisioningState::Provisioning
        );
    }

    #[tokio::test]
    async fn test_set_lore_repository_id() {
        let db = create_test_db().await;
        db.apply_sqlite_pragmas().await.unwrap();
        sourcelab_migration::run_migrations(db.connection())
            .await
            .unwrap();

        let org_repo = sourcelab_database::OrganisationRepository::new(db.connection());
        let org = org_repo.create("acme", "Acme Corp").await.unwrap();
        let project_repo = sourcelab_database::ProjectRepository::new(db.connection());
        let project = project_repo.create(org.id, "proj", "Proj").await.unwrap();
        let repo_repo = sourcelab_database::RepositoryRepository::new(db.connection());
        let storage_id = sourcelab_domain::RepositoryStorageId::new();
        let repo = repo_repo
            .create(
                project.id,
                storage_id,
                "owner",
                "repo",
                sourcelab_domain::RepositoryVisibility::Private,
            )
            .await
            .unwrap();

        // Initially no lore ID.
        assert!(repo.lore_repository_id.is_none());
        assert_eq!(
            repo.provisioning_state,
            sourcelab_domain::RepositoryProvisioningState::Provisioning
        );

        // Set lore ID (provisioning → active).
        let lore_id = sourcelab_domain::LoreRepositoryId::new("opaque-lore-123".to_string());
        let repo = repo_repo
            .set_lore_repository_id(repo.id, lore_id.clone())
            .await
            .unwrap();
        assert_eq!(repo.lore_repository_id, Some(lore_id));
        assert_eq!(
            repo.provisioning_state,
            sourcelab_domain::RepositoryProvisioningState::Active
        );

        // Reload by ID: lore ID is preserved.
        let found = repo_repo.find_by_id(repo.id).await.unwrap().unwrap();
        assert_eq!(
            found.lore_repository_id,
            Some(sourcelab_domain::LoreRepositoryId::new(
                "opaque-lore-123".to_string()
            ))
        );
        assert_eq!(
            found.provisioning_state,
            sourcelab_domain::RepositoryProvisioningState::Active
        );
    }

    #[tokio::test]
    async fn test_lore_remote_name_uniqueness() {
        let db = create_test_db().await;
        db.apply_sqlite_pragmas().await.unwrap();
        sourcelab_migration::run_migrations(db.connection())
            .await
            .unwrap();

        let org_repo = sourcelab_database::OrganisationRepository::new(db.connection());
        let org = org_repo.create("acme", "Acme Corp").await.unwrap();
        let project_repo = sourcelab_database::ProjectRepository::new(db.connection());
        let project = project_repo.create(org.id, "proj", "Proj").await.unwrap();

        let repo_repo = sourcelab_database::RepositoryRepository::new(db.connection());
        let sid1 = sourcelab_domain::RepositoryStorageId::new();
        let repo1 = repo_repo
            .create(
                project.id,
                sid1,
                "owner",
                "repo1",
                sourcelab_domain::RepositoryVisibility::Private,
            )
            .await
            .unwrap();

        let sid2 = sourcelab_domain::RepositoryStorageId::new();
        let repo2 = repo_repo
            .create(
                project.id,
                sid2,
                "owner",
                "repo2",
                sourcelab_domain::RepositoryVisibility::Private,
            )
            .await
            .unwrap();

        // Different slugs produce different remote names.
        assert_ne!(repo1.lore_remote_name, repo2.lore_remote_name);
        assert!(repo1.lore_remote_name.contains('/'));
        assert!(repo2.lore_remote_name.contains('/'));

        // Each is unique and findable.
        let found1 = repo_repo
            .find_by_lore_remote_name(&repo1.lore_remote_name)
            .await
            .unwrap()
            .unwrap();
        assert_eq!(found1.id, repo1.id);

        let found2 = repo_repo
            .find_by_lore_remote_name(&repo2.lore_remote_name)
            .await
            .unwrap()
            .unwrap();
        assert_eq!(found2.id, repo2.id);

        // Non-existent name returns None.
        let not_found = repo_repo
            .find_by_lore_remote_name("nonexistent/nonexistent")
            .await
            .unwrap();
        assert!(not_found.is_none());
    }
    #[tokio::test]
    async fn test_legacy_row_metadata_only() {
        let db = create_test_db().await;
        db.apply_sqlite_pragmas().await.unwrap();
        sourcelab_migration::run_migrations(db.connection())
            .await
            .unwrap();

        // Create org + project so the FK constraint is satisfied.
        let org_repo = sourcelab_database::OrganisationRepository::new(db.connection());
        let org = org_repo.create("legacy-org", "Legacy Org").await.unwrap();
        let project_repo = sourcelab_database::ProjectRepository::new(db.connection());
        let project = project_repo
            .create(org.id, "legacy-proj", "Legacy Proj")
            .await
            .unwrap();

        // Simulate a legacy row by inserting directly.
        db.connection()
            .execute_raw(sea_orm::Statement::from_string(
                sea_orm::DatabaseBackend::Sqlite,
                format!(
                    "INSERT INTO repositories (id, project_id, storage_id, slug, visibility, lore_repository_id, lore_remote_name, provisioning_state, created_at) VALUES ('00000000-0000-0000-0000-000000000001', '{}', '00000000-0000-0000-0000-000000000098', 'legacy', 'private', NULL, 'sl-00000000-0000-0000-0000-000000000098', 'failed', '2026-01-01T00:00:00Z')",
                    project.id.as_uuid()
                ),
            ))
            .await
            .unwrap();

        let repo_repo = sourcelab_database::RepositoryRepository::new(db.connection());
        let found = repo_repo
            .find_by_lore_remote_name("sl-00000000-0000-0000-0000-000000000098")
            .await
            .unwrap()
            .unwrap();
        assert!(found.lore_repository_id.is_none());
        assert_eq!(
            found.provisioning_state,
            sourcelab_domain::RepositoryProvisioningState::Failed
        );
        assert_eq!(
            found.lore_remote_name,
            "sl-00000000-0000-0000-0000-000000000098"
        );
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

    #[tokio::test]
    async fn test_stale_provisioning_transition() {
        let db = create_test_db().await;
        db.apply_sqlite_pragmas().await.unwrap();
        sourcelab_migration::run_migrations(db.connection())
            .await
            .unwrap();

        // Setup.
        let org_repo = sourcelab_database::OrganisationRepository::new(db.connection());
        let org = org_repo.create("acme", "Acme Corp").await.unwrap();
        let project_repo = sourcelab_database::ProjectRepository::new(db.connection());
        let project = project_repo.create(org.id, "proj", "Proj").await.unwrap();
        let repo_repo = sourcelab_database::RepositoryRepository::new(db.connection());
        let storage_id = sourcelab_domain::RepositoryStorageId::new();
        let repo = repo_repo
            .create(
                project.id,
                storage_id,
                "owner",
                "repo",
                sourcelab_domain::RepositoryVisibility::Private,
            )
            .await
            .unwrap();

        // Transition provisioning → active.
        let repo = repo_repo
            .transition_provisioning_state(
                repo.id,
                sourcelab_domain::RepositoryProvisioningState::Provisioning,
                sourcelab_domain::RepositoryProvisioningState::Active,
            )
            .await
            .unwrap();
        assert_eq!(
            repo.provisioning_state,
            sourcelab_domain::RepositoryProvisioningState::Active
        );

        // Stale transition: try provisioning → active again (repo is now active).
        let result = repo_repo
            .transition_provisioning_state(
                repo.id,
                sourcelab_domain::RepositoryProvisioningState::Provisioning,
                sourcelab_domain::RepositoryProvisioningState::Active,
            )
            .await;
        assert!(result.is_err(), "stale transition should fail");
        // Verify it is a Conflict error (not NotFound or illegal transition).
        let err_msg = result.unwrap_err().to_string();
        assert!(
            err_msg.contains("stale transition") || err_msg.contains("conflict"),
            "expected conflict error, got: {err_msg}"
        );

        // The repo still exists and is active.
        let found = repo_repo.find_by_id(repo.id).await.unwrap().unwrap();
        assert_eq!(
            found.provisioning_state,
            sourcelab_domain::RepositoryProvisioningState::Active
        );
    }

    #[tokio::test]
    async fn test_stale_set_lore_repository_id() {
        let db = create_test_db().await;
        db.apply_sqlite_pragmas().await.unwrap();
        sourcelab_migration::run_migrations(db.connection())
            .await
            .unwrap();

        // Setup.
        let org_repo = sourcelab_database::OrganisationRepository::new(db.connection());
        let org = org_repo.create("acme", "Acme Corp").await.unwrap();
        let project_repo = sourcelab_database::ProjectRepository::new(db.connection());
        let project = project_repo.create(org.id, "proj", "Proj").await.unwrap();
        let repo_repo = sourcelab_database::RepositoryRepository::new(db.connection());
        let storage_id = sourcelab_domain::RepositoryStorageId::new();
        let repo = repo_repo
            .create(
                project.id,
                storage_id,
                "owner",
                "repo",
                sourcelab_domain::RepositoryVisibility::Private,
            )
            .await
            .unwrap();

        // Set lore ID once (provisioning → active).
        let lore_id = sourcelab_domain::LoreRepositoryId::new("first-id".to_string());
        let _repo = repo_repo
            .set_lore_repository_id(repo.id, lore_id)
            .await
            .unwrap();

        // Try to set lore ID again (repo is now active, not provisioning).
        let lore_id2 = sourcelab_domain::LoreRepositoryId::new("second-id".to_string());
        let result = repo_repo.set_lore_repository_id(repo.id, lore_id2).await;
        assert!(
            result.is_err(),
            "setting lore id from active state should fail"
        );
        let err_msg = result.unwrap_err().to_string();
        assert!(
            err_msg.contains("cannot set lore id"),
            "expected invalid-state error, got: {err_msg}"
        );

        // The original lore ID is preserved.
        let found = repo_repo.find_by_id(repo.id).await.unwrap().unwrap();
        assert_eq!(
            found.lore_repository_id,
            Some(sourcelab_domain::LoreRepositoryId::new(
                "first-id".to_string()
            ))
        );
        assert_eq!(
            found.provisioning_state,
            sourcelab_domain::RepositoryProvisioningState::Active
        );
    }

    #[tokio::test]
    async fn test_opaque_lore_id_roundtrip() {
        let db = create_test_db().await;
        db.apply_sqlite_pragmas().await.unwrap();
        sourcelab_migration::run_migrations(db.connection())
            .await
            .unwrap();

        // Setup.
        let org_repo = sourcelab_database::OrganisationRepository::new(db.connection());
        let org = org_repo.create("acme", "Acme Corp").await.unwrap();
        let project_repo = sourcelab_database::ProjectRepository::new(db.connection());
        let project = project_repo.create(org.id, "proj", "Proj").await.unwrap();
        let repo_repo = sourcelab_database::RepositoryRepository::new(db.connection());
        let storage_id = sourcelab_domain::RepositoryStorageId::new();
        let repo = repo_repo
            .create(
                project.id,
                storage_id,
                "owner",
                "repo",
                sourcelab_domain::RepositoryVisibility::Private,
            )
            .await
            .unwrap();

        // Verify initial fields.
        assert!(repo.lore_repository_id.is_none());
        assert!(
            repo.lore_remote_name.contains('/'),
            "remote name must be owner/slug format"
        );
        assert_eq!(
            repo.lore_remote_name,
            format!("owner/{}", "repo")
        );

        // Set opaque lore ID.
        let opaque_id = "repo-abc-123-def-456";
        let lore_id = sourcelab_domain::LoreRepositoryId::new(opaque_id.to_string());
        let repo = repo_repo
            .set_lore_repository_id(repo.id, lore_id.clone())
            .await
            .unwrap();

        // Verify opaque ID is stored.
        assert_eq!(repo.lore_repository_id, Some(lore_id.clone()));
        assert_eq!(
            repo.lore_repository_id.as_ref().unwrap().as_str(),
            opaque_id
        );

        // Reload and verify persistence.
        let found = repo_repo.find_by_id(repo.id).await.unwrap().unwrap();
        assert_eq!(
            found.lore_repository_id,
            Some(sourcelab_domain::LoreRepositoryId::new(
                opaque_id.to_string()
            ))
        );
        // Remote name is immutable.
        assert_eq!(found.lore_remote_name, repo.lore_remote_name);
    }
}
