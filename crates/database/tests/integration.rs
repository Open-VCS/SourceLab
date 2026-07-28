//! Database integration tests.

#[cfg(test)]
mod tests {
    use sea_orm::ConnectionTrait;
    use sourcelab_database::{Database, DatabaseConfig};
    use sourcelab_domain::{
        CollaboratorRole, MembershipRole, RepositoryProvisioningState, RepositoryVisibility, UserId,
    };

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

    /// Helper: create a user + org + project + repository, returning key IDs.
    async fn seed_repo(db: &Database) -> (UserId, sourcelab_domain::RepositoryId) {
        let user_repo = sourcelab_database::UserRepository::new(db.connection());
        let owner = user_repo
            .create("repo_owner", "owner@test.com", "hash")
            .await
            .unwrap();
        let org_repo = sourcelab_database::OrganisationRepository::new(db.connection());
        let org = org_repo.create("test-org", "Test Org").await.unwrap();
        let project_repo = sourcelab_database::ProjectRepository::new(db.connection());
        let project = project_repo.create(org.id, "proj", "Proj").await.unwrap();
        let repo_repo = sourcelab_database::RepositoryRepository::new(db.connection());
        let storage_id = sourcelab_domain::RepositoryStorageId::new();
        let repo = repo_repo
            .create(
                project.id,
                storage_id,
                owner.id,
                "owner",
                "test-repo",
                RepositoryVisibility::Private,
            )
            .await
            .unwrap();
        (owner.id, repo.id)
    }

    /// Helper: create a user with a unique email for collaborator tests.
    async fn seed_collaborator_user(db: &Database) -> UserId {
        use std::sync::atomic::{AtomicU64, Ordering};
        static COUNTER: AtomicU64 = AtomicU64::new(1);
        let n = COUNTER.fetch_add(1, Ordering::Relaxed);
        let user_repo = sourcelab_database::UserRepository::new(db.connection());
        let user = user_repo
            .create(
                &format!("collab_user_{n}"),
                &format!("collab{n}@test.com"),
                "hash",
            )
            .await
            .unwrap();
        user.id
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
                UserId::new(),
                "owner",
                "my-repo",
                RepositoryVisibility::Private,
            )
            .await
            .unwrap();
        assert_eq!(repo.slug, "my-repo");

        let membership_repo = sourcelab_database::MembershipRepository::new(db.connection());
        let membership = membership_repo
            .create(org.id, user.id, MembershipRole::Owner)
            .await
            .unwrap();
        assert_eq!(membership.role, MembershipRole::Owner);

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
        assert_eq!(repo.lore_remote_name, format!("owner/{}", "my-repo"));
        assert_eq!(
            repo.provisioning_state,
            RepositoryProvisioningState::Provisioning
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
                UserId::new(),
                "owner",
                "repo",
                RepositoryVisibility::Private,
            )
            .await
            .unwrap();

        assert_eq!(
            repo.provisioning_state,
            RepositoryProvisioningState::Provisioning
        );

        let repo = repo_repo
            .transition_provisioning_state(
                repo.id,
                RepositoryProvisioningState::Provisioning,
                RepositoryProvisioningState::Active,
            )
            .await
            .unwrap();
        assert_eq!(repo.provisioning_state, RepositoryProvisioningState::Active);

        let repo = repo_repo
            .transition_provisioning_state(
                repo.id,
                RepositoryProvisioningState::Active,
                RepositoryProvisioningState::Deleting,
            )
            .await
            .unwrap();
        assert_eq!(
            repo.provisioning_state,
            RepositoryProvisioningState::Deleting
        );

        let result = repo_repo
            .transition_provisioning_state(
                repo.id,
                RepositoryProvisioningState::Deleting,
                RepositoryProvisioningState::Active,
            )
            .await;
        assert!(result.is_err(), "illegal transition should fail");

        let repo = repo_repo
            .transition_provisioning_state(
                repo.id,
                RepositoryProvisioningState::Deleting,
                RepositoryProvisioningState::Failed,
            )
            .await
            .unwrap();
        assert_eq!(repo.provisioning_state, RepositoryProvisioningState::Failed);

        let repo = repo_repo
            .transition_provisioning_state(
                repo.id,
                RepositoryProvisioningState::Failed,
                RepositoryProvisioningState::Provisioning,
            )
            .await
            .unwrap();
        assert_eq!(
            repo.provisioning_state,
            RepositoryProvisioningState::Provisioning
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
                UserId::new(),
                "owner",
                "repo",
                RepositoryVisibility::Private,
            )
            .await
            .unwrap();

