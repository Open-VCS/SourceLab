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
            .run(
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

    /// Delete is not reliably supported in offline mode because the lore CLI
    /// requires a relay/auth endpoint. Rather than fabricating a result or
    /// using a placeholder URL, we return `UnsupportedOperation` and leave
    /// filesystem cleanup to the caller (Todo 3 wiring).
    pub(crate) async fn delete_repository_impl(
        &self,
        _repository: RepositoryHandle,
    ) -> Result<(), LoreIntegrationError> {
        // Lore `repository delete` requires a relay URL derived from the
        // original create URL. We do not store the create URL in the
        // registry, and offline delete is not reliably supported.
        // Return a truthful typed result.
        warn!("repository delete is unsupported in offline mode");
        Err(LoreIntegrationError::UnsupportedOperation)
    }
}
