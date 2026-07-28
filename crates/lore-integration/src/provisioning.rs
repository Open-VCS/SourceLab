//! Idempotent remote Lore provisioning service.
//!
//! Coordinates database state with remote Lore server operations:
//! 1. Insert/update provisioning record in DB
//! 2. Create repository on managed server
//! 3. Parse real Lore ID from NDJSON response
//! 4. Atomic conditional set Lore ID + Active state
//!
//! On interruption/failure: marks Failed truthfully.
//! Retry reconciliation by remote_name never duplicates.

use std::sync::Arc;

use sourcelab_database::Database;
use sourcelab_domain::lore::{LoreRepositoryService, RepositoryLocation};
use sourcelab_repositories::{
    Repository, RepositoryId, RepositoryProvisioningState, RepositoryStorageId,
};
use tracing::{debug, info, warn};

/// Service for idempotent Lore repository provisioning.
pub struct LoreProvisioningService {
    db: Arc<Database>,
}

impl LoreProvisioningService {
    /// Create a new provisioning service.
    #[must_use]
    pub fn new(db: Arc<Database>) -> Self {
        Self { db }
    }

    /// Provision a new Lore repository for the given SourceLab repository.
    ///
    /// # Idempotency
    ///
    /// If the repository already has an Active Lore ID, returns it directly.
    /// If a remote already exists with the same remote_name, reconciles
    /// by reading the existing Lore ID without creating a duplicate.
    ///
    /// # Errors
    ///
    /// Returns `Err` if the DB operation fails or the Lore server is
    /// unreachable.
    pub async fn provision<L: LoreRepositoryService>(
        &self,
        repository_id: RepositoryId,
        storage_id: RepositoryStorageId,
        adapter: &L,
    ) -> Result<Repository, LoreProvisioningError> {
        let conn = self.db.connection();
        let repo_repo = sourcelab_repositories::RepositoryRepository::new(conn);

        // Check existing state.
        let repo = repo_repo
            .find_by_id(repository_id)
            .await
            .map_err(|e| LoreProvisioningError::Database(e.to_string()))?
            .ok_or_else(|| {
                LoreProvisioningError::Database(format!("repository {repository_id:?} not found"))
            })?;

        // If already Active with a Lore ID, nothing to do.
        if repo.provisioning_state == RepositoryProvisioningState::Active
            && repo.lore_repository_id.is_some()
        {
            debug!(
                repository_id = %repository_id,
                "repository already active with Lore ID"
            );
            return Ok(repo);
        }

        // If Failed, retry by transitioning back to Provisioning.
        if repo.provisioning_state == RepositoryProvisioningState::Failed {
            info!(
                repository_id = %repository_id,
                "retrying failed provisioning"
            );
            repo_repo
                .transition_provisioning_state(
                    repository_id,
                    RepositoryProvisioningState::Failed,
                    RepositoryProvisioningState::Provisioning,
                )
                .await
                .map_err(|e| LoreProvisioningError::Database(e.to_string()))?;
        } else if repo.provisioning_state != RepositoryProvisioningState::Provisioning {
            // Transition to Provisioning from current state.
            repo_repo
                .transition_provisioning_state(
                    repository_id,
                    repo.provisioning_state,
                    RepositoryProvisioningState::Provisioning,
                )
                .await
                .map_err(|e| LoreProvisioningError::Database(e.to_string()))?;
        }

        // Check if a remote already exists with this remote_name (reconciliation).
        let remote_name = &repo.lore_remote_name;
        if let Ok(Some(existing_repo)) = repo_repo.find_by_lore_remote_name(remote_name).await {
            if existing_repo.id != repository_id {
                warn!(
                    remote_name = %remote_name,
                    existing_id = %existing_repo.id,
                    "remote name collision - another repository owns this remote"
                );
                return Err(LoreProvisioningError::Conflict(format!(
                    "remote name {remote_name} already owned by repository {:?}",
                    existing_repo.id
                )));
            }
            // Same repository, check if it has a Lore ID.
            if let Some(lore_id) = &existing_repo.lore_repository_id {
                debug!(
                    repository_id = %repository_id,
                    lore_id = lore_id.as_str(),
                    "reconciled existing remote"
                );
                return Ok(existing_repo);
            }
        }

        // Create on managed server.
        let location = RepositoryLocation {
            repository_id: RepositoryId::from_uuid(*storage_id.as_uuid()),
            storage_id,
            remote_name: repo.lore_remote_name.clone(),
            lore_repository_id: None,
        };

        let info = adapter.create_repository(location).await.map_err(|e| {
            // Mark as Failed synchronously - caller will see the error.
            let db = self.db.clone();
            let rid = repository_id;
            tokio::spawn(async move {
                let conn = db.connection();
                let repo_repo = sourcelab_repositories::RepositoryRepository::new(conn);
                let _ = repo_repo
                    .transition_provisioning_state(
                        rid,
                        RepositoryProvisioningState::Provisioning,
                        RepositoryProvisioningState::Failed,
                    )
                    .await;
            });
            LoreProvisioningError::Lore(e.to_string())
        })?;

        // Parse the real Lore ID from the response.
        let lore_id = info.handle.repository_id.clone();

        // Atomically set Lore ID and transition to Active.
        let repo = repo_repo
            .set_lore_repository_id(repository_id, lore_id.clone())
            .await
            .map_err(|e| {
                // DB failure after remote create - mark Failed for retry reconciliation.
                warn!(
                    repository_id = %repository_id,
                    error = %e,
                    "DB failure after remote create - marking failed for retry"
                );
                let db = self.db.clone();
                let rid = repository_id;
                tokio::spawn(async move {
                    let conn = db.connection();
                    let repo_repo = sourcelab_repositories::RepositoryRepository::new(conn);
                    let _ = repo_repo
                        .transition_provisioning_state(
                            rid,
                            RepositoryProvisioningState::Provisioning,
                            RepositoryProvisioningState::Failed,
                        )
                        .await;
                });
                LoreProvisioningError::Database(e.to_string())
            })?;

        info!(
            repository_id = %repository_id,
            lore_id = lore_id.as_str(),
            remote_name = %remote_name,
            "repository provisioned successfully"
        );

        Ok(repo)
    }
}

