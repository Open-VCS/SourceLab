//! Core adapter implementation bridging SourceLab domain to Lore engine.

use std::path::Path;
use std::sync::Arc;
use std::time::Duration;

use lore_revision::interface::{LoreEventCallback, LoreGlobalArgs};
use sourcelab_domain::lore::{
    ChangeEntry, ChangeKind, FileContent, HistoryPage, HistoryQuery, LoreIntegrationError,
    LoreRepositoryId, LoreRepositoryService, LoreRevisionId, RepositoryHandle, RepositoryInfo,
    RepositoryLocation, RepositoryPath, Revision, RevisionSelector, TreeEntry, TreeEntryKind,
    TreeListing,
};
use tokio::sync::Mutex;
use tokio::time::timeout;
use tracing::{debug, error, info, warn};

use crate::error::LoreAdapterError;
use crate::event_collector::EventCollector;
use crate::version::LoreVersionInfo;

/// Default timeout for Lore operations (30 seconds).
const DEFAULT_OPERATION_TIMEOUT: Duration = Duration::from_secs(30);

/// Default timeout for repository creation (60 seconds).
const CREATE_REPOSITORY_TIMEOUT: Duration = Duration::from_secs(60);

/// Default timeout for integrity verification (120 seconds).
const VERIFY_INTEGRITY_TIMEOUT: Duration = Duration::from_secs(120);

/// Configuration for the Lore adapter.
#[derive(Debug, Clone)]
pub struct LoreAdapterConfig {
    /// Default timeout for operations.
    pub operation_timeout: Duration,
    /// Timeout for repository creation.
    pub create_timeout: Duration,
    /// Timeout for integrity verification.
    pub verify_timeout: Duration,
    /// Maximum number of concurrent operations.
    pub max_concurrent_ops: usize,
}

impl Default for LoreAdapterConfig {
    fn default() -> Self {
        Self {
            operation_timeout: DEFAULT_OPERATION_TIMEOUT,
            create_timeout: CREATE_REPOSITORY_TIMEOUT,
            verify_timeout: VERIFY_INTEGRITY_TIMEOUT,
            max_concurrent_ops: 4,
        }
    }
}

/// The SourceLab Lore adapter implementing `LoreRepositoryService`.
///
/// This adapter wraps Lore's async Rust API and provides:
/// - Typed error mapping
/// - Cancellation support
/// - Timeout enforcement
/// - Event collection
/// - Version compatibility checks
pub struct LoreAdapter {
    /// Adapter configuration.
    config: LoreAdapterConfig,
    /// Shared state for the adapter.
    state: Arc<Mutex<AdapterState>>,
}

/// Internal adapter state.
struct AdapterState {
    /// Whether the adapter has been initialized.
    initialized: bool,
    /// Version information.
    version_info: LoreVersionInfo,
}

impl LoreAdapter {
    /// Creates a new Lore adapter with the given configuration.
    ///
    /// # Errors
    ///
    /// Returns `LoreAdapterError` if initialization fails.
    pub fn new(config: LoreAdapterConfig) -> Result<Self, LoreAdapterError> {
        let version_info = LoreVersionInfo::current();
        version_info.check_compatibility()?;

        info!(
            version = %version_info.library_version,
            "Lore adapter created"
        );

        Ok(Self {
            config,
            state: Arc::new(Mutex::new(AdapterState {
                initialized: true,
                version_info,
            })),
        })
    }

    /// Creates a new Lore adapter with default configuration.
    ///
    /// # Errors
    ///
    /// Returns `LoreAdapterError` if initialization fails.
    pub fn with_defaults() -> Result<Self, LoreAdapterError> {
        Self::new(LoreAdapterConfig::default())
    }

    /// Returns the version information for the linked Lore library.
    #[must_use]
    pub fn version_info(&self) -> LoreVersionInfo {
        self.state
            .blocking_lock()
            .version_info
            .clone()
    }

    /// Returns true if the adapter is initialized and ready.
    #[must_use]
    pub fn is_ready(&self) -> bool {
        self.state
            .blocking_lock()
            .initialized
    }

    /// Shuts down the Lore adapter, cleaning up resources.
    ///
    /// This should be called when the adapter is no longer needed.
    pub fn shutdown(&self) {
        info!("Shutting down Lore adapter");
        lore::shutdown();
    }

    /// Creates default global args for a Lore operation.
    fn global_args(repository_path: &Path) -> LoreGlobalArgs {
        LoreGlobalArgs {
            repository_path: lore_revision::interface::LoreString::from_path(repository_path),
            ..Default::default()
        }
    }

