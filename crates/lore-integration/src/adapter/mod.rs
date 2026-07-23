//! Lore CLI adapter implementing `LoreRepositoryService`.
//!
//! Each method invokes the Lore binary via `CliRunner`, parses NDJSON events,
//! and maps them to domain types. Repository handles are resolved through the
//! trusted in-memory `RepositoryRegistry`.

mod browse;
mod create_open;
mod lifecycle;

use std::path::Path;
use std::sync::Arc;

use sourcelab_domain::lore::{LoreIntegrationError, LoreRepositoryService, RepositoryLocation};
use tokio::sync::Semaphore;
use tracing::{debug, warn};

use crate::config::LoreCliConfig;
use crate::events::ParsedEvents;
use crate::registry::RepositoryRegistry;
use crate::runner::{CliError, CliRunner};
use crate::version::LoreVersionInfo;

/// Maximum bytes allowed for file content retrieval (64 MiB).
const MAX_FILE_CONTENT_BYTES: usize = 64 * 1024 * 1024;

/// The Lore CLI adapter implementing `LoreRepositoryService`.
pub struct LoreCliAdapter {
    pub(crate) runner: CliRunner,
    pub(crate) registry: RepositoryRegistry,
    pub(crate) semaphore: Arc<Semaphore>,
    pub(crate) version: LoreVersionInfo,
}

impl LoreCliAdapter {
    /// Creates a new adapter after verifying the binary version.
    pub async fn new(config: LoreCliConfig) -> Result<Self, LoreIntegrationError> {
        let runner = CliRunner::new(config.clone());
        let version = Self::probe_version(&runner, &config).await?;
        debug!(version = %version.full_version, "Lore CLI adapter initialized");
        let semaphore = Arc::new(Semaphore::new(config.max_concurrent_ops));
        Ok(Self {
            runner,
            registry: RepositoryRegistry::new(),
            semaphore,
            version,
        })
    }

    /// Probes the binary version and checks compatibility.
    async fn probe_version(
        runner: &CliRunner,
        config: &LoreCliConfig,
    ) -> Result<LoreVersionInfo, LoreIntegrationError> {
        let output = runner
            .run_offline(
                Path::new("."),
                &["--version"],
                std::time::Duration::from_secs(5),
            )
            .await
            .map_err(|e| {
                warn!("Failed to probe lore version: {e}");
                LoreIntegrationError::IncompatibleVersion
            })?;
        let version_str = &output.stdout;
        let version = LoreVersionInfo::parse(version_str).map_err(|e| {
            warn!("Failed to parse lore version '{version_str}': {e}");
            LoreIntegrationError::IncompatibleVersion
        })?;
        if !version.is_compatible(&config.minimum_version) {
            warn!(
                detected = %version.full_version,
                minimum = %config.minimum_version,
                "Lore version is incompatible"
            );
            return Err(LoreIntegrationError::IncompatibleVersion);
        }
        Ok(version)
    }

    /// Returns the detected Lore version.
    #[must_use]
    pub fn version(&self) -> &LoreVersionInfo {
        &self.version
    }

    /// Returns the repository registry.
    #[must_use]
    pub fn registry(&self) -> &RepositoryRegistry {
        &self.registry
    }

    /// Returns the workspace path for a repository storage ID.
    #[must_use]
    pub fn workspace_path(&self, storage_id: &str) -> std::path::PathBuf {
        self.runner.config().workspace_path(storage_id)
    }

    /// Stage files in a repository workspace.
    ///
    /// # Errors
    ///
    /// Returns `Err` if the stage command fails.
    pub async fn stage_files(
        &self,
        workspace: &std::path::Path,
        paths: &[&str],
    ) -> Result<(), LoreIntegrationError> {
        let mut args = vec!["stage"];
        args.extend(paths);
        let output = self
            .runner
            .run_offline(workspace, &args, self.runner.config().operation_timeout)
            .await
            .map_err(Self::map_cli_error)?;
        Self::require_success(output.exit_code, &ParsedEvents::from_stdout(&output.stdout))
    }

    /// Commit staged changes in a repository workspace.
    ///
    /// Returns the revision hash on success.
    ///
    /// # Errors
    ///
    /// Returns `Err` if the commit command fails.
    pub async fn commit(
        &self,
        workspace: &std::path::Path,
        message: &str,
    ) -> Result<String, LoreIntegrationError> {
        let args = vec!["commit", message];
        let output = self
            .runner
            .run_offline(workspace, &args, self.runner.config().operation_timeout)
            .await
            .map_err(Self::map_cli_error)?;
        let parsed = ParsedEvents::from_stdout(&output.stdout);
        Self::require_success(output.exit_code, &parsed)?;
        Ok(parsed
            .event_as::<crate::events::RevisionCommitRevisionData>("revisionCommitRevision")
            .map(|d| d.revision)
            .unwrap_or_default())
    }

