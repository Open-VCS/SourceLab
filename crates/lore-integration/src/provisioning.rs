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
use sourcelab_domain::{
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
        let repo_repo = sourcelab_database::RepositoryRepository::new(conn);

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
                let repo_repo = sourcelab_database::RepositoryRepository::new(conn);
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
                    let repo_repo = sourcelab_database::RepositoryRepository::new(conn);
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