    /// Executes an operation with timeout and cancellation support.
    async fn execute_with_timeout<F, T>(
        &self,
        operation_name: &str,
        timeout_duration: Duration,
        operation: F,
    ) -> Result<T, LoreAdapterError>
    where
        F: std::future::Future<Output = Result<T, LoreAdapterError>> + Send,
        T: Send,
    {
        debug!(operation = operation_name, "Executing Lore operation");

        match timeout(timeout_duration, operation).await {
            Ok(result) => result,
            Err(_) => {
                warn!(
                    operation = operation_name,
                    timeout_secs = timeout_duration.as_secs(),
                    "Lore operation timed out"
                );
                Err(LoreAdapterError::Timeout(timeout_duration))
            }
        }
    }

    /// Maps a Lore error code to a `LoreAdapterError`.
    fn map_error_code(code: i32) -> LoreAdapterError {
        LoreAdapterError::from(code)
    }

    /// Validates a repository handle and extracts the path.
    fn validate_repository(
        &self,
        _repository: &RepositoryHandle,
    ) -> Result<String, LoreIntegrationError> {
        // For now, we'll use the repository ID as the path
        // In a real implementation, this would look up the path from storage
        Ok(_repository.repository_id.as_str().to_string())
    }
}

impl LoreRepositoryService for LoreAdapter {
    async fn create_repository(
        &self,
        location: RepositoryLocation,
    ) -> Result<RepositoryInfo, LoreIntegrationError> {
        let repository_path = Path::new(location.storage_id.as_str());

        self.execute_with_timeout(
            "create_repository",
            self.config.create_timeout,
            async move {
                let globals = Self::global_args(repository_path);
                let collector = EventCollector::new();
                let callback = collector.callback();

                let args = lore::repository::LoreRepositoryCreateArgs {
                    repository_url: lore_revision::interface::LoreString::from_path(repository_path),
                    description: Default::default(),
                    id: Default::default(),
                    use_shared_store: 0,
                    shared_store_path: Default::default(),
                };

                let status = lore::repository::create(globals, args, callback).await;

                if status != 0 {
                    return Err(Self::map_error_code(status).into());
                }

                Ok(RepositoryInfo {
                    handle: RepositoryHandle {
                        repository_id: LoreRepositoryId::new(
                            location.repository_id.to_string(),
                        ),
                    },
                    integration_version: LoreVersionInfo::library_version(),
                })
            },
        )
        .await?
    }

    async fn open_repository(
        &self,
        location: RepositoryLocation,
    ) -> Result<RepositoryHandle, LoreIntegrationError> {
        let repository_path = Path::new(location.storage_id.as_str());

        self.execute_with_timeout(
            "open_repository",
            self.config.operation_timeout,
            async move {
                // Opening a repository in Lore is implicit - just verify it exists
                if !repository_path.exists() {
                    return Err(LoreIntegrationError::RepositoryNotFound);
                }

                // Return the handle with the repository ID
                Ok(RepositoryHandle {
                    repository_id: LoreRepositoryId::new(
                        location.repository_id.to_string(),
                    ),
                })
            },
        )
        .await?
    }

    async fn validate_repository(
        &self,
        repository: RepositoryHandle,
    ) -> Result<(), LoreIntegrationError> {
        let repository_path = self.validate_repository(&repository)?;
        let path = Path::new(&repository_path);

        self.execute_with_timeout(
            "validate_repository",
            self.config.verify_timeout,
            async move {
                let globals = Self::global_args(path);
                let collector = EventCollector::new();
                let callback = collector.callback();

                let args = lore::repository::LoreRepositoryVerifyStateArgs {
                    path: Default::default(),
                    heal: 0,
                };

                let status = lore::repository::verify_state(globals, args, callback).await;

                if status != 0 {
                    return Err(Self::map_error_code(status).into());
                }

                Ok(())
            },
        )
        .await?
    }

    async fn history(
        &self,
        repository: RepositoryHandle,
        query: HistoryQuery,
    ) -> Result<HistoryPage, LoreIntegrationError> {
        let repository_path = self.validate_repository(&repository)?;
        let path = Path::new(&repository_path);

        self.execute_with_timeout(
            "history",
            self.config.operation_timeout,
            async move {
                let globals = Self::global_args(path);
                let collector = EventCollector::new();
                let callback = collector.callback();

                let args = lore::revision::LoreRevisionHistoryArgs {
                    revision: Default::default(),
                    branch: Default::default(),
                    date: 0,
                    length: query.limit,
                    only_branch: 0,
                };

                let status = lore::revision::history(globals, args, callback).await;

                if status != 0 {
                    return Err(Self::map_error_code(status).into());
                }

                // Parse events to build history page
                let events = collector.events();
                let mut revisions = Vec::new();

                for event in &events {
                    if let Some(message) = &event.message {
                        // Parse revision info from event messages
                        // In a real implementation, we'd parse the actual event data
                        revisions.push(Revision {
                            id: LoreRevisionId::new(message.clone()),
                            summary: String::new(),
                        });
                    }
                }

                Ok(HistoryPage {
                    revisions,
                    next_cursor: None,
                })
            },
        )
        .await?
    }