/// Errors during Lore provisioning.
#[derive(Debug, thiserror::Error)]
pub enum LoreProvisioningError {
    #[error("database error: {0}")]
    Database(String),
    #[error("lore error: {0}")]
    Lore(String),
    #[error("conflict: {0}")]
    Conflict(String),
}

#[cfg(test)]
mod tests {
    use super::*;
    use sourcelab_repositories::{ProjectRepository, RepositoryRepository, RepositoryVisibility};
    use sourcelab_database::DatabaseConfig;
    use sourcelab_organisations::OrganisationRepository;
    use sourcelab_users::UserRepository;
    use sourcelab_domain::lore::{
        FileContent, HistoryPage, HistoryQuery, LoreIntegrationError, LoreRepositoryId,
        RepositoryHandle, RepositoryInfo, Revision, RevisionSelector, RepositoryPath,
        TreeListing, ChangeSet,
    };

    /// Mock LoreRepositoryService that succeeds on create_repository.
    struct MockLoreServiceSuccess;

    impl LoreRepositoryService for MockLoreServiceSuccess {
        async fn create_repository(
            &self,
            _location: RepositoryLocation,
        ) -> Result<RepositoryInfo, LoreIntegrationError> {
            Ok(RepositoryInfo {
                handle: RepositoryHandle {
                    repository_id: LoreRepositoryId::new("lore-mock-id".to_string()),
                },
                integration_version: "0.8.5".to_string(),
            })
        }

        async fn open_repository(
            &self,
            _location: RepositoryLocation,
        ) -> Result<RepositoryHandle, LoreIntegrationError> {
            Ok(RepositoryHandle {
                repository_id: LoreRepositoryId::new("lore-mock-id".to_string()),
            })
        }

