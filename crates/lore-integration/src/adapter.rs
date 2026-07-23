//! Lore CLI adapter implementing `LoreRepositoryService`.
//!
//! Each method invokes the Lore binary via `CliRunner`, parses NDJSON events,
//! and maps them to domain types. Repository handles are resolved through the
//! trusted in-memory `RepositoryRegistry`.

use std::path::{Path, PathBuf};
use std::sync::Arc;
use std::time::Duration;

use sourcelab_domain::lore::{
    ChangeSet, FileContent, HistoryPage, HistoryQuery, LoreIntegrationError, LoreRepositoryId,
    LoreRepositoryService, LoreRevisionId, RepositoryHandle, RepositoryInfo, RepositoryLocation,
    RepositoryPath, Revision, RevisionSelector, TreeEntry, TreeEntryKind, TreeListing,
};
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
    runner: CliRunner,
    registry: RepositoryRegistry,
    semaphore: Arc<Semaphore>,
    version: LoreVersionInfo,
}

impl LoreCliAdapter {
    /// Creates a new adapter after verifying the binary version.
    ///
    /// # Errors
    ///
    /// Returns `Err` if the binary cannot be located, the version cannot
    /// be parsed, or the version is incompatible.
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
            .run(Path::new("."), &["--version"], Duration::from_secs(5))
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

    /// Resolves a `RepositoryLocation` to a filesystem path using the config.
    fn resolve_path(config: &LoreCliConfig, location: &RepositoryLocation) -> PathBuf {
        config.repository_path(&location.storage_id.to_string())
    }

    /// Maps a CLI error to `LoreIntegrationError`.
    fn map_cli_error(err: CliError) -> LoreIntegrationError {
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
        }
    }

    /// Validates a command completed successfully and returns parsed events.
    fn require_success(exit_code: i32, parsed: &ParsedEvents) -> Result<(), LoreIntegrationError> {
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
            2 => LoreIntegrationError::RepositoryNotFound,
            3 => LoreIntegrationError::RepositoryNotFound,
            _ => LoreIntegrationError::Internal,
        }
    }
}