    async fn revision(
        &self,
        repository: RepositoryHandle,
        selector: RevisionSelector,
    ) -> Result<Revision, LoreIntegrationError> {
        let repository_path = self.validate_repository(&repository)?;
        let path = Path::new(&repository_path);

        let revision_ref = match &selector {
            RevisionSelector::Revision(id) => id.as_str().to_string(),
            RevisionSelector::Branch(branch) => branch.clone(),
        };

        self.execute_with_timeout(
            "revision",
            self.config.operation_timeout,
            async move {
                let globals = Self::global_args(path);
                let collector = EventCollector::new();
                let callback = collector.callback();

                let args = lore::revision::LoreRevisionInfoArgs {
                    revision: lore_revision::interface::LoreString::from_str(&revision_ref),
                    delta: 0,
                    metadata: 0,
                };

                let status = lore::revision::info(globals, args, callback).await;

                if status != 0 {
                    return Err(Self::map_error_code(status).into());
                }

                // Parse events to get revision info
                let events = collector.events();
                let summary = events
                    .iter()
                    .find(|e| e.event_type == "RevisionInfo")
                    .and_then(|e| e.message.clone())
                    .unwrap_or_default();

                Ok(Revision {
                    id: LoreRevisionId::new(revision_ref),
                    summary,
                })
            },
        )
        .await?
    }

    async fn tree(
        &self,
        repository: RepositoryHandle,
        selector: RevisionSelector,
        _path: RepositoryPath,
    ) -> Result<TreeListing, LoreIntegrationError> {
        let repository_path = self.validate_repository(&repository)?;
        let path = Path::new(&repository_path);

        let revision_ref = match &selector {
            RevisionSelector::Revision(id) => id.as_str().to_string(),
            RevisionSelector::Branch(branch) => branch.clone(),
        };

        self.execute_with_timeout(
            "tree",
            self.config.operation_timeout,
            async move {
                let globals = Self::global_args(path);
                let collector = EventCollector::new();
                let callback = collector.callback();

                // Use revision info with delta to get file listing
                let args = lore::revision::LoreRevisionInfoArgs {
                    revision: lore_revision::interface::LoreString::from_str(&revision_ref),
                    delta: 1, // Enable delta to get file changes
                    metadata: 0,
                };

                let status = lore::revision::info(globals, args, callback).await;

                if status != 0 {
                    return Err(Self::map_error_code(status).into());
                }

                // Parse events to build tree listing
                let events = collector.events();
                let mut entries = Vec::new();

                for event in &events {
                    if let Some(message) = &event.message {
                        // Parse tree entry from event
                        // In a real implementation, we'd parse the actual event data
                        entries.push(TreeEntry {
                            path: RepositoryPath::parse(message)
                                .unwrap_or_else(|_| RepositoryPath::parse(".").unwrap()),
                            kind: TreeEntryKind::File,
                        });
                    }
                }

                Ok(TreeListing { entries })
            },
        )
        .await?
    }

    async fn file(
        &self,
        repository: RepositoryHandle,
        selector: RevisionSelector,
        file_path: RepositoryPath,
    ) -> Result<FileContent, LoreIntegrationError> {
        let repository_path = self.validate_repository(&repository)?;
        let path = Path::new(&repository_path);

        let revision_ref = match &selector {
            RevisionSelector::Revision(id) => id.as_str().to_string(),
            RevisionSelector::Branch(branch) => branch.clone(),
        };

        self.execute_with_timeout(
            "file",
            self.config.operation_timeout,
            async move {
                let globals = Self::global_args(path);
                let collector = EventCollector::new();
                let callback = collector.callback();

                let args = lore::file::LoreFileDumpArgs {
                    address: Default::default(),
                    path: lore_revision::interface::LoreString::from_str(file_path.as_str()),
                };

                let status = lore::file::dump(globals, args, callback).await;

                if status != 0 {
                    return Err(Self::map_error_code(status).into());
                }

                // Parse events to get file content
                let events = collector.events();
                let content = events
                    .iter()
                    .find(|e| e.event_type == "FileContent")
                    .and_then(|e| e.message.clone())
                    .unwrap_or_default();

                // Determine if content is binary by checking for null bytes
                let bytes = content.into_bytes();
                let is_binary = bytes.contains(&0);

                Ok(FileContent { bytes, is_binary })
            },
        )
        .await?
    }