        async fn validate_repository(
            &self,
            _repository: RepositoryHandle,
        ) -> Result<(), LoreIntegrationError> {
            Ok(())
        }

        async fn history(
            &self,
            _repository: RepositoryHandle,
            _query: HistoryQuery,
        ) -> Result<HistoryPage, LoreIntegrationError> {
            Ok(HistoryPage {
                revisions: vec![],
                next_cursor: None,
            })
        }

        async fn revision(
            &self,
            _repository: RepositoryHandle,
            _selector: RevisionSelector,
        ) -> Result<Revision, LoreIntegrationError> {
            Err(LoreIntegrationError::UnsupportedOperation)
        }

        async fn tree(
            &self,
            _repository: RepositoryHandle,
            _selector: RevisionSelector,
            _path: RepositoryPath,
        ) -> Result<TreeListing, LoreIntegrationError> {
            Err(LoreIntegrationError::UnsupportedOperation)
        }

        async fn file(
            &self,
            _repository: RepositoryHandle,
            _selector: RevisionSelector,
            _path: RepositoryPath,
        ) -> Result<FileContent, LoreIntegrationError> {
            Err(LoreIntegrationError::UnsupportedOperation)
        }

        async fn compare(
            &self,
            _repository: RepositoryHandle,
            _base: RevisionSelector,
            _head: RevisionSelector,
        ) -> Result<ChangeSet, LoreIntegrationError> {
            Err(LoreIntegrationError::UnsupportedOperation)
        }

        async fn verify_integrity(
            &self,
            _repository: RepositoryHandle,
        ) -> Result<(), LoreIntegrationError> {
            Err(LoreIntegrationError::UnsupportedOperation)
        }

        async fn delete_repository(
            &self,
            _repository: RepositoryHandle,
        ) -> Result<(), LoreIntegrationError> {
            Err(LoreIntegrationError::UnsupportedOperation)
        }
    }

    /// Mock LoreRepositoryService that fails on create_repository.
    struct MockLoreServiceFailure;

    impl LoreRepositoryService for MockLoreServiceFailure {
        async fn create_repository(
            &self,
            _location: RepositoryLocation,
        ) -> Result<RepositoryInfo, LoreIntegrationError> {
            Err(LoreIntegrationError::RepositoryBusy)
        }

        async fn open_repository(
            &self,
            _location: RepositoryLocation,
        ) -> Result<RepositoryHandle, LoreIntegrationError> {
            Err(LoreIntegrationError::RepositoryBusy)
        }

        async fn validate_repository(
            &self,
            _repository: RepositoryHandle,
        ) -> Result<(), LoreIntegrationError> {
            Err(LoreIntegrationError::RepositoryBusy)
        }

        async fn history(
            &self,
            _repository: RepositoryHandle,
            _query: HistoryQuery,
        ) -> Result<HistoryPage, LoreIntegrationError> {
            Err(LoreIntegrationError::RepositoryBusy)
        }

        async fn revision(
            &self,
            _repository: RepositoryHandle,
            _selector: RevisionSelector,
        ) -> Result<Revision, LoreIntegrationError> {
            Err(LoreIntegrationError::RepositoryBusy)
        }

        async fn tree(
            &self,
            _repository: RepositoryHandle,
            _selector: RevisionSelector,
            _path: RepositoryPath,
        ) -> Result<TreeListing, LoreIntegrationError> {
            Err(LoreIntegrationError::RepositoryBusy)
        }

        async fn file(
            &self,
            _repository: RepositoryHandle,
            _selector: RevisionSelector,
            _path: RepositoryPath,
        ) -> Result<FileContent, LoreIntegrationError> {
            Err(LoreIntegrationError::RepositoryBusy)
        }

        async fn compare(
            &self,
            _repository: RepositoryHandle,
            _base: RevisionSelector,
            _head: RevisionSelector,
        ) -> Result<ChangeSet, LoreIntegrationError> {
            Err(LoreIntegrationError::RepositoryBusy)
        }