impl LoreRepositoryService for LoreCliAdapter {
    async fn create_repository(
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

        // Ensure the storage directory exists for create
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

    async fn open_repository(
        &self,
        location: RepositoryLocation,
    ) -> Result<RepositoryHandle, LoreIntegrationError> {
        let _permit = self
            .semaphore
            .acquire()
            .await
            .map_err(|_| LoreIntegrationError::RepositoryBusy)?;

        let storage_path = Self::resolve_path(self.runner.config(), &location);

        // Validate the repository exists by running dump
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

    async fn validate_repository(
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

    async fn history(
        &self,
        repository: RepositoryHandle,
        query: HistoryQuery,
    ) -> Result<HistoryPage, LoreIntegrationError> {
        let _permit = self
            .semaphore
            .acquire()
            .await
            .map_err(|_| LoreIntegrationError::RepositoryBusy)?;

        let repo_path = self.registry.resolve(&repository).await?;

        let limit_str = query.limit.to_string();
        let mut args = vec!["history"];
        if query.limit > 0 {
            args.push(&limit_str);
        }

        let output = self
            .runner
            .run(&repo_path, &args, self.runner.config().operation_timeout)
            .await
            .map_err(Self::map_cli_error)?;

        let parsed = ParsedEvents::from_stdout(&output.stdout);
        Self::require_success(output.exit_code, &parsed)?;

        let entries: Vec<crate::events::RevisionHistoryEntryData> = parsed
            .events_with_tag("revisionHistoryEntry")
            .iter()
            .filter_map(|e| serde_json::from_value(e.data.clone()).ok())
            .collect();

        let revisions: Vec<Revision> = entries
            .iter()
            .map(|e| Revision {
                id: LoreRevisionId::new(e.revision.clone()),
                summary: String::new(),
            })
            .collect();

        let next_cursor = if revisions.len() == query.limit as usize {
            revisions.last().map(|r| r.id.clone())
        } else {
            None
        };

        Ok(HistoryPage {
            revisions,
            next_cursor,
        })
    }

    async fn revision(
        &self,
        repository: RepositoryHandle,
        selector: RevisionSelector,
    ) -> Result<Revision, LoreIntegrationError> {
        let _permit = self
            .semaphore
            .acquire()
            .await
            .map_err(|_| LoreIntegrationError::RepositoryBusy)?;

        let repo_path = self.registry.resolve(&repository).await?;

        // Branch selectors: run dump without --revision (current state).
        // Revision selectors: pass the actual hash.
        let args = match &selector {
            RevisionSelector::Branch(_) => vec!["repository", "dump"],
            RevisionSelector::Revision(id) => {
                vec!["repository", "dump", "--revision", id.as_str()]
            }
        };

        let output = self
            .runner
            .run(&repo_path, &args, self.runner.config().operation_timeout)
            .await
            .map_err(Self::map_cli_error)?;

        let parsed = ParsedEvents::from_stdout(&output.stdout);
        Self::require_success(output.exit_code, &parsed)?;

        let dump_data: crate::events::RepositoryStateDumpData =
            parsed.event_as("repositoryStateDump").ok_or_else(|| {
                warn!("Missing repositoryStateDump event");
                LoreIntegrationError::Internal
            })?;

        Ok(Revision {
            id: LoreRevisionId::new(dump_data.revision),
            summary: String::new(),
        })
    }

    async fn tree(
        &self,
        repository: RepositoryHandle,
        selector: RevisionSelector,
        _path: RepositoryPath,
    ) -> Result<TreeListing, LoreIntegrationError> {
        let _permit = self
            .semaphore
            .acquire()
            .await
            .map_err(|_| LoreIntegrationError::RepositoryBusy)?;

        let repo_path = self.registry.resolve(&repository).await?;

        // Branch selectors: run dump without --revision (current state).
        // Revision selectors: pass the actual hash.
        let args = match &selector {
            RevisionSelector::Branch(_) => vec!["repository", "dump"],
            RevisionSelector::Revision(id) => {
                vec!["repository", "dump", "--revision", id.as_str()]
            }
        };

        let output = self
            .runner
            .run(&repo_path, &args, self.runner.config().operation_timeout)
            .await
            .map_err(Self::map_cli_error)?;

        let parsed = ParsedEvents::from_stdout(&output.stdout);
        Self::require_success(output.exit_code, &parsed)?;

        let nodes: Vec<crate::events::RepositoryStateDumpNodeData> = parsed
            .events_with_tag("repositoryStateDumpNode")
            .iter()
            .filter_map(|e| serde_json::from_value(e.data.clone()).ok())
            .collect();

        let entries: Vec<TreeEntry> = nodes
            .iter()
            .filter_map(|node| {
                let kind = if node.mode & 0o040000 != 0 {
                    TreeEntryKind::Directory
                } else {
                    TreeEntryKind::File
                };
                let path = RepositoryPath::parse(&node.name).ok()?;
                Some(TreeEntry { path, kind })
            })
            .collect();

        Ok(TreeListing { entries })
    }

    async fn file(
        &self,
        repository: RepositoryHandle,
        _selector: RevisionSelector,
        file_path: RepositoryPath,
    ) -> Result<FileContent, LoreIntegrationError> {
        let _permit = self
            .semaphore
            .acquire()
            .await
            .map_err(|_| LoreIntegrationError::RepositoryBusy)?;

        let repo_path = self.registry.resolve(&repository).await?;

        // Create a temporary output file within the repo directory.
        // The `file write --output` path must be relative to CWD (the repo root).
        let tmp_name = format!(".sourcelab-tmp-{}.txt", uuid::Uuid::new_v4());
        let output_abs = repo_path.join(&tmp_name);

        let result = async {
            let output = self
                .runner
                .run_cwd_only(
                    &repo_path,
                    &[
                        "file",
                        "write",
                        "--path",
                        file_path.as_str(),
                        "--output",
                        &tmp_name,
                    ],
                    self.runner.config().operation_timeout,
                )
                .await
                .map_err(Self::map_cli_error)?;

            let parsed = ParsedEvents::from_stdout(&output.stdout);
            Self::require_success(output.exit_code, &parsed)?;

            // Read the output file
            let bytes = tokio::fs::read(&output_abs).await.map_err(|e| {
                warn!("Failed to read output file: {e}");
                LoreIntegrationError::StorageFailure
            })?;

            Ok::<_, LoreIntegrationError>(bytes)
        }
        .await;

        // Always clean up the temp file
        let _ = tokio::fs::remove_file(&output_abs).await;

        let bytes = result?;
        if bytes.len() > MAX_FILE_CONTENT_BYTES {
            return Err(LoreIntegrationError::ResourceLimitExceeded);
        }

        let is_binary = bytes.contains(&0);
        Ok(FileContent { bytes, is_binary })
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
        repository: RepositoryHandle,
    ) -> Result<(), LoreIntegrationError> {
        self.validate_repository(repository).await
    }

    async fn delete_repository(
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
                &["repository", "delete", "lore://localhost/placeholder"],
                self.runner.config().operation_timeout,
            )
            .await
            .map_err(Self::map_cli_error)?;

        let parsed = ParsedEvents::from_stdout(&output.stdout);

        if output.exit_code == 0
            && let Some(complete) = parsed.command_complete()
            && complete.status == 0
        {
            self.registry.unregister(&repository).await;
            return Ok(());
        }

        Err(LoreIntegrationError::UnsupportedOperation)
    }
}