    async fn compare(
        &self,
        repository: RepositoryHandle,
        base: RevisionSelector,
        head: RevisionSelector,
    ) -> Result<sourcelab_domain::lore::ChangeSet, LoreIntegrationError> {
        let repository_path = self.validate_repository(&repository)?;
        let path = Path::new(&repository_path);

        let base_ref = match &base {
            RevisionSelector::Revision(id) => id.as_str().to_string(),
            RevisionSelector::Branch(branch) => branch.clone(),
        };

        let head_ref = match &head {
            RevisionSelector::Revision(id) => id.as_str().to_string(),
            RevisionSelector::Branch(branch) => branch.clone(),
        };

        self.execute_with_timeout(
            "compare",
            self.config.operation_timeout,
            async move {
                let globals = Self::global_args(path);
                let collector = EventCollector::new();
                let callback = collector.callback();

                let args = lore::revision::LoreRevisionDiffArgs {
                    revision_source: lore_revision::interface::LoreString::from_str(&base_ref),
                    revision_target: lore_revision::interface::LoreString::from_str(&head_ref),
                    paths: Default::default(),
                };

                let status = lore::revision::diff(globals, args, callback).await;

                if status != 0 {
                    return Err(Self::map_error_code(status).into());
                }

                // Parse events to build change set
                let events = collector.events();
                let mut entries = Vec::new();

                for event in &events {
                    if let Some(message) = &event.message {
                        // Parse diff entry from event
                        // In a real implementation, we'd parse the actual event data
                        entries.push(ChangeEntry {
                            path: RepositoryPath::parse(message)
                                .unwrap_or_else(|_| RepositoryPath::parse(".").unwrap()),
                            kind: ChangeKind::Modified,
                        });
                    }
                }

                Ok(sourcelab_domain::lore::ChangeSet { entries })
            },
        )
        .await?
    }

    async fn verify_integrity(
        &self,
        repository: RepositoryHandle,
    ) -> Result<(), LoreIntegrationError> {
        let repository_path = self.validate_repository(&repository)?;
        let path = Path::new(&repository_path);

        self.execute_with_timeout(
            "verify_integrity",
            self.config.verify_timeout,
            async move {
                let globals = Self::global_args(path);
                let collector = EventCollector::new();
                let callback = collector.callback();

                let args = lore::repository::LoreRepositoryVerifyStateArgs {
                    path: Default::default(),
                    heal: 0,
                };

                let status = lore::repository::verify_state(globals, args, callback).await;

                if status != 0 {
                    return Err(Self::map_error_code(status).into());
                }

                // Check for error events
                if collector.has_errors() {
                    let errors = collector.error_messages();
                    return Err(LoreIntegrationError::IntegrityFailure);
                }

                Ok(())
            },
        )
        .await?
    }

    async fn delete_repository(
        &self,
        repository: RepositoryHandle,
    ) -> Result<(), LoreIntegrationError> {
        let repository_path = self.validate_repository(&repository)?;
        let path = Path::new(&repository_path);

        self.execute_with_timeout(
            "delete_repository",
            self.config.operation_timeout,
            async move {
                let globals = Self::global_args(path);
                let collector = EventCollector::new();
                let callback = collector.callback();

                let args = lore::repository::LoreRepositoryDeleteArgs {
                    repository_url: lore_revision::interface::LoreString::from_path(path),
                };

                let status = lore::repository::delete(globals, args, callback).await;

                if status != 0 {
                    return Err(Self::map_error_code(status).into());
                }

                Ok(())
            },
        )
        .await?
    }
}

impl Drop for LoreAdapter {
    fn drop(&mut self) {
        if self.state.blocking_lock().initialized {
            debug!("LoreAdapter dropped, cleaning up");
            // Don't call lore::shutdown() here as it might be called from other threads
            // The shutdown should be explicit via the shutdown() method
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn test_adapter_creation() {
        let adapter = LoreAdapter::with_defaults();
        assert!(adapter.is_ok());
    }

    #[test]
    fn test_adapter_config_default() {
        let config = LoreAdapterConfig::default();
        assert_eq!(config.operation_timeout, DEFAULT_OPERATION_TIMEOUT);
        assert_eq!(config.create_timeout, CREATE_REPOSITORY_TIMEOUT);
        assert_eq!(config.verify_timeout, VERIFY_INTEGRITY_TIMEOUT);
        assert_eq!(config.max_concurrent_ops, 4);
    }

    #[test]
    fn test_adapter_version_info() {
        let adapter = LoreAdapter::with_defaults().unwrap();
        let version = adapter.version_info();
        assert!(!version.library_version.is_empty());
    }

    #[test]
    fn test_adapter_ready_state() {
        let adapter = LoreAdapter::with_defaults().unwrap();
        assert!(adapter.is_ready());
    }
}