    /// Push committed changes to the remote server.
    ///
    /// # Errors
    ///
    /// Returns `Err` if the push command fails.
    pub async fn push(&self, workspace: &std::path::Path) -> Result<(), LoreIntegrationError> {
        let args = vec!["push"];
        let output = self
            .runner
            .run_online(workspace, &args, self.runner.config().operation_timeout)
            .await
            .map_err(Self::map_cli_error)?;
        Self::require_success(output.exit_code, &ParsedEvents::from_stdout(&output.stdout))
    }
    /// Maps a CLI error to `LoreIntegrationError`.
    pub(crate) fn map_cli_error(err: CliError) -> LoreIntegrationError {
        match err {
            CliError::Timeout(d) => {
                warn!(timeout_secs = d.as_secs(), "Lore operation timed out");
                LoreIntegrationError::RepositoryBusy
            }
            CliError::Spawn(e) => {
                warn!("Failed to spawn lore binary: {e}");
                LoreIntegrationError::Internal
            }
            CliError::ReadOutput(e) => {
                warn!("Failed to read lore output: {e}");
                LoreIntegrationError::Internal
            }
            CliError::Wait(e) => {
                warn!("Failed waiting for lore process: {e}");
                LoreIntegrationError::Internal
            }
            CliError::OutputTooLarge(limit) => {
                warn!(limit, "Process output exceeded byte limit");
                LoreIntegrationError::ResourceLimitExceeded
            }
        }
    }

    /// Validates a command completed successfully via the FIRST complete event.
    pub(crate) fn require_success(
        exit_code: i32,
        parsed: &ParsedEvents,
    ) -> Result<(), LoreIntegrationError> {
        if exit_code == 2 {
            return Err(LoreIntegrationError::InvalidRepositoryPath);
        }
        let complete = parsed.command_complete().ok_or_else(|| {
            warn!("No complete event in lore output");
            LoreIntegrationError::Internal
        })?;
        if complete.status != 0 {
            warn!(
                status = complete.status,
                error = %complete.error.message,
                "Lore command failed"
            );
            return Err(Self::map_status(complete.status));
        }
        Ok(())
    }

    /// Maps a lore status code to a domain error.
    fn map_status(status: i32) -> LoreIntegrationError {
        match status {
            1 => LoreIntegrationError::InvalidRepositoryPath,
            2 | 3 => LoreIntegrationError::RepositoryNotFound,
            _ => LoreIntegrationError::Internal,
        }
    }
}

impl LoreRepositoryService for LoreCliAdapter {
    async fn create_repository(
        &self,
        location: RepositoryLocation,
    ) -> Result<sourcelab_domain::lore::RepositoryInfo, LoreIntegrationError> {
        self.create_repository_impl(location).await
    }

    async fn open_repository(
        &self,
        location: RepositoryLocation,
    ) -> Result<sourcelab_domain::lore::RepositoryHandle, LoreIntegrationError> {
        self.open_repository_impl(location).await
    }

    async fn validate_repository(
        &self,
        repository: sourcelab_domain::lore::RepositoryHandle,
    ) -> Result<(), LoreIntegrationError> {
        self.validate_repository_impl(repository).await
    }

    async fn history(
        &self,
        repository: sourcelab_domain::lore::RepositoryHandle,
        query: sourcelab_domain::lore::HistoryQuery,
    ) -> Result<sourcelab_domain::lore::HistoryPage, LoreIntegrationError> {
        self.history_impl(repository, query).await
    }

    async fn revision(
        &self,
        repository: sourcelab_domain::lore::RepositoryHandle,
        selector: sourcelab_domain::lore::RevisionSelector,
    ) -> Result<sourcelab_domain::lore::Revision, LoreIntegrationError> {
        self.revision_impl(repository, selector).await
    }

    async fn tree(
        &self,
        repository: sourcelab_domain::lore::RepositoryHandle,
        selector: sourcelab_domain::lore::RevisionSelector,
        path: sourcelab_domain::lore::RepositoryPath,
    ) -> Result<sourcelab_domain::lore::TreeListing, LoreIntegrationError> {
        self.tree_impl(repository, selector, path).await
    }

    async fn file(
        &self,
        repository: sourcelab_domain::lore::RepositoryHandle,
        selector: sourcelab_domain::lore::RevisionSelector,
        path: sourcelab_domain::lore::RepositoryPath,
    ) -> Result<sourcelab_domain::lore::FileContent, LoreIntegrationError> {
        self.file_impl(repository, selector, path).await
    }

    async fn compare(
        &self,
        _repository: sourcelab_domain::lore::RepositoryHandle,
        _base: sourcelab_domain::lore::RevisionSelector,
        _head: sourcelab_domain::lore::RevisionSelector,
    ) -> Result<sourcelab_domain::lore::ChangeSet, LoreIntegrationError> {
        Err(LoreIntegrationError::UnsupportedOperation)
    }

    async fn verify_integrity(
        &self,
        repository: sourcelab_domain::lore::RepositoryHandle,
    ) -> Result<(), LoreIntegrationError> {
        self.validate_repository_impl(repository).await
    }

    async fn delete_repository(
        &self,
        repository: sourcelab_domain::lore::RepositoryHandle,
    ) -> Result<(), LoreIntegrationError> {
        self.delete_repository_impl(repository).await
    }
}