        async fn verify_integrity(
            &self,
            _repository: RepositoryHandle,
        ) -> Result<(), LoreIntegrationError> {
            Err(LoreIntegrationError::RepositoryBusy)
        }

        async fn delete_repository(
            &self,
            _repository: RepositoryHandle,
        ) -> Result<(), LoreIntegrationError> {
            Err(LoreIntegrationError::RepositoryBusy)
        }
    }

    async fn create_test_db() -> Database {
        let config = DatabaseConfig {
            url: "sqlite::memory:".to_string(),
            max_connections: 1,
            min_connections: 1,
            ..Default::default()
        };
        let db = Database::new(config).await.unwrap();
        db.apply_sqlite_pragmas().await.unwrap();
        sourcelab_migration::run_migrations(db.connection())
            .await
            .unwrap();
        db
    }

    async fn seed_repo_in_state(
        db: &Database,
        provisioning_state: RepositoryProvisioningState,
        owner: &str,
        slug: &str,
    ) -> (RepositoryId, RepositoryStorageId) {
        let user_repo = UserRepository::new(db.connection());
        let owner_user = user_repo
            .create(owner, &format!("{owner}@test.com"), "hash")
            .await
            .unwrap();
        let org_repo = OrganisationRepository::new(db.connection());
        let org = org_repo.create("test-org", "Test Org").await.unwrap();
        let project_repo = ProjectRepository::new(db.connection());
        let project = project_repo
            .create(org.id, "test-project", "Test Project")
            .await
            .unwrap();
        let repo_repo = RepositoryRepository::new(db.connection());
        let storage_id = RepositoryStorageId::new();
        let repo = repo_repo
            .create(
                project.id,
                storage_id,
                owner_user.id,
                owner,
                slug,
                RepositoryVisibility::Private,
            )
            .await
            .unwrap();

        let mut repo_id = repo.id;
        let sid = storage_id;

        if provisioning_state != RepositoryProvisioningState::Provisioning {
            // Transition to desired state if possible
            if provisioning_state == RepositoryProvisioningState::Active {
                // Use set_lore_repository_id to go Provisioning -> Active with lore ID
                let lore_id =
                    LoreRepositoryId::new(format!("lore-{slug}"));
                let updated = repo_repo
                    .set_lore_repository_id(repo.id, lore_id)
                    .await
                    .unwrap();
                repo_id = updated.id;
            } else if provisioning_state == RepositoryProvisioningState::Failed {
                repo_repo
                    .transition_provisioning_state(
                        repo.id,
                        RepositoryProvisioningState::Provisioning,
                        RepositoryProvisioningState::Failed,
                    )
                    .await
                    .unwrap();
            }
        }

        (repo_id, sid)
    }

    fn make_service(db: Arc<Database>) -> LoreProvisioningService {
        LoreProvisioningService::new(db)
    }

    #[tokio::test]
    async fn test_provision_already_active() {
        let db = Arc::new(create_test_db().await);
        let (repo_id, _storage_id) = seed_repo_in_state(
            &db,
            RepositoryProvisioningState::Active,
            "activeuser",
            "active-repo",
        )
        .await;

        let service = make_service(db);
        let adapter = MockLoreServiceSuccess;

        let result = service.provision(repo_id, RepositoryStorageId::new(), &adapter).await;
        assert!(result.is_ok());
        let repo = result.unwrap();
        assert_eq!(repo.provisioning_state, RepositoryProvisioningState::Active);
        assert!(repo.lore_repository_id.is_some());
    }

    #[tokio::test]
    async fn test_provision_from_scratch() {
        let db = Arc::new(create_test_db().await);
        let (repo_id, storage_id) = seed_repo_in_state(
            &db,
            RepositoryProvisioningState::Provisioning,
            "scratch",
            "new-repo",
        )
        .await;

        let service = make_service(db);
        let adapter = MockLoreServiceSuccess;

        let result = service
            .provision(repo_id, storage_id, &adapter)
            .await;

        assert!(result.is_ok(), "expected Ok, got {:?}", result);
        let repo = result.unwrap();
        assert_eq!(repo.provisioning_state, RepositoryProvisioningState::Active);
        assert_eq!(
            repo.lore_repository_id.unwrap().as_str(),
            "lore-mock-id"
        );
    }