        assert!(repo.lore_repository_id.is_none());
        assert_eq!(
            repo.provisioning_state,
            RepositoryProvisioningState::Provisioning
        );

        let lore_id = sourcelab_domain::LoreRepositoryId::new("opaque-lore-123".to_string());
        let repo = repo_repo
            .set_lore_repository_id(repo.id, lore_id.clone())
            .await
            .unwrap();
        assert_eq!(repo.lore_repository_id, Some(lore_id));
        assert_eq!(repo.provisioning_state, RepositoryProvisioningState::Active);

        let found = repo_repo.find_by_id(repo.id).await.unwrap().unwrap();
        assert_eq!(
            found.lore_repository_id,
            Some(sourcelab_domain::LoreRepositoryId::new(
                "opaque-lore-123".to_string()
            ))
        );
        assert_eq!(
            found.provisioning_state,
            RepositoryProvisioningState::Active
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
                UserId::new(),
                "owner",
                "repo1",
                RepositoryVisibility::Private,
            )
            .await
            .unwrap();

        let sid2 = sourcelab_domain::RepositoryStorageId::new();
        let repo2 = repo_repo
            .create(
                project.id,
                sid2,
                UserId::new(),
                "owner",
                "repo2",
                RepositoryVisibility::Private,
            )
            .await
            .unwrap();

        assert_ne!(repo1.lore_remote_name, repo2.lore_remote_name);
        assert!(repo1.lore_remote_name.contains('/'));
        assert!(repo2.lore_remote_name.contains('/'));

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

        let user_repo = sourcelab_database::UserRepository::new(db.connection());
        let user = user_repo
            .create("legacy_user", "legacy@test.com", "hash")
            .await
            .unwrap();
        let org_repo = sourcelab_database::OrganisationRepository::new(db.connection());
        let org = org_repo.create("legacy-org", "Legacy Org").await.unwrap();
        let project_repo = sourcelab_database::ProjectRepository::new(db.connection());
        let project = project_repo
            .create(org.id, "legacy-proj", "Legacy Proj")
            .await
            .unwrap();

        db.connection()
            .execute_raw(sea_orm::Statement::from_string(
                sea_orm::DatabaseBackend::Sqlite,
                format!("INSERT INTO repositories (id, project_id, storage_id, owner_id, slug, visibility, lore_repository_id, lore_remote_name, provisioning_state, created_at) VALUES ('00000000-0000-0000-0000-000000000001', '{}', '00000000-0000-0000-0000-000000000098', '{}', 'legacy', 'private', NULL, 'sl-00000000-0000-0000-0000-000000000098', 'failed', '2026-01-01T00:00:00Z')",
                    project.id.as_uuid(),
                    user.id.as_uuid()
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
            RepositoryProvisioningState::Failed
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
                UserId::new(),
                "owner",
                "repo",
                RepositoryVisibility::Private,
            )
            .await
            .unwrap();

        let repo = repo_repo
            .transition_provisioning_state(
                repo.id,
                RepositoryProvisioningState::Provisioning,
                RepositoryProvisioningState::Active,
            )
            .await
            .unwrap();
        assert_eq!(repo.provisioning_state, RepositoryProvisioningState::Active);

        let result = repo_repo
            .transition_provisioning_state(
                repo.id,
                RepositoryProvisioningState::Provisioning,
                RepositoryProvisioningState::Active,
            )
            .await;
        assert!(result.is_err(), "stale transition should fail");
        let err_msg = result.unwrap_err().to_string();
        assert!(
            err_msg.contains("stale transition") || err_msg.contains("conflict"),
            "expected conflict error, got: {err_msg}"
        );

        let found = repo_repo.find_by_id(repo.id).await.unwrap().unwrap();
        assert_eq!(
            found.provisioning_state,
            RepositoryProvisioningState::Active
        );
    }

    #[tokio::test]
    async fn test_stale_set_lore_repository_id() {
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
                UserId::new(),
                "owner",
                "repo",
                RepositoryVisibility::Private,
            )
            .await
            .unwrap();

        let lore_id = sourcelab_domain::LoreRepositoryId::new("first-id".to_string());
        let _repo = repo_repo
            .set_lore_repository_id(repo.id, lore_id)
            .await
            .unwrap();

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

        let found = repo_repo.find_by_id(repo.id).await.unwrap().unwrap();
        assert_eq!(
            found.lore_repository_id,
            Some(sourcelab_domain::LoreRepositoryId::new(
                "first-id".to_string()
            ))
        );
        assert_eq!(
            found.provisioning_state,
            RepositoryProvisioningState::Active
        );
    }

