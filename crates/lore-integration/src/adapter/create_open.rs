//! Repository creation and opening operations.

use sourcelab_domain::lore::{
    LoreIntegrationError, LoreRepositoryId, RepositoryHandle, RepositoryInfo, RepositoryLocation,
};
use tracing::warn;

use super::LoreCliAdapter;
use crate::events::ParsedEvents;

impl LoreCliAdapter {
    pub(crate) async fn create_repository_impl(
        &self,
        location: RepositoryLocation,
    ) -> Result<RepositoryInfo, LoreIntegrationError> {
        let _permit = self
            .semaphore
            .acquire()
            .await
            .map_err(|_| LoreIntegrationError::RepositoryBusy)?;

        let repo_url = format!("lore://localhost/{}", location.repository_id.as_str());
        let storage_path = Self::resolve_path(self.runner.config(), &location);

        tokio::fs::create_dir_all(&storage_path)
            .await
            .map_err(|e| {
                warn!("Failed to create storage dir: {e}");
                LoreIntegrationError::StorageFailure
            })?;

        let output = self
            .runner
            .run(
                &storage_path,
                &["repository", "create", &repo_url],
                self.runner.config().create_timeout,
            )
            .await
            .map_err(Self::map_cli_error)?;

        let parsed = ParsedEvents::from_stdout(&output.stdout);
        Self::require_success(output.exit_code, &parsed)?;

        let _create_data: crate::events::RepositoryCreateData =
            parsed.event_as("repositoryCreate").ok_or_else(|| {
                warn!("Missing repositoryCreate event");
                LoreIntegrationError::Internal
            })?;

        let handle = RepositoryHandle {
            repository_id: LoreRepositoryId::new(location.repository_id.to_string()),
        };
        self.registry.register(&handle, storage_path).await;

        Ok(RepositoryInfo {
            handle,
            integration_version: self.version.full_version.clone(),
        })
    }

    pub(crate) async fn open_repository_impl(
        &self,
        location: RepositoryLocation,
    ) -> Result<RepositoryHandle, LoreIntegrationError> {
        let _permit = self
            .semaphore
            .acquire()
            .await
            .map_err(|_| LoreIntegrationError::RepositoryBusy)?;

        let storage_path = Self::resolve_path(self.runner.config(), &location);

        let output = self
            .runner
            .run(
                &storage_path,
                &["repository", "dump"],
                self.runner.config().operation_timeout,
            )
            .await
            .map_err(Self::map_cli_error)?;

        let parsed = ParsedEvents::from_stdout(&output.stdout);
        Self::require_success(output.exit_code, &parsed)?;

        let handle = RepositoryHandle {
            repository_id: LoreRepositoryId::new(location.repository_id.to_string()),
        };
        self.registry.register(&handle, storage_path).await;

        Ok(handle)
    }
}