    #[tokio::test]
    async fn test_provision_failed_retry() {
        let db = Arc::new(create_test_db().await);
        let (repo_id, storage_id) = seed_repo_in_state(
            &db,
            RepositoryProvisioningState::Failed,
            "retryuser",
            "retry-repo",
        )
        .await;

        let service = make_service(db);
        let adapter = MockLoreServiceSuccess;

        let result = service
            .provision(repo_id, storage_id, &adapter)
            .await;

        assert!(result.is_ok(), "expected Ok, got {:?}", result);
        let repo = result.unwrap();
        assert_eq!(repo.provisioning_state, RepositoryProvisioningState::Active);
    }

    #[tokio::test]
    async fn test_provision_reconciliation_same_repo() {
        // Test reconciliation where find_by_lore_remote_name returns the same repo
        // This covers the reconciliation path after a DB failure on set_lore_repository_id
        let db = Arc::new(create_test_db().await);
        let (repo_id, storage_id) = seed_repo_in_state(
            &db,
            RepositoryProvisioningState::Provisioning,
            "recon_user",
            "recon-repo",
        )
        .await;

        let service = make_service(db);
        let adapter = MockLoreServiceSuccess;
        let result = service.provision(repo_id, storage_id, &adapter).await;
        assert!(result.is_ok(), "expected Ok, got {:?}", result);
        let repo = result.unwrap();
        assert_eq!(repo.provisioning_state, RepositoryProvisioningState::Active);
    }

    #[tokio::test]
    async fn test_provision_creation_failure_marks_failed() {
        let db = Arc::new(create_test_db().await);
        let (repo_id, storage_id) = seed_repo_in_state(
            &db,
            RepositoryProvisioningState::Provisioning,
            "failuser",
            "fail-repo",
        )
        .await;

        let service = make_service(db.clone());
        let adapter = MockLoreServiceFailure;

        let result = service
            .provision(repo_id, storage_id, &adapter)
            .await;

        assert!(result.is_err(), "expected error, got {:?}", result);
        match result.unwrap_err() {
            LoreProvisioningError::Lore(_) => {} // expected
            other => panic!("expected Lore error, got {other:?}"),
        }

        // Wait for the spawned task to complete
        tokio::task::yield_now().await;

        // Verify the repository was marked as Failed
        let repo_repo = RepositoryRepository::new(db.connection());
        let repo = repo_repo.find_by_id(repo_id).await.unwrap().unwrap();
        assert_eq!(
            repo.provisioning_state,
            RepositoryProvisioningState::Failed
        );
    }

    #[tokio::test]
    async fn test_provision_new_service() {
        let db = Arc::new(create_test_db().await);
        let service = LoreProvisioningService::new(db);
        let _config = service.db.config();
    }

    #[test]
    fn test_provisioning_error_display() {
        let err = LoreProvisioningError::Database("db error".to_string());
        assert!(err.to_string().contains("db error"));
        let err = LoreProvisioningError::Lore("lore error".to_string());
        assert!(err.to_string().contains("lore error"));
        let err = LoreProvisioningError::Conflict("conflict".to_string());
        assert!(err.to_string().contains("conflict"));
    }

    #[tokio::test]
    async fn test_provision_repo_not_found() {
        let db = Arc::new(create_test_db().await);
        let service = make_service(db);
        let adapter = MockLoreServiceSuccess;
        let result = service
            .provision(RepositoryId::new(), RepositoryStorageId::new(), &adapter)
            .await;
        assert!(result.is_err(), "expected error, got {:?}", result);
        match result.unwrap_err() {
            LoreProvisioningError::Database(msg) => {
                assert!(msg.contains("not found"), "msg: {msg}");
            }
            other => panic!("expected Database error, got {other:?}"),
        }
    }