    #[tokio::test]
    async fn test_opaque_lore_id_roundtrip() {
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
                UserId::new(),
                "owner",
                "repo",
                RepositoryVisibility::Private,
            )
            .await
            .unwrap();

        assert!(repo.lore_repository_id.is_none());
        assert!(
            repo.lore_remote_name.contains('/'),
            "remote name must be owner/slug format"
        );
        assert_eq!(repo.lore_remote_name, format!("owner/{}", "repo"));

        let opaque_id = "repo-abc-123-def-456";
        let lore_id = sourcelab_domain::LoreRepositoryId::new(opaque_id.to_string());
        let repo = repo_repo
            .set_lore_repository_id(repo.id, lore_id.clone())
            .await
            .unwrap();

        assert_eq!(repo.lore_repository_id, Some(lore_id.clone()));
        assert_eq!(
            repo.lore_repository_id.as_ref().unwrap().as_str(),
            opaque_id
        );

        let found = repo_repo.find_by_id(repo.id).await.unwrap().unwrap();
        assert_eq!(
            found.lore_repository_id,
            Some(sourcelab_domain::LoreRepositoryId::new(
                opaque_id.to_string()
            ))
        );
        assert_eq!(found.lore_remote_name, repo.lore_remote_name);
    }

    #[tokio::test]
    async fn test_owner_id_persistence() {
        let db = create_test_db().await;
        db.apply_sqlite_pragmas().await.unwrap();
        sourcelab_migration::run_migrations(db.connection())
            .await
            .unwrap();

        let user_repo = sourcelab_database::UserRepository::new(db.connection());
        let owner = user_repo
            .create("repo_owner", "owner@test.com", "hash")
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
                owner.id,
                "owner",
                "my-repo",
                RepositoryVisibility::Public,
            )
            .await
            .unwrap();

        assert_eq!(
            repo.owner_id, owner.id,
            "owner_id must match the creating user"
        );

        let found = repo_repo.find_by_id(repo.id).await.unwrap().unwrap();
        assert_eq!(
            found.owner_id, owner.id,
            "owner_id must persist through reload"
        );

        let found = repo_repo
            .find_by_lore_remote_name(&repo.lore_remote_name)
            .await
            .unwrap()
            .unwrap();
        assert_eq!(
            found.owner_id, owner.id,
            "owner_id must survive remote-name lookup"
        );
    }

    #[tokio::test]
    async fn test_new_migrations_apply_and_rollback() {
        let db = create_test_db().await;
        db.apply_sqlite_pragmas().await.unwrap();

        sourcelab_migration::run_migrations(db.connection())
            .await
            .unwrap();

        let result = db
            .connection()
            .execute_raw(sea_orm::Statement::from_string(
                sea_orm::DatabaseBackend::Sqlite,
                "SELECT owner_id FROM repositories LIMIT 0".to_string(),
            ))
            .await;
        assert!(result.is_ok(), "owner_id column must exist after migration");

        let result = db
            .connection()
            .execute_raw(sea_orm::Statement::from_string(
                sea_orm::DatabaseBackend::Sqlite,
                "SELECT id FROM repository_collaborators LIMIT 0".to_string(),
            ))
            .await;
        assert!(
            result.is_ok(),
            "repository_collaborators table must exist after migration"
        );

        sourcelab_migration::rollback_last(db.connection())
            .await
            .unwrap();
        sourcelab_migration::rollback_last(db.connection())
            .await
            .unwrap();
        sourcelab_migration::rollback_last(db.connection())
            .await
            .unwrap();

        let result = db
            .connection()
            .execute_raw(sea_orm::Statement::from_string(
                sea_orm::DatabaseBackend::Sqlite,
                "SELECT owner_id FROM repositories LIMIT 0".to_string(),
            ))
            .await;
        assert!(
            result.is_err(),
            "owner_id column must be removed after rollback"
        );

        let result = db
            .connection()
            .execute_raw(sea_orm::Statement::from_string(
                sea_orm::DatabaseBackend::Sqlite,
                "SELECT id FROM repository_collaborators LIMIT 0".to_string(),
            ))
            .await;
        assert!(
            result.is_err(),
            "repository_collaborators table must be removed after rollback"
        );

        sourcelab_migration::run_migrations(db.connection())
            .await
            .unwrap();

        let result = db
            .connection()
            .execute_raw(sea_orm::Statement::from_string(
                sea_orm::DatabaseBackend::Sqlite,
                "SELECT owner_id FROM repositories LIMIT 0".to_string(),
            ))
            .await;
        assert!(result.is_ok(), "owner_id column must exist after re-apply");
    }

    #[tokio::test]
    async fn test_owner_id_backfill_resolves_username_prefix() {
        let db = create_test_db().await;
        db.apply_sqlite_pragmas().await.unwrap();
        sourcelab_migration::run_migrations(db.connection())
            .await
            .unwrap();

        let user_repo = sourcelab_database::UserRepository::new(db.connection());
        let owner = user_repo
            .create("alice", "alice@test.com", "hash")
            .await
            .unwrap();

        sourcelab_migration::rollback_last(db.connection())
            .await
            .unwrap();
        sourcelab_migration::rollback_last(db.connection())
            .await
            .unwrap();
        sourcelab_migration::rollback_last(db.connection())
            .await
            .unwrap();

        let org_repo = sourcelab_database::OrganisationRepository::new(db.connection());
        let org = org_repo.create("test-org", "Test Org").await.unwrap();
        let project_repo = sourcelab_database::ProjectRepository::new(db.connection());
        let project = project_repo
            .create(org.id, "test-proj", "Test")
            .await
            .unwrap();

        let repo_id = "00000000-0000-4000-8000-000000000099";
        db.connection()
            .execute_raw(sea_orm::Statement::from_string(
                sea_orm::DatabaseBackend::Sqlite,
                format!(
                    "INSERT INTO repositories (id, project_id, storage_id, slug, \
                     visibility, lore_repository_id, lore_remote_name, provisioning_state, \
                     created_at) VALUES ('{repo_id}', '{}', \
                     '00000000-0000-4000-8000-000000000098', 'legacy', 'private', NULL, \
                     'alice/legacy', 'failed', '2026-01-01T00:00:00Z')",
                    project.id.as_uuid(),
                ),
            ))
            .await
            .unwrap();

        sourcelab_migration::run_migrations(db.connection())
            .await
            .unwrap();

        let repo_repo = sourcelab_database::RepositoryRepository::new(db.connection());
        let found = repo_repo
            .find_by_lore_remote_name("alice/legacy")
            .await
            .unwrap()
            .unwrap();
        assert_eq!(found.owner_id, owner.id);
        assert_eq!(found.slug, "legacy");
        assert_eq!(found.lore_remote_name, "alice/legacy");
        assert!(found.lore_repository_id.is_none());
    }

    #[tokio::test]
    async fn test_owner_id_backfill_rejects_sl_remote_name() {
        let db = create_test_db().await;
        db.apply_sqlite_pragmas().await.unwrap();
        sourcelab_migration::run_migrations(db.connection())
            .await
            .unwrap();

        let org_repo = sourcelab_database::OrganisationRepository::new(db.connection());
        let org = org_repo.create("test-org", "Test Org").await.unwrap();
        let project_repo = sourcelab_database::ProjectRepository::new(db.connection());
        let project = project_repo
            .create(org.id, "test-proj", "Test")
            .await
            .unwrap();

        sourcelab_migration::rollback_last(db.connection())
            .await
            .unwrap();
        sourcelab_migration::rollback_last(db.connection())
            .await
            .unwrap();
        sourcelab_migration::rollback_last(db.connection())
            .await
            .unwrap();

        let repo_id = "00000000-0000-4000-8000-000000000097";
        db.connection()
            .execute_raw(sea_orm::Statement::from_string(
                sea_orm::DatabaseBackend::Sqlite,
                format!(
                    "INSERT INTO repositories (id, project_id, storage_id, slug, \
                     visibility, lore_repository_id, lore_remote_name, provisioning_state, \
                     created_at) VALUES ('{repo_id}', '{}', \
                     '00000000-0000-4000-8000-000000000096', 'sl-format', 'public', NULL, \
                     'sl-00000000-0000-4000-8000-000000000096', 'failed', \
                     '2026-01-01T00:00:00Z')",
                    project.id.as_uuid(),
                ),
            ))
            .await
            .unwrap();

        assert!(
            sourcelab_migration::run_migrations(db.connection())
                .await
                .is_err()
        );
    }

    #[tokio::test]
    async fn test_owner_id_backfill_rejects_unresolved_username() {
        let db = create_test_db().await;
        db.apply_sqlite_pragmas().await.unwrap();
        sourcelab_migration::run_migrations(db.connection())
            .await
            .unwrap();

        let org_repo = sourcelab_database::OrganisationRepository::new(db.connection());
        let org = org_repo.create("test-org", "Test Org").await.unwrap();
        let project_repo = sourcelab_database::ProjectRepository::new(db.connection());
        let project = project_repo
            .create(org.id, "test-proj", "Test")
            .await
            .unwrap();

        sourcelab_migration::rollback_last(db.connection())
            .await
            .unwrap();
        sourcelab_migration::rollback_last(db.connection())
            .await
            .unwrap();
        sourcelab_migration::rollback_last(db.connection())
            .await
            .unwrap();

        db.connection()
            .execute_raw(sea_orm::Statement::from_string(
                sea_orm::DatabaseBackend::Sqlite,
                format!(
                    "INSERT INTO repositories (id, project_id, storage_id, slug, visibility, \
                     lore_repository_id, lore_remote_name, provisioning_state, created_at) \
                     VALUES ('00000000-0000-4000-8000-000000000095', '{}', \
                     '00000000-0000-4000-8000-000000000094', 'legacy', 'private', NULL, \
                     'missing/legacy', 'failed', '2026-01-01T00:00:00Z')",
                    project.id.as_uuid(),
                ),
            ))
            .await
            .unwrap();

        assert!(
            sourcelab_migration::run_migrations(db.connection())
                .await
                .is_err()
        );
    }

    #[tokio::test]
    async fn test_owner_id_rebuild_preserves_legacy_issue_foreign_key() {
        use sea_query::{Alias, Expr, ExprTrait, Query};

        let db = create_test_db().await;
        db.apply_sqlite_pragmas().await.unwrap();
        sourcelab_migration::run_migrations(db.connection())
            .await
            .unwrap();

        let user_repo = sourcelab_database::UserRepository::new(db.connection());
        let owner = user_repo
            .create("issue_owner", "issue-owner@test.com", "hash")
            .await
            .unwrap();
        let org_repo = sourcelab_database::OrganisationRepository::new(db.connection());
        let org = org_repo.create("issue-org", "Issue Org").await.unwrap();
        let project_repo = sourcelab_database::ProjectRepository::new(db.connection());
        let project = project_repo
            .create(org.id, "issue-project", "Issue Project")
            .await
            .unwrap();

        sourcelab_migration::rollback_last(db.connection())
            .await
            .unwrap();
        sourcelab_migration::rollback_last(db.connection())
            .await
            .unwrap();
        sourcelab_migration::rollback_last(db.connection())
            .await
            .unwrap();

        let repository_id = "00000000-0000-4000-8000-000000000093";
        let issue_id = "00000000-0000-4000-8000-000000000092";
        let insert_repository = Query::insert()
            .into_table(Alias::new("repositories"))
            .columns([
                Alias::new("id"),
                Alias::new("project_id"),
                Alias::new("storage_id"),
                Alias::new("slug"),
                Alias::new("visibility"),
                Alias::new("lore_repository_id"),
                Alias::new("lore_remote_name"),
                Alias::new("provisioning_state"),
                Alias::new("created_at"),
            ])
            .values_panic([
                Expr::value(repository_id),
                Expr::value(project.id.as_uuid().to_string()),
                Expr::value("00000000-0000-4000-8000-000000000091"),
                Expr::value("legacy"),
                Expr::value("private"),
                Expr::value(Option::<String>::None),
                Expr::value("issue_owner/legacy"),
                Expr::value("failed"),
                Expr::value("2026-01-01T00:00:00Z"),
            ])
            .to_owned();
        db.connection().execute(&insert_repository).await.unwrap();

        let insert_issue = Query::insert()
            .into_table(Alias::new("issues"))
            .columns([
                Alias::new("id"),
                Alias::new("repository_id"),
                Alias::new("author_id"),
                Alias::new("title"),
                Alias::new("body"),
                Alias::new("state"),
                Alias::new("created_at"),
                Alias::new("closed_at"),
            ])
            .values_panic([
                Expr::value(issue_id),
                Expr::value(repository_id),
                Expr::value(owner.id.as_uuid().to_string()),
                Expr::value("Legacy issue"),
                Expr::value("Preserve this child row"),
                Expr::value("open"),
                Expr::value("2026-01-01T00:00:00Z"),
                Expr::value(Option::<String>::None),
            ])
            .to_owned();
        db.connection().execute(&insert_issue).await.unwrap();

        sourcelab_migration::run_migrations(db.connection())
            .await
            .unwrap();

        let repository = sourcelab_database::RepositoryRepository::new(db.connection())
            .find_by_lore_remote_name("issue_owner/legacy")
            .await
            .unwrap()
            .unwrap();
        assert_eq!(repository.owner_id, owner.id);

        let issue = Query::select()
            .column(Alias::new("repository_id"))
            .from(Alias::new("issues"))
            .and_where(Expr::col(Alias::new("id")).equals(issue_id))
            .to_owned();
        let issue = db.connection().query_one(&issue).await.unwrap().unwrap();
        let surviving_repository_id: String = issue.try_get("", "repository_id").unwrap();
        assert_eq!(surviving_repository_id, repository_id);

        let orphan_issue = Query::insert()
            .into_table(Alias::new("issues"))
            .columns([
                Alias::new("id"),
                Alias::new("repository_id"),
                Alias::new("author_id"),
                Alias::new("title"),
                Alias::new("body"),
                Alias::new("state"),
                Alias::new("created_at"),
                Alias::new("closed_at"),
            ])
            .values_panic([
                Expr::value("00000000-0000-4000-8000-000000000090"),
                Expr::value("00000000-0000-4000-8000-000000000089"),
                Expr::value(owner.id.as_uuid().to_string()),
                Expr::value("Orphan issue"),
                Expr::value("Must fail"),
                Expr::value("open"),
                Expr::value("2026-01-01T00:00:00Z"),
                Expr::value(Option::<String>::None),
            ])
            .to_owned();
        assert!(db.connection().execute(&orphan_issue).await.is_err());
    }

    #[tokio::test]
    async fn test_repository_collaborators_schema_constraints() {
        let db = create_test_db().await;
        db.apply_sqlite_pragmas().await.unwrap();
        sourcelab_migration::run_migrations(db.connection())
            .await
            .unwrap();

        let result = db
            .connection()
            .execute_raw(sea_orm::Statement::from_string(
                sea_orm::DatabaseBackend::Sqlite,
                "INSERT INTO repository_collaborators (id, repository_id, user_id, role, \
                 created_at) VALUES ('00000000-0000-4000-8000-000000000099', \
                 '00000000-0000-4000-8000-000000000098', \
                 '00000000-0000-4000-8000-000000000097', 'admin', \
                 '2026-01-01T00:00:00Z')"
                    .to_string(),
            ))
            .await;
        assert!(
            result.is_err(),
            "FK violation on orphan collaborator must fail"
        );
    }

    // ------------------------------------------------------------------
    // Collaborator CRUD integration tests
    // ------------------------------------------------------------------

    #[tokio::test]
    async fn test_collaborator_crud_full_cycle() {
        let db = create_test_db().await;
        db.apply_sqlite_pragmas().await.unwrap();
        sourcelab_migration::run_migrations(db.connection())
            .await
            .unwrap();

        let (_owner_id, repo_id) = seed_repo(&db).await;
        let collab_user = seed_collaborator_user(&db).await;
        let repo_repo = sourcelab_database::RepositoryRepository::new(db.connection());

        // Initially no collaborators.
        let list = repo_repo.list_collaborators(repo_id).await.unwrap();
        assert!(list.is_empty(), "new repo should have no collaborators");

        // Add a collaborator with Write role.
        let collab = repo_repo
            .add_collaborator(repo_id, collab_user, CollaboratorRole::Write)
            .await
            .unwrap();
        assert_eq!(collab.repository_id, repo_id);
        assert_eq!(collab.user_id, collab_user);
        assert_eq!(collab.role, CollaboratorRole::Write);

        // List should now include the collaborator.
        let list = repo_repo.list_collaborators(repo_id).await.unwrap();
        assert_eq!(list.len(), 1);
        assert_eq!(list[0].user_id, collab_user);
        assert_eq!(list[0].role, CollaboratorRole::Write);

        // Add a second collaborator.
        let user2 = seed_collaborator_user(&db).await;
        let _ = repo_repo
            .add_collaborator(repo_id, user2, CollaboratorRole::Read)
            .await
            .unwrap();

        let list = repo_repo.list_collaborators(repo_id).await.unwrap();
        assert_eq!(list.len(), 2);

        // Permission check for Write user.
        assert!(
            repo_repo
                .has_collaborator_with_permission(repo_id, collab_user, CollaboratorRole::Read)
                .await
                .unwrap()
        );
        assert!(
            repo_repo
                .has_collaborator_with_permission(repo_id, collab_user, CollaboratorRole::Write)
                .await
                .unwrap()
        );
        assert!(
            !repo_repo
                .has_collaborator_with_permission(repo_id, collab_user, CollaboratorRole::Admin)
                .await
                .unwrap()
        );

        // Remove the Write collaborator.
        repo_repo
            .remove_collaborator(repo_id, collab_user)
            .await
            .unwrap();

        let list = repo_repo.list_collaborators(repo_id).await.unwrap();
        assert_eq!(list.len(), 1);
        assert_eq!(list[0].user_id, user2);

        // Removed collaborator should have no access.
        assert!(
            !repo_repo
                .has_collaborator_with_permission(repo_id, collab_user, CollaboratorRole::Read)
                .await
                .unwrap()
        );
    }

    #[tokio::test]
    async fn test_collaborator_add_duplicate() {
        let db = create_test_db().await;
        db.apply_sqlite_pragmas().await.unwrap();
        sourcelab_migration::run_migrations(db.connection())
            .await
            .unwrap();

        let (_owner_id, repo_id) = seed_repo(&db).await;
        let collab_user = seed_collaborator_user(&db).await;
        let repo_repo = sourcelab_database::RepositoryRepository::new(db.connection());

        // First add succeeds.
        repo_repo
            .add_collaborator(repo_id, collab_user, CollaboratorRole::Read)
            .await
            .unwrap();

        // Duplicate add must fail with Conflict.
        let err = repo_repo
            .add_collaborator(repo_id, collab_user, CollaboratorRole::Admin)
            .await
            .unwrap_err();
        let err_str = err.to_string();
        assert!(
            err_str.contains("already a collaborator"),
            "expected conflict on duplicate collaborator, got: {err_str}"
        );
    }

    #[tokio::test]
    async fn test_collaborator_role_permissions() {
        let db = create_test_db().await;
        db.apply_sqlite_pragmas().await.unwrap();
        sourcelab_migration::run_migrations(db.connection())
            .await
            .unwrap();

        let (_owner_id, repo_id) = seed_repo(&db).await;
        let repo_repo = sourcelab_database::RepositoryRepository::new(db.connection());

        // Add users with each role.
        let reader = seed_collaborator_user(&db).await;
        let writer = seed_collaborator_user(&db).await;
        let admin = seed_collaborator_user(&db).await;

        repo_repo
            .add_collaborator(repo_id, reader, CollaboratorRole::Read)
            .await
            .unwrap();
        repo_repo
            .add_collaborator(repo_id, writer, CollaboratorRole::Write)
            .await
            .unwrap();
        repo_repo
            .add_collaborator(repo_id, admin, CollaboratorRole::Admin)
            .await
            .unwrap();

        // Read role: only satisfies Read.
        assert!(
            repo_repo
                .has_collaborator_with_permission(repo_id, reader, CollaboratorRole::Read)
                .await
                .unwrap()
        );
        assert!(
            !repo_repo
                .has_collaborator_with_permission(repo_id, reader, CollaboratorRole::Write)
                .await
                .unwrap()
        );
        assert!(
            !repo_repo
                .has_collaborator_with_permission(repo_id, reader, CollaboratorRole::Admin)
                .await
                .unwrap()
        );

        // Write role: satisfies Read and Write.
        assert!(
            repo_repo
                .has_collaborator_with_permission(repo_id, writer, CollaboratorRole::Read)
                .await
                .unwrap()
        );
        assert!(
            repo_repo
                .has_collaborator_with_permission(repo_id, writer, CollaboratorRole::Write)
                .await
                .unwrap()
        );
        assert!(
            !repo_repo
                .has_collaborator_with_permission(repo_id, writer, CollaboratorRole::Admin)
                .await
                .unwrap()
        );

        // Admin role: satisfies all.
        assert!(
            repo_repo
                .has_collaborator_with_permission(repo_id, admin, CollaboratorRole::Read)
                .await
                .unwrap()
        );
        assert!(
            repo_repo
                .has_collaborator_with_permission(repo_id, admin, CollaboratorRole::Write)
                .await
                .unwrap()
        );
        assert!(
            repo_repo
                .has_collaborator_with_permission(repo_id, admin, CollaboratorRole::Admin)
                .await
                .unwrap()
        );
    }

    #[tokio::test]
    async fn test_collaborator_owner_always_has_permission() {
        let db = create_test_db().await;
        db.apply_sqlite_pragmas().await.unwrap();
        sourcelab_migration::run_migrations(db.connection())
            .await
            .unwrap();

        let (owner_id, repo_id) = seed_repo(&db).await;
        let repo_repo = sourcelab_database::RepositoryRepository::new(db.connection());

        // Owner has all permissions regardless of collaborator entries.
        assert!(
            repo_repo
                .has_collaborator_with_permission(repo_id, owner_id, CollaboratorRole::Read)
                .await
                .unwrap()
        );
        assert!(
            repo_repo
                .has_collaborator_with_permission(repo_id, owner_id, CollaboratorRole::Write)
                .await
                .unwrap()
        );
        assert!(
            repo_repo
                .has_collaborator_with_permission(repo_id, owner_id, CollaboratorRole::Admin)
                .await
                .unwrap()
        );
    }

    #[tokio::test]
    async fn test_collaborator_remove_not_found() {
        let db = create_test_db().await;
        db.apply_sqlite_pragmas().await.unwrap();
        sourcelab_migration::run_migrations(db.connection())
            .await
            .unwrap();

        let (_owner_id, repo_id) = seed_repo(&db).await;
        let some_user = seed_collaborator_user(&db).await;
        let repo_repo = sourcelab_database::RepositoryRepository::new(db.connection());

        let err = repo_repo
            .remove_collaborator(repo_id, some_user)
            .await
            .unwrap_err();
        let err_str = err.to_string();
        assert!(
            err_str.contains("not found") || err_str.contains("collaborator"),
            "expected not-found error on removing non-existent collaborator, got: {err_str}"
        );
    }

    #[tokio::test]
    async fn test_collaborator_has_permission_repo_not_found() {
        let db = create_test_db().await;
        db.apply_sqlite_pragmas().await.unwrap();
        sourcelab_migration::run_migrations(db.connection())
            .await
            .unwrap();

        let repo_repo = sourcelab_database::RepositoryRepository::new(db.connection());
        let fake_repo_id = sourcelab_domain::RepositoryId::new();
        let fake_user_id = UserId::new();

        let result = repo_repo
            .has_collaborator_with_permission(fake_repo_id, fake_user_id, CollaboratorRole::Read)
            .await;
        assert!(result.is_err(), "should error on non-existent repository");
    }

    #[tokio::test]
    async fn test_collaborator_list_empty_after_remove_all() {
        let db = create_test_db().await;
        db.apply_sqlite_pragmas().await.unwrap();
        sourcelab_migration::run_migrations(db.connection())
            .await
            .unwrap();

        let (_owner_id, repo_id) = seed_repo(&db).await;
        let user_a = seed_collaborator_user(&db).await;
        let user_b = seed_collaborator_user(&db).await;
        let repo_repo = sourcelab_database::RepositoryRepository::new(db.connection());

        repo_repo
            .add_collaborator(repo_id, user_a, CollaboratorRole::Read)
            .await
            .unwrap();
        repo_repo
            .add_collaborator(repo_id, user_b, CollaboratorRole::Write)
            .await
            .unwrap();
        assert_eq!(
            repo_repo.list_collaborators(repo_id).await.unwrap().len(),
            2
        );

        repo_repo
            .remove_collaborator(repo_id, user_a)
            .await
            .unwrap();
        assert_eq!(
            repo_repo.list_collaborators(repo_id).await.unwrap().len(),
            1
        );

        repo_repo
            .remove_collaborator(repo_id, user_b)
            .await
            .unwrap();
        assert!(
            repo_repo
                .list_collaborators(repo_id)
                .await
                .unwrap()
                .is_empty()
        );
    }

    #[tokio::test]
    async fn test_collaborator_add_upgrade_role() {
        let db = create_test_db().await;
        db.apply_sqlite_pragmas().await.unwrap();
        sourcelab_migration::run_migrations(db.connection())
            .await
            .unwrap();

        let (_owner_id, repo_id) = seed_repo(&db).await;
        let user = seed_collaborator_user(&db).await;
        let repo_repo = sourcelab_database::RepositoryRepository::new(db.connection());

        // Add as Read.
        repo_repo
            .add_collaborator(repo_id, user, CollaboratorRole::Read)
            .await
            .unwrap();

        // Adding again with a different role must still fail (no upgrade via add).
        let err = repo_repo
            .add_collaborator(repo_id, user, CollaboratorRole::Admin)
            .await
            .unwrap_err();
        let err_str = err.to_string();
        assert!(
            err_str.contains("already a collaborator"),
            "expected conflict on re-add with upgraded role, got: {err_str}"
        );
    }
}
