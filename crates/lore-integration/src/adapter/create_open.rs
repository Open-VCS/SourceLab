//! Repository creation and opening operations.

use sourcelab_domain::lore::{
    LoreIntegrationError, LoreRepositoryId, RepositoryHandle, RepositoryInfo, RepositoryLocation,
};
use tracing::warn;

use super::LoreCliAdapter;
use crate::events::ParsedEvents;

impl LoreCliAdapter {
    /// Creates a repository on the managed Lore server.
    ///
    /// Uses `lore create lore://host/sl-<storage-id>` in online mode, then
    /// parses the real Lore repository ID from the NDJSON response.
    pub(crate) async fn create_repository_impl(
        &self,
        location: RepositoryLocation,
    ) -> Result<RepositoryInfo, LoreIntegrationError> {
        let _permit = self
            .semaphore
            .acquire()
            .await
            .map_err(|_| LoreIntegrationError::RepositoryBusy)?;

        let repo_url = self.runner.config().remote_url(&location.remote_name);
        let workspace_path = self
            .runner
            .config()
            .workspace_path(&location.storage_id.to_string());

        tokio::fs::create_dir_all(&workspace_path)
            .await
            .map_err(|e| {
                warn!("Failed to create workspace dir: {e}");
                LoreIntegrationError::StorageFailure
            })?;

        let output = self
            .runner
            .run_online(
                &workspace_path,
                &["repository", "create", &repo_url],
                self.runner.config().create_timeout,
            )
            .await
            .map_err(Self::map_cli_error)?;

        let parsed = ParsedEvents::from_stdout(&output.stdout);
        Self::require_success(output.exit_code, &parsed)?;

        let create_data: crate::events::RepositoryCreateData =
            parsed.event_as("repositoryCreate").ok_or_else(|| {
                warn!("Missing repositoryCreate event");
                LoreIntegrationError::Internal
            })?;

        // Use the real Lore ID from the server response, not the SourceLab ID.
        let lore_id = LoreRepositoryId::new(create_data.id);

        let handle = RepositoryHandle {
            repository_id: lore_id.clone(),
        };
        self.registry.register(&handle, workspace_path).await;

        Ok(RepositoryInfo {
            handle,
            integration_version: self.version.full_version.clone(),
        })
    }

    /// Opens an existing repository by reattaching to the workspace cache.
    ///
    /// Verifies the repository is accessible via `repository dump`.
    pub(crate) async fn open_repository_impl(
        &self,
        location: RepositoryLocation,
    ) -> Result<RepositoryHandle, LoreIntegrationError> {
        let _permit = self
            .semaphore
            .acquire()
            .await
            .map_err(|_| LoreIntegrationError::RepositoryBusy)?;

        let workspace_path = self
            .runner
            .config()
            .workspace_path(&location.storage_id.to_string());

        let output = self
            .runner
            .run_offline(
                &workspace_path,
                &["repository", "dump"],
                self.runner.config().operation_timeout,
            )
            .await
            .map_err(Self::map_cli_error)?;

        let parsed = ParsedEvents::from_stdout(&output.stdout);
        Self::require_success(output.exit_code, &parsed)?;

        // Use the lore_repository_id from the location (provided by caller).
        let handle = RepositoryHandle {
            repository_id: LoreRepositoryId::new(location.storage_id.to_string()),
        };
        self.registry.register(&handle, workspace_path).await;

        Ok(handle)
    }
}

#[cfg(test)]
mod tests {
    use sourcelab_domain::lore::{RepositoryLocation, LoreRepositoryId};
    use sourcelab_domain::{RepositoryId, RepositoryStorageId};

    #[test]
    fn location_creation_with_all_fields() {
        let repo_id = RepositoryId::new();
        let storage_id = RepositoryStorageId::new();
        let location = RepositoryLocation {
            repository_id: repo_id,
            storage_id,
            remote_name: "owner/repo".to_string(),
            lore_repository_id: Some(LoreRepositoryId::new("lore-123".to_string())),
        };
        assert_eq!(location.remote_name, "owner/repo");
        assert_eq!(
            location.lore_repository_id.unwrap().as_str(),
            "lore-123"
        );
    }

    #[test]
    fn location_creation_without_lore_id() {
        let repo_id = RepositoryId::new();
        let storage_id = RepositoryStorageId::new();
        let location = RepositoryLocation {
            repository_id: repo_id,
            storage_id,
            remote_name: "owner/repo".to_string(),
            lore_repository_id: None,
        };
        assert!(location.lore_repository_id.is_none());
    }
}
