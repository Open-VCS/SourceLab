//! Lore CLI adapter implementing `LoreRepositoryService`.
//!
//! Each method invokes the Lore binary via `CliRunner`, parses NDJSON events,
//! and maps them to domain types. Repository handles are resolved through the
//! trusted in-memory `RepositoryRegistry`.

mod browse;
mod create_open;
mod lifecycle;

use std::collections::HashMap;
use std::path::Path;
use std::sync::Arc;
use std::sync::Mutex;
use std::time::Instant;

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

/// Per-repository state for coordinating sync freshness.
struct RepoSyncState {
    /// Timestamp of the last successful `lore sync`. `None` = never synced.
    last_synced: Mutex<Option<Instant>>,
    /// Per-repo mutex ensuring only one sync runs at a time.
    sync_lock: tokio::sync::Mutex<()>,
}

/// The Lore CLI adapter implementing `LoreRepositoryService`.
pub struct LoreCliAdapter {
    pub(crate) runner: CliRunner,
    pub(crate) registry: RepositoryRegistry,
    pub(crate) semaphore: Arc<Semaphore>,
    pub(crate) version: LoreVersionInfo,
    /// Per-repository sync coordination keyed by storage ID.
    sync_states: Mutex<HashMap<String, Arc<RepoSyncState>>>,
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
            sync_states: Mutex::new(HashMap::new()),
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

