//! Repository validation, verification, and deletion operations.

use sourcelab_domain::lore::{LoreIntegrationError, RepositoryHandle};
use tracing::warn;

use super::LoreCliAdapter;
use crate::events::ParsedEvents;

impl LoreCliAdapter {
    pub(crate) async fn validate_repository_impl(
        &self,
        repository: RepositoryHandle,
    ) -> Result<(), LoreIntegrationError> {
        let _permit = self
            .semaphore
            .acquire()
            .await
            .map_err(|_| LoreIntegrationError::RepositoryBusy)?;

        let repo_path = self.registry.resolve(&repository).await?;

        let output = self
            .runner
            .run_offline(
                &repo_path,
                &["repository", "verify"],
                self.runner.config().verify_timeout,
            )
            .await
            .map_err(Self::map_cli_error)?;

        let parsed = ParsedEvents::from_stdout(&output.stdout);
        Self::require_success(output.exit_code, &parsed)?;
        Ok(())
    }

    /// Delete is not supported by the managed server contract without a relay
    /// endpoint. Rather than fabricating a result, we return a truthful typed
    /// error.
    pub(crate) async fn delete_repository_impl(
        &self,
        _repository: RepositoryHandle,
    ) -> Result<(), LoreIntegrationError> {
        warn!("repository delete is unsupported by the managed server contract");
        Err(LoreIntegrationError::UnsupportedOperation)
    }
}
