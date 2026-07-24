use std::path::PathBuf;
use std::time::Duration;

/// Configuration for the in-process Lore adapter.
#[derive(Debug, Clone)]
pub struct LoreLibConfig {
    /// Root directory for Lore repository workspaces.
    /// Each repository gets a subdirectory named by its `RepositoryStorageId` UUID.
    pub workspace_root: PathBuf,
    /// Temporary directory for file content extraction (UUID-named subdirs).
    pub temp_root: PathBuf,
    /// Maximum file content size that can be read (default 100 MiB).
    pub max_file_size: u64,
    /// Timeout for read operations.
    pub operation_timeout: Duration,
}

impl Default for LoreLibConfig {
    fn default() -> Self {
        Self {
            workspace_root: PathBuf::from("./.data/lore/workspaces"),
            temp_root: std::env::temp_dir().join("sourcelab-lore"),
            max_file_size: 100 * 1024 * 1024,
            operation_timeout: Duration::from_secs(60),
        }
    }
}