    /// Returns the canonical remote URL for a repository remote name.
    ///
    /// Format: `lore://127.0.0.1:<port>/<remote-name>`
    #[must_use]
    pub fn remote_url(&self, remote_name: &str) -> String {
        self.runner.config().remote_url(remote_name)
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

    /// Ensures the repository workspace is fresh by syncing from the managed
    /// Lore server if the configured freshness window has elapsed.
    ///
    /// Uses a per-repository lock so concurrent requests share one sync.
    /// Returns `RepositoryBusy` on sync failure when no prior sync exists
    /// (so the caller never serves stale data for an empty cache).
    pub(crate) async fn ensure_fresh(
        &self,
        repo_path: &Path,
        storage_key: &str,
    ) -> Result<(), LoreIntegrationError> {
        let freshness = match self.runner.config().sync_freshness {
            None => return Ok(()),
            Some(f) => f,
        };

        // Get or create per-repo state.
        let state = {
            let mut map = self.sync_states.lock().unwrap();
            map.entry(storage_key.to_string())
                .or_insert_with(|| {
                    Arc::new(RepoSyncState {
                        last_synced: Mutex::new(None),
                        sync_lock: tokio::sync::Mutex::new(()),
                    })
                })
                .clone()
        };

        // Fast path: check freshness without async lock.
        {
            let last = state.last_synced.lock().unwrap();
            if let Some(t) = *last
                && t.elapsed() < freshness
            {
                return Ok(());
            }
        }

        // Stale or never synced — acquire the per-repo lock.
        let _guard = state.sync_lock.lock().await;

        // Double-check after acquiring lock (another task may have synced).
        let already_fresh = {
            let last = state.last_synced.lock().unwrap();
            last.is_some_and(|t| t.elapsed() < freshness)
        };
        if already_fresh {
            return Ok(());
        }

        // Actually sync.
        let was_never_synced = state.last_synced.lock().unwrap().is_none();
        match self
            .runner
            .run_online(repo_path, &["sync"], self.runner.config().operation_timeout)
            .await
        {
            Ok(output) => {
                let parsed = ParsedEvents::from_stdout(&output.stdout);
                if let Err(e) = Self::require_success(output.exit_code, &parsed) {
                    if was_never_synced {
                        return Err(e);
                    }
                    warn!(error = %e, "sync failed, serving stale workspace");
                } else {
                    state.last_synced.lock().unwrap().replace(Instant::now());
                }
            }
            Err(e) => {
                if was_never_synced {
                    warn!("sync failed on never-synced workspace: {e}");
                    return Err(LoreIntegrationError::RepositoryBusy);
                }
                warn!(error = %e, "sync failed, serving stale workspace");
            }
        }
        Ok(())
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

#[cfg(test)]
mod tests {
    use super::*;
    use std::time::Duration;
    use crate::events::ParsedEvents;
    use crate::runner::CliError;

    #[test]
    fn test_max_file_content_bytes() {
        assert_eq!(MAX_FILE_CONTENT_BYTES, 64 * 1024 * 1024);
    }

    #[test]
    fn test_map_cli_error_timeout() {
        let err = CliError::Timeout(Duration::from_secs(30));
        let mapped = LoreCliAdapter::map_cli_error(err);
        assert!(matches!(mapped, LoreIntegrationError::RepositoryBusy));
    }

    #[test]
    fn test_map_cli_error_spawn() {
        let io_err = std::io::Error::new(std::io::ErrorKind::NotFound, "not found");
        let err = CliError::Spawn(io_err);
        let mapped = LoreCliAdapter::map_cli_error(err);
        assert!(matches!(mapped, LoreIntegrationError::Internal));
    }

    #[test]
    fn test_map_cli_error_read_output() {
        let err = CliError::ReadOutput("failed to read".to_string());
        let mapped = LoreCliAdapter::map_cli_error(err);
        assert!(matches!(mapped, LoreIntegrationError::Internal));
    }

    #[test]
    fn test_map_cli_error_wait() {
        let err = CliError::Wait("process crashed".to_string());
        let mapped = LoreCliAdapter::map_cli_error(err);
        assert!(matches!(mapped, LoreIntegrationError::Internal));
    }

    #[test]
    fn test_map_cli_error_output_too_large() {
        let err = CliError::OutputTooLarge(1024);
        let mapped = LoreCliAdapter::map_cli_error(err);
        assert!(matches!(mapped, LoreIntegrationError::ResourceLimitExceeded));
    }

    #[test]
    fn test_require_success_ok() {
        let stdout = r#"{"tagName":"complete","data":{"status":0,"error":{"errorCode":0,"message":""}}}"#;
        let parsed = ParsedEvents::from_stdout(stdout);
        assert!(LoreCliAdapter::require_success(0, &parsed).is_ok());
    }

    #[test]
    fn test_require_success_exit_code_2() {
        let stdout = r#"{"tagName":"complete","data":{"status":0,"error":{"errorCode":0,"message":""}}}"#;
        let parsed = ParsedEvents::from_stdout(stdout);
        let result = LoreCliAdapter::require_success(2, &parsed);
        assert!(result.is_err());
        assert!(matches!(result, Err(LoreIntegrationError::InvalidRepositoryPath)));
    }

    #[test]
    fn test_require_success_no_complete() {
        let stdout = r#"{"tagName":"repositoryCreate","data":{"id":"test","name":"test","path":"/tmp"}}"#;
        let parsed = ParsedEvents::from_stdout(stdout);
        let result = LoreCliAdapter::require_success(0, &parsed);
        assert!(matches!(result, Err(LoreIntegrationError::Internal)));
    }

    #[test]
    fn test_require_success_failed_status_1() {
        let stdout = r#"{"tagName":"complete","data":{"status":1,"error":{"errorCode":1,"message":"not found"}}}"#;
        let parsed = ParsedEvents::from_stdout(stdout);
        let result = LoreCliAdapter::require_success(1, &parsed);
        assert!(matches!(result, Err(LoreIntegrationError::InvalidRepositoryPath)));
    }

    #[test]
    fn test_require_success_failed_status_2() {
        let stdout = r#"{"tagName":"complete","data":{"status":2,"error":{"errorCode":2,"message":"not found"}}}"#;
        let parsed = ParsedEvents::from_stdout(stdout);
        let result = LoreCliAdapter::require_success(1, &parsed);
        assert!(matches!(result, Err(LoreIntegrationError::RepositoryNotFound)));
    }

    #[test]
    fn test_require_success_failed_status_3() {
        let stdout = r#"{"tagName":"complete","data":{"status":3,"error":{"errorCode":3,"message":"not found"}}}"#;
        let parsed = ParsedEvents::from_stdout(stdout);
        let result = LoreCliAdapter::require_success(1, &parsed);
        assert!(matches!(result, Err(LoreIntegrationError::RepositoryNotFound)));
    }

    #[test]
    fn test_require_success_failed_status_unknown() {
        let stdout = r#"{"tagName":"complete","data":{"status":99,"error":{"errorCode":99,"message":"unknown"}}}"#;
        let parsed = ParsedEvents::from_stdout(stdout);
        let result = LoreCliAdapter::require_success(1, &parsed);
        assert!(matches!(result, Err(LoreIntegrationError::Internal)));
    }

    #[test]
    fn test_map_status_invalid_path() {
        assert!(matches!(
            LoreCliAdapter::map_status(1),
            LoreIntegrationError::InvalidRepositoryPath
        ));
    }

    #[test]
    fn test_map_status_repository_not_found() {
        assert!(matches!(
            LoreCliAdapter::map_status(2),
            LoreIntegrationError::RepositoryNotFound
        ));
        assert!(matches!(
            LoreCliAdapter::map_status(3),
            LoreIntegrationError::RepositoryNotFound
        ));
    }

    #[test]
    fn test_map_status_internal_for_unknown() {
        assert!(matches!(
            LoreCliAdapter::map_status(0),
            LoreIntegrationError::Internal
        ));
        assert!(matches!(
            LoreCliAdapter::map_status(99),
            LoreIntegrationError::Internal
        ));
    }

    fn make_test_adapter() -> LoreCliAdapter {
        let config = crate::config::LoreCliConfig::new(std::path::PathBuf::from("/usr/bin/lore"));
        LoreCliAdapter {
            runner: crate::runner::CliRunner::new(config),
            registry: crate::registry::RepositoryRegistry::new(),
            semaphore: Arc::new(Semaphore::new(4)),
            version: LoreVersionInfo::parse("0.8.5").unwrap(),
            sync_states: Mutex::new(HashMap::new()),
        }
    }

    #[test]
    fn test_adapter_version_accessor() {
        let adapter = make_test_adapter();
        assert_eq!(adapter.version().major, 0);
        assert_eq!(adapter.version().minor, 8);
    }

    #[test]
    fn test_adapter_registry_accessor() {
        let adapter = make_test_adapter();
        let _reg = adapter.registry();
        // Just verify it returns a registry - can't assert is_empty since it's async
    }

    #[test]
    fn test_adapter_workspace_path() {
        let adapter = make_test_adapter();
        let path = adapter.workspace_path("abc-123");
        assert_eq!(path, std::path::PathBuf::from("./abc-123"));
    }

    #[test]
    fn test_adapter_remote_url() {
        let adapter = make_test_adapter();
        let url = adapter.remote_url("testuser/test-repo");
        assert!(url.starts_with("lore://"));
        assert!(url.contains("testuser/test-repo"));
    }

    #[tokio::test]
    async fn test_delete_repository_returns_unsupported() {
        let adapter = make_test_adapter();
        let handle = sourcelab_domain::lore::RepositoryHandle {
            repository_id: sourcelab_domain::lore::LoreRepositoryId::new("test".to_string()),
        };
        let result = adapter.delete_repository_impl(handle).await;
        assert!(matches!(result, Err(LoreIntegrationError::UnsupportedOperation)));
    }

    #[tokio::test]
    async fn test_ensure_fresh_sync_disabled() {
        // When sync_freshness is None, ensure_fresh returns Ok immediately
        let mut config = crate::config::LoreCliConfig::new(std::path::PathBuf::from("/usr/bin/lore"));
        config.sync_freshness = None;
        let adapter = LoreCliAdapter {
            runner: crate::runner::CliRunner::new(config),
            registry: crate::registry::RepositoryRegistry::new(),
            semaphore: Arc::new(Semaphore::new(4)),
            version: LoreVersionInfo::parse("0.8.5").unwrap(),
            sync_states: Mutex::new(HashMap::new()),
        };
        let result = adapter.ensure_fresh(std::path::Path::new("/tmp"), "test-key").await;
        assert!(result.is_ok());
    }

    #[tokio::test]
    async fn test_adapter_ensure_fresh_with_sync_enabled_and_no_binary() {
        // With sync enabled but no binary available, ensure_fresh on a never-synced
        // workspace should return RepositoryBusy
        let config = crate::config::LoreCliConfig::new(std::path::PathBuf::from("/nonexistent-binary"));
        let adapter = LoreCliAdapter {
            runner: crate::runner::CliRunner::new(config),
            registry: crate::registry::RepositoryRegistry::new(),
            semaphore: Arc::new(Semaphore::new(4)),
            version: LoreVersionInfo::parse("0.8.5").unwrap(),
            sync_states: Mutex::new(HashMap::new()),
        };
        let result = adapter.ensure_fresh(std::path::Path::new("/tmp"), "fresh-key").await;
        // Should get RepositoryBusy since binary doesn't exist and was never synced
        assert!(matches!(result, Err(LoreIntegrationError::RepositoryBusy)));

    }
    #[tokio::test]
    async fn test_ensure_fresh_with_sync_enabled_and_true_binary() {
        // With sync enabled and /bin/true, run_online succeeds but require_success
        // fails because there's no NDJSON output. Returns Internal for never-synced.
        let config = crate::config::LoreCliConfig::new(std::path::PathBuf::from("/bin/true"));
        let adapter = LoreCliAdapter {
            runner: crate::runner::CliRunner::new(config),
            registry: crate::registry::RepositoryRegistry::new(),
            semaphore: Arc::new(Semaphore::new(4)),
            version: LoreVersionInfo::parse("0.8.5").unwrap(),
            sync_states: Mutex::new(HashMap::new()),
        };
        let result = adapter.ensure_fresh(std::path::Path::new("/tmp"), "sync-key-true").await;
        // Binary runs but no NDJSON → require_success → Internal error on never-synced
        assert!(matches!(result, Err(LoreIntegrationError::Internal)));
    }

    #[tokio::test]
    async fn test_ensure_fresh_previously_synced_serves_stale() {
        // When a workspace was previously synced but now the sync fails,
        // ensure_fresh should serve stale data (return Ok) instead of erroring.
        let config = crate::config::LoreCliConfig::new(std::path::PathBuf::from("/bin/true"));
        let adapter = LoreCliAdapter {
            runner: crate::runner::CliRunner::new(config),
            registry: crate::registry::RepositoryRegistry::new(),
            semaphore: Arc::new(Semaphore::new(4)),
            version: LoreVersionInfo::parse("0.8.5").unwrap(),
            sync_states: Mutex::new(HashMap::new()),
        };
        // Simulate a previously-synced state by setting last_synced to a past time
        let _state = {
            let mut map = adapter.sync_states.lock().unwrap();
            map.entry("stale-key".to_string()).or_insert_with(|| {
                Arc::new(RepoSyncState {
                    last_synced: Mutex::new(Some(Instant::now() - Duration::from_secs(120))),
                    sync_lock: tokio::sync::Mutex::new(()),
                })
            }).clone()
        };
        // Now call ensure_fresh - the sync will fail (no NDJSON from /bin/true)
        // but since was_never_synced=false, it should serve stale (return Ok)
        let result = adapter.ensure_fresh(std::path::Path::new("/tmp"), "stale-key").await;
        assert!(result.is_ok(), "expected Ok (stale), got {:?}", result);
    }

    #[tokio::test]
    async fn test_stage_files_with_true_binary() {
        // /bin/true exits 0 but produces no NDJSON output → require_success returns Internal
        let config = crate::config::LoreCliConfig::new(std::path::PathBuf::from("/bin/true"));
        let adapter = LoreCliAdapter {
            runner: crate::runner::CliRunner::new(config),
            registry: crate::registry::RepositoryRegistry::new(),
            semaphore: Arc::new(Semaphore::new(4)),
            version: LoreVersionInfo::parse("0.8.5").unwrap(),
            sync_states: Mutex::new(HashMap::new()),
        };
        let result = adapter.stage_files(std::path::Path::new("/tmp"), &["file.txt"]).await;
        // No NDJSON → Internal error
        assert!(matches!(result, Err(LoreIntegrationError::Internal)));
    }

    #[tokio::test]
    async fn test_commit_with_true_binary() {
        let config = crate::config::LoreCliConfig::new(std::path::PathBuf::from("/bin/true"));
        let adapter = LoreCliAdapter {
            runner: crate::runner::CliRunner::new(config),
            registry: crate::registry::RepositoryRegistry::new(),
            semaphore: Arc::new(Semaphore::new(4)),
            version: LoreVersionInfo::parse("0.8.5").unwrap(),
            sync_states: Mutex::new(HashMap::new()),
        };
        let result = adapter.commit(std::path::Path::new("/tmp"), "test message").await;
        assert!(matches!(result, Err(LoreIntegrationError::Internal)));
    }

    #[tokio::test]
    async fn test_push_with_true_binary() {
        let config = crate::config::LoreCliConfig::new(std::path::PathBuf::from("/bin/true"));
        let adapter = LoreCliAdapter {
            runner: crate::runner::CliRunner::new(config),
            registry: crate::registry::RepositoryRegistry::new(),
            semaphore: Arc::new(Semaphore::new(4)),
            version: LoreVersionInfo::parse("0.8.5").unwrap(),
            sync_states: Mutex::new(HashMap::new()),
        };
        let result = adapter.push(std::path::Path::new("/tmp")).await;
        assert!(matches!(result, Err(LoreIntegrationError::Internal)));
    }

    #[tokio::test]
    async fn test_tree_impl_unregistered_handle() {
        let adapter = make_test_adapter();
        let handle = sourcelab_domain::lore::RepositoryHandle {
            repository_id: sourcelab_domain::lore::LoreRepositoryId::new("unreg-tree".to_string()),
        };
        let selector = sourcelab_domain::lore::RevisionSelector::Branch("main".to_string());
        let path = sourcelab_domain::lore::RepositoryPath::root();
        let result = adapter.tree_impl(handle, selector, path).await;
        assert!(matches!(result, Err(LoreIntegrationError::RepositoryNotFound)));
    }

    #[tokio::test]
    async fn test_file_impl_unregistered_handle() {
        let adapter = make_test_adapter();
        let handle = sourcelab_domain::lore::RepositoryHandle {
            repository_id: sourcelab_domain::lore::LoreRepositoryId::new("unreg-file".to_string()),
        };
        let selector = sourcelab_domain::lore::RevisionSelector::Branch("main".to_string());
        let path = sourcelab_domain::lore::RepositoryPath::root();
        let result = adapter.file_impl(handle, selector, path).await;
        assert!(matches!(result, Err(LoreIntegrationError::RepositoryNotFound)));
    }

    #[tokio::test]
    async fn test_history_impl_unregistered_handle() {
        let adapter = make_test_adapter();
        let handle = sourcelab_domain::lore::RepositoryHandle {
            repository_id: sourcelab_domain::lore::LoreRepositoryId::new("unreg-hist".to_string()),
        };
        let query = sourcelab_domain::lore::HistoryQuery {
            limit: 10,
            cursor: None,
        };
        let result = adapter.history_impl(handle, query).await;
        assert!(matches!(result, Err(LoreIntegrationError::RepositoryNotFound)));
    }

    #[tokio::test]
    async fn test_revision_impl_unregistered_handle() {
        let adapter = make_test_adapter();
        let handle = sourcelab_domain::lore::RepositoryHandle {
            repository_id: sourcelab_domain::lore::LoreRepositoryId::new("unreg-rev".to_string()),
        };
        let selector = sourcelab_domain::lore::RevisionSelector::Branch("main".to_string());
        let result = adapter.revision_impl(handle, selector).await;
        assert!(matches!(result, Err(LoreIntegrationError::RepositoryNotFound)));
    }

    #[tokio::test]
    async fn test_validate_repository_impl_unregistered() {
        let adapter = make_test_adapter();
        let handle = sourcelab_domain::lore::RepositoryHandle {
            repository_id: sourcelab_domain::lore::LoreRepositoryId::new("unreg-val".to_string()),
        };
        let result = adapter.validate_repository_impl(handle).await;
        assert!(matches!(result, Err(LoreIntegrationError::RepositoryNotFound)));
    }

    #[tokio::test]
    async fn test_create_repository_impl_with_true_binary() {
        // create_repository_impl uses the runner in online mode
        // With /bin/true it gets exit 0 but no NDJSON → Internal
        let config = crate::config::LoreCliConfig::new(std::path::PathBuf::from("/bin/true"));
        let adapter = LoreCliAdapter {
            runner: crate::runner::CliRunner::new(config),
            registry: crate::registry::RepositoryRegistry::new(),
            semaphore: Arc::new(Semaphore::new(4)),
            version: LoreVersionInfo::parse("0.8.5").unwrap(),
            sync_states: Mutex::new(HashMap::new()),
        };
        let location = sourcelab_domain::lore::RepositoryLocation {
            repository_id: sourcelab_domain::RepositoryId::new(),
            storage_id: sourcelab_domain::RepositoryStorageId::new(),
            remote_name: "test/repo".to_string(),
            lore_repository_id: None,
        };
        let result = adapter.create_repository_impl(location).await;
        // Should fail because /bin/true doesn't produce NDJSON
        assert!(result.is_err());
    }

    #[tokio::test]
    async fn test_open_repository_impl_with_true_binary() {
        let config = crate::config::LoreCliConfig::new(std::path::PathBuf::from("/bin/true"));
        let adapter = LoreCliAdapter {
            runner: crate::runner::CliRunner::new(config),
            registry: crate::registry::RepositoryRegistry::new(),
            semaphore: Arc::new(Semaphore::new(4)),
            version: LoreVersionInfo::parse("0.8.5").unwrap(),
            sync_states: Mutex::new(HashMap::new()),
        };
        let location = sourcelab_domain::lore::RepositoryLocation {
            repository_id: sourcelab_domain::RepositoryId::new(),
            storage_id: sourcelab_domain::RepositoryStorageId::new(),
            remote_name: "test/repo".to_string(),
            lore_repository_id: None,
        };
        let result = adapter.open_repository_impl(location).await;
        // /bin/true exits 0 but no NDJSON → Internal
        assert!(matches!(result, Err(LoreIntegrationError::Internal)));
    }

    #[tokio::test]
    async fn test_validate_repository_impl_with_registered_handle() {
        // Register a handle with the adapter, then validate
        let config = crate::config::LoreCliConfig::new(std::path::PathBuf::from("/bin/true"));
        let adapter = LoreCliAdapter {
            runner: crate::runner::CliRunner::new(config),
            registry: crate::registry::RepositoryRegistry::new(),
            semaphore: Arc::new(Semaphore::new(4)),
            version: LoreVersionInfo::parse("0.8.5").unwrap(),
            sync_states: Mutex::new(HashMap::new()),
        };
        let handle = sourcelab_domain::lore::RepositoryHandle {
            repository_id: sourcelab_domain::lore::LoreRepositoryId::new("validate-me".to_string()),
        };
        adapter.registry.register(&handle, std::path::PathBuf::from("/tmp")).await;
        let result = adapter.validate_repository_impl(handle).await;
        // /bin/true exits 0 but no NDJSON → Internal
        assert!(matches!(result, Err(LoreIntegrationError::Internal)));
    }

    #[tokio::test]
    async fn test_tree_impl_with_registered_handle_and_true_binary() {
        let mut config = crate::config::LoreCliConfig::new(std::path::PathBuf::from("/bin/true"));
        config.sync_freshness = None;
        let adapter = LoreCliAdapter {
            runner: crate::runner::CliRunner::new(config),
            registry: crate::registry::RepositoryRegistry::new(),
            semaphore: Arc::new(Semaphore::new(4)),
            version: LoreVersionInfo::parse("0.8.5").unwrap(),
            sync_states: Mutex::new(HashMap::new()),
        };
        let handle = sourcelab_domain::lore::RepositoryHandle {
            repository_id: sourcelab_domain::lore::LoreRepositoryId::new("tree-test".to_string()),
        };
        adapter.registry.register(&handle, std::path::PathBuf::from("/tmp")).await;
        let selector = sourcelab_domain::lore::RevisionSelector::Branch("main".to_string());
        let path = sourcelab_domain::lore::RepositoryPath::root();
        let result = adapter.tree_impl(handle, selector, path).await;
        assert!(matches!(result, Err(LoreIntegrationError::Internal)));
    }

    #[tokio::test]
    async fn test_history_impl_with_registered_handle_and_true_binary() {
        let mut config = crate::config::LoreCliConfig::new(std::path::PathBuf::from("/bin/true"));
        config.sync_freshness = None;
        let adapter = LoreCliAdapter {
            runner: crate::runner::CliRunner::new(config),
            registry: crate::registry::RepositoryRegistry::new(),
            semaphore: Arc::new(Semaphore::new(4)),
            version: LoreVersionInfo::parse("0.8.5").unwrap(),
            sync_states: Mutex::new(HashMap::new()),
        };
        let handle = sourcelab_domain::lore::RepositoryHandle {
            repository_id: sourcelab_domain::lore::LoreRepositoryId::new("hist-test".to_string()),
        };
        adapter.registry.register(&handle, std::path::PathBuf::from("/tmp")).await;
        let query = sourcelab_domain::lore::HistoryQuery {
            limit: 10,
            cursor: None,
        };
        let result = adapter.history_impl(handle, query).await;
        assert!(matches!(result, Err(LoreIntegrationError::Internal)));
    }

    #[tokio::test]
    async fn test_history_impl_with_cursor_returns_unsupported() {
        let mut config = crate::config::LoreCliConfig::new(std::path::PathBuf::from("/bin/true"));
        config.sync_freshness = None;
        let adapter = LoreCliAdapter {
            runner: crate::runner::CliRunner::new(config),
            registry: crate::registry::RepositoryRegistry::new(),
            semaphore: Arc::new(Semaphore::new(4)),
            version: LoreVersionInfo::parse("0.8.5").unwrap(),
            sync_states: Mutex::new(HashMap::new()),
        };
        let handle = sourcelab_domain::lore::RepositoryHandle {
            repository_id: sourcelab_domain::lore::LoreRepositoryId::new("cursor-test".to_string()),
        };
        adapter.registry.register(&handle, std::path::PathBuf::from("/tmp")).await;
        let query = sourcelab_domain::lore::HistoryQuery {
            limit: 10,
            cursor: Some(sourcelab_domain::lore::LoreRevisionId::new("abc".to_string())),
        };
        let result = adapter.history_impl(handle, query).await;
        assert!(matches!(result, Err(LoreIntegrationError::UnsupportedOperation)));
    }
    #[tokio::test]
    async fn test_revision_impl_with_registered_handle_and_true_binary() {
        let mut config = crate::config::LoreCliConfig::new(std::path::PathBuf::from("/bin/true"));
        config.sync_freshness = None;
        let adapter = LoreCliAdapter {
            runner: crate::runner::CliRunner::new(config),
            registry: crate::registry::RepositoryRegistry::new(),
            semaphore: Arc::new(Semaphore::new(4)),
            version: LoreVersionInfo::parse("0.8.5").unwrap(),
            sync_states: Mutex::new(HashMap::new()),
        };
        let handle = sourcelab_domain::lore::RepositoryHandle {
            repository_id: sourcelab_domain::lore::LoreRepositoryId::new("rev-test".to_string()),
        };
        adapter.registry.register(&handle, std::path::PathBuf::from("/tmp")).await;
        let selector = sourcelab_domain::lore::RevisionSelector::Branch("main".to_string());
        let result = adapter.revision_impl(handle, selector).await;
        assert!(matches!(result, Err(LoreIntegrationError::Internal)));
    }

    /// Creates a test adapter with a shell script that produces valid NDJSON.
    /// The script echoes two NDJSON lines: a complete with status=0 and a dump node.
    async fn make_ndjson_adapter() -> (LoreCliAdapter, tempfile::TempDir) {
        let dir = tempfile::tempdir().unwrap();
        let script = dir.path().join("lore-test.sh");
        // Script outputs NDJSON: first a complete event, then a dump node event
        let ndjson = "{\"tagName\":\"complete\",\"data\":{\"status\":0,\"error\":{\"errorCode\":0,\"message\":\"\"}}}";
        let ndjson_node = "{\"tagName\":\"repositoryStateDumpNode\",\"data\":{\"name\":\"file.txt\",\"id\":1,\"parent\":0,\"sibling\":0,\"mode\":33188,\"size\":100,\"flags\":0,\"typeData\":\"file\"}}";
        let ndjson_dump = "{\"tagName\":\"repositoryStateDump\",\"data\":{\"revisionNumber\":42,\"revision\":\"abc123\",\"treeHash\":\"def456\",\"treeSize\":100}}";
        let content = format!("#!/bin/sh\necho '{}'\necho '{}'\necho '{}'", ndjson, ndjson_node, ndjson_dump);
        std::fs::write(&script, &content).unwrap();
        std::fs::set_permissions(&script, std::os::unix::fs::PermissionsExt::from_mode(0o755)).unwrap();

        let mut config = crate::config::LoreCliConfig::new(script);
        config.sync_freshness = None;
        let adapter = LoreCliAdapter {
            runner: crate::runner::CliRunner::new(config),
            registry: crate::registry::RepositoryRegistry::new(),
            semaphore: Arc::new(Semaphore::new(4)),
            version: LoreVersionInfo::parse("0.8.5").unwrap(),
            sync_states: Mutex::new(HashMap::new()),
        };
        (adapter, dir)
    }

    #[tokio::test]
    async fn test_tree_impl_with_ndjson_script() {
        let (adapter, _dir) = make_ndjson_adapter().await;
        let handle = sourcelab_domain::lore::RepositoryHandle {
            repository_id: sourcelab_domain::lore::LoreRepositoryId::new("ndjson-tree".to_string()),
        };
        adapter.registry.register(&handle, std::path::PathBuf::from("/tmp")).await;
        let selector = sourcelab_domain::lore::RevisionSelector::Branch("main".to_string());
        let path = sourcelab_domain::lore::RepositoryPath::root();
        let result = adapter.tree_impl(handle, selector, path).await;
        assert!(result.is_ok(), "expected Ok, got {:?}", result);
        let listing = result.unwrap();
        // Should have parsed the dump node into a tree entry
        assert!(!listing.entries.is_empty(), "expected at least one entry");
        assert_eq!(listing.entries[0].path.as_str(), "file.txt");
    }

    #[tokio::test]
    async fn test_revision_impl_with_ndjson_script() {
        let (adapter, _dir) = make_ndjson_adapter().await;
        let handle = sourcelab_domain::lore::RepositoryHandle {
            repository_id: sourcelab_domain::lore::LoreRepositoryId::new("ndjson-rev".to_string()),
        };
        adapter.registry.register(&handle, std::path::PathBuf::from("/tmp")).await;
        let selector = sourcelab_domain::lore::RevisionSelector::Branch("main".to_string());
        let result = adapter.revision_impl(handle, selector).await;
        assert!(result.is_ok(), "expected Ok, got {:?}", result);
        let revision = result.unwrap();
        assert_eq!(revision.id.as_str(), "abc123");
    }

    /// Creates an adapter with a script that outputs the given NDJSON lines.
    async fn make_custom_ndjson_adapter(lines: &[&str]) -> (LoreCliAdapter, tempfile::TempDir) {
        let dir = tempfile::tempdir().unwrap();
        let script = dir.path().join("lore-custom.sh");
        let content = format!("#!/bin/sh\n{}", lines.iter().map(|l| format!("echo '{}'", l)).collect::<Vec<_>>().join("\n"));
        std::fs::write(&script, &content).unwrap();
        std::fs::set_permissions(&script, std::os::unix::fs::PermissionsExt::from_mode(0o755)).unwrap();
        let mut config = crate::config::LoreCliConfig::new(script);
        config.sync_freshness = None;
        let adapter = LoreCliAdapter {
            runner: crate::runner::CliRunner::new(config),
            registry: crate::registry::RepositoryRegistry::new(),
            semaphore: Arc::new(Semaphore::new(4)),
            version: LoreVersionInfo::parse("0.8.5").unwrap(),
            sync_states: Mutex::new(HashMap::new()),
        };
        (adapter, dir)
    }

    #[tokio::test]
    async fn test_history_impl_with_ndjson_script() {
        let complete = r#"{"tagName":"complete","data":{"status":0,"error":{"errorCode":0,"message":""}}}"#;
        let entry1 = r#"{"tagName":"revisionHistoryEntry","data":{"revision":"rev1","revisionNumber":1,"parent":[]}}"#;
        let entry2 = r#"{"tagName":"revisionHistoryEntry","data":{"revision":"rev2","revisionNumber":2,"parent":["rev1"]}}"#;
        let (adapter, _dir) = make_custom_ndjson_adapter(&[complete, entry1, entry2]).await;
        let handle = sourcelab_domain::lore::RepositoryHandle {
            repository_id: sourcelab_domain::lore::LoreRepositoryId::new("ndjson-hist".to_string()),
        };
        adapter.registry.register(&handle, std::path::PathBuf::from("/tmp")).await;
        let query = sourcelab_domain::lore::HistoryQuery {
            limit: 10,
            cursor: None,
        };
        let result = adapter.history_impl(handle, query).await;
        assert!(result.is_ok(), "expected Ok, got {:?}", result);
        let page = result.unwrap();
        assert_eq!(page.revisions.len(), 2);
        assert_eq!(page.revisions[0].id.as_str(), "rev1");
        assert_eq!(page.revisions[1].id.as_str(), "rev2");
        // With 2 revisions and limit=10, there should be no cursor
        assert!(page.next_cursor.is_none());
    }

    #[tokio::test]
    async fn test_history_impl_returns_cursor_when_limit_reached() {
        let complete = r#"{"tagName":"complete","data":{"status":0,"error":{"errorCode":0,"message":""}}}"#;
        let entry1 = r#"{"tagName":"revisionHistoryEntry","data":{"revision":"rev1","revisionNumber":1,"parent":[]}}"#;
        let (adapter, _dir) = make_custom_ndjson_adapter(&[complete, entry1]).await;
        let handle = sourcelab_domain::lore::RepositoryHandle {
            repository_id: sourcelab_domain::lore::LoreRepositoryId::new("ndjson-hist2".to_string()),
        };
        adapter.registry.register(&handle, std::path::PathBuf::from("/tmp")).await;
        // limit=1 with exactly 1 revision → cursor should be Some
        let query = sourcelab_domain::lore::HistoryQuery {
            limit: 1,
            cursor: None,
        };
        let result = adapter.history_impl(handle, query).await;
        assert!(result.is_ok(), "expected Ok, got {:?}", result);
        let page = result.unwrap();
        assert_eq!(page.revisions.len(), 1);
        assert!(page.next_cursor.is_some());
        assert_eq!(page.next_cursor.unwrap().as_str(), "rev1");
    }

    #[tokio::test]
    async fn test_create_repository_impl_with_ndjson_script() {
        let complete = r#"{"tagName":"complete","data":{"status":0,"error":{"errorCode":0,"message":""}}}"#;
        let create = r#"{"tagName":"repositoryCreate","data":{"id":"created-id","name":"test-repo","path":"/tmp/test"}}"#;
        let (adapter, _dir) = make_custom_ndjson_adapter(&[complete, create]).await;
        let location = sourcelab_domain::lore::RepositoryLocation {
            repository_id: sourcelab_domain::RepositoryId::new(),
            storage_id: sourcelab_domain::RepositoryStorageId::new(),
            remote_name: "test/repo".to_string(),
            lore_repository_id: None,
        };
        let result = adapter.create_repository_impl(location).await;
        assert!(result.is_ok(), "expected Ok, got {:?}", result);
        let info = result.unwrap();
        assert_eq!(info.handle.repository_id.as_str(), "created-id");
    }

    #[tokio::test]
    async fn test_open_repository_impl_with_ndjson_script() {
        let complete = r#"{"tagName":"complete","data":{"status":0,"error":{"errorCode":0,"message":""}}}"#;
        let dir = tempfile::tempdir().unwrap();
        let script = dir.path().join("lore-open.sh");
        let content = format!("#!/bin/sh\necho '{}'", complete);
        std::fs::write(&script, &content).unwrap();
        std::fs::set_permissions(&script, std::os::unix::fs::PermissionsExt::from_mode(0o755)).unwrap();

        let tmp_root = tempfile::tempdir().unwrap();
        let mut config = crate::config::LoreCliConfig::new(script);
        config.workspace_root = tmp_root.path().to_path_buf();
        config.sync_freshness = None;
        let adapter = LoreCliAdapter {
            runner: crate::runner::CliRunner::new(config),
            registry: crate::registry::RepositoryRegistry::new(),
            semaphore: Arc::new(Semaphore::new(4)),
            version: LoreVersionInfo::parse("0.8.5").unwrap(),
            sync_states: Mutex::new(HashMap::new()),
        };
        let location = sourcelab_domain::lore::RepositoryLocation {
            repository_id: sourcelab_domain::RepositoryId::new(),
            storage_id: sourcelab_domain::RepositoryStorageId::new(),
            remote_name: "test/repo".to_string(),
            lore_repository_id: None,
        };
        // Pre-create the workspace directory so run_offline can canonicalize it
        let ws_path = tmp_root.path().join(location.storage_id.to_string());
        tokio::fs::create_dir_all(&ws_path).await.unwrap();
        let result = adapter.open_repository_impl(location).await;
        assert!(result.is_ok(), "expected Ok, got {:?}", result);
    }

    #[tokio::test]
    async fn test_validate_repository_impl_with_ndjson_script() {
        let complete = r#"{"tagName":"complete","data":{"status":0,"error":{"errorCode":0,"message":""}}}"#;
        let (adapter, _dir) = make_custom_ndjson_adapter(&[complete]).await;
        let handle = sourcelab_domain::lore::RepositoryHandle {
            repository_id: sourcelab_domain::lore::LoreRepositoryId::new("ndjson-val".to_string()),
        };
        adapter.registry.register(&handle, std::path::PathBuf::from("/tmp")).await;
        let result = adapter.validate_repository_impl(handle).await;
        assert!(result.is_ok(), "expected Ok, got {:?}", result);
    }

    #[tokio::test]
    async fn test_tree_impl_with_dir_node_and_non_root_path() {
        // Test tree_impl with a directory node and non-root path filter
        let complete = r#"{"tagName":"complete","data":{"status":0,"error":{"errorCode":0,"message":""}}}"#;
        // Directory node (mode includes 0o040000 = 16384)
        let dir_node = r#"{"tagName":"repositoryStateDumpNode","data":{"name":"subdir","id":2,"parent":1,"sibling":0,"mode":16384,"size":0,"flags":0,"typeData":"directory"}}"#;
        let file_node = r#"{"tagName":"repositoryStateDumpNode","data":{"name":"nested.txt","id":3,"parent":2,"sibling":0,"mode":33188,"size":100,"flags":0,"typeData":"file"}}"#;
        let (adapter, _dir) = make_custom_ndjson_adapter(&[complete, dir_node, file_node]).await;
        let handle = sourcelab_domain::lore::RepositoryHandle {
            repository_id: sourcelab_domain::lore::LoreRepositoryId::new("ndjson-tree2".to_string()),
        };
        adapter.registry.register(&handle, std::path::PathBuf::from("/tmp")).await;
        let selector = sourcelab_domain::lore::RevisionSelector::Revision(
            sourcelab_domain::lore::LoreRevisionId::new("abc123".to_string()),
        );
        let path = sourcelab_domain::lore::RepositoryPath::parse("src").unwrap();
        let result = adapter.tree_impl(handle, selector, path).await;
        assert!(result.is_ok(), "expected Ok, got {:?}", result);
        let listing = result.unwrap();
        assert_eq!(listing.entries.len(), 2);
        // Directory entry
        assert_eq!(listing.entries[0].path.as_str(), "subdir");
        assert_eq!(
            listing.entries[0].kind,
            sourcelab_domain::lore::TreeEntryKind::Directory
        );
        // File entry
        assert_eq!(listing.entries[1].path.as_str(), "nested.txt");
        assert_eq!(
            listing.entries[1].kind,
            sourcelab_domain::lore::TreeEntryKind::File
        );
    }

    #[tokio::test]
    async fn test_tree_impl_with_revision_selector() {
        let complete = r#"{"tagName":"complete","data":{"status":0,"error":{"errorCode":0,"message":""}}}"#;
        let node = r#"{"tagName":"repositoryStateDumpNode","data":{"name":"src","id":1,"parent":0,"sibling":0,"mode":16384,"size":0,"flags":0,"typeData":"directory"}}"#;
        let (adapter, _dir) = make_custom_ndjson_adapter(&[complete, node]).await;
        let handle = sourcelab_domain::lore::RepositoryHandle {
            repository_id: sourcelab_domain::lore::LoreRepositoryId::new("ndjson-tree3".to_string()),
        };
        adapter.registry.register(&handle, std::path::PathBuf::from("/tmp")).await;
        let selector = sourcelab_domain::lore::RevisionSelector::Revision(
            sourcelab_domain::lore::LoreRevisionId::new("abc123".to_string()),
        );
        let path = sourcelab_domain::lore::RepositoryPath::root();
        let result = adapter.tree_impl(handle, selector, path).await;
        assert!(result.is_ok(), "expected Ok, got {:?}", result);
    }
}