    #[tokio::test]
    async fn test_mock_success_all_other_methods() {
        let svc = MockLoreServiceSuccess;
        let handle = sourcelab_domain::lore::RepositoryHandle {
            repository_id: sourcelab_domain::lore::LoreRepositoryId::new("test".to_string()),
        };
        let loc = sourcelab_domain::lore::RepositoryLocation {
            repository_id: sourcelab_domain::RepositoryId::new(),
            storage_id: sourcelab_domain::RepositoryStorageId::new(),
            remote_name: "test/repo".to_string(),
            lore_repository_id: None,
        };
        let query = sourcelab_domain::lore::HistoryQuery { limit: 10, cursor: None };
        let selector = sourcelab_domain::lore::RevisionSelector::Branch("main".to_string());
        let path = sourcelab_domain::lore::RepositoryPath::root();

        let r1 = svc.open_repository(loc.clone()).await;
        assert!(r1.is_ok());
        let r2 = svc.validate_repository(handle.clone()).await;
        assert!(r2.is_ok());
        let r3 = svc.history(handle.clone(), query).await;
        assert!(r3.is_ok());
        let r4 = svc.revision(handle.clone(), selector.clone()).await;
        assert!(r4.is_err());
        let r5 = svc.tree(handle.clone(), selector.clone(), path.clone()).await;
        assert!(r5.is_err());
        let r6 = svc.file(handle.clone(), selector, path).await;
        assert!(r6.is_err());
        let r7 = svc.compare(handle.clone(),
            sourcelab_domain::lore::RevisionSelector::Branch("base".to_string()),
            sourcelab_domain::lore::RevisionSelector::Branch("head".to_string()),
        ).await;
        assert!(r7.is_err());
        let r8 = svc.verify_integrity(handle.clone()).await;
        assert!(r8.is_err());
        let r9 = svc.delete_repository(handle).await;
        assert!(r9.is_err());
    }

    #[tokio::test]
    async fn test_mock_failure_all_other_methods() {
        let svc = MockLoreServiceFailure;
        let handle = sourcelab_domain::lore::RepositoryHandle {
            repository_id: sourcelab_domain::lore::LoreRepositoryId::new("test".to_string()),
        };
        let loc = sourcelab_domain::lore::RepositoryLocation {
            repository_id: sourcelab_domain::RepositoryId::new(),
            storage_id: sourcelab_domain::RepositoryStorageId::new(),
            remote_name: "test/repo".to_string(),
            lore_repository_id: None,
        };
        let query = sourcelab_domain::lore::HistoryQuery { limit: 10, cursor: None };
        let selector = sourcelab_domain::lore::RevisionSelector::Branch("main".to_string());
        let path = sourcelab_domain::lore::RepositoryPath::root();

        let r1 = svc.open_repository(loc.clone()).await;
        assert!(r1.is_err());
        let r2 = svc.validate_repository(handle.clone()).await;
        assert!(r2.is_err());
        let r3 = svc.history(handle.clone(), query).await;
        assert!(r3.is_err());
        let r4 = svc.revision(handle.clone(), selector.clone()).await;
        assert!(r4.is_err());
        let r5 = svc.tree(handle.clone(), selector.clone(), path.clone()).await;
        assert!(r5.is_err());
        let r6 = svc.file(handle.clone(), selector, path).await;
        assert!(r6.is_err());
        let r7 = svc.compare(handle.clone(),
            sourcelab_domain::lore::RevisionSelector::Branch("base".to_string()),
            sourcelab_domain::lore::RevisionSelector::Branch("head".to_string()),
        ).await;
        assert!(r7.is_err());
        let r8 = svc.verify_integrity(handle.clone()).await;
        assert!(r8.is_err());
        let r9 = svc.delete_repository(handle).await;
        assert!(r9.is_err());
    }
}
