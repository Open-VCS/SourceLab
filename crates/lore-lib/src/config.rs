use std::path::PathBuf;
use std::time::Duration;

/// Configuration for the in-process Lore adapter.
#[derive(Debug, Clone)]
pub struct LoreLibConfig {
    pub data_root: PathBuf,
    /// Root directory for shared Lore stores (immutable + mutable).
    pub store_root: PathBuf,
    /// Port for the Lore protocol server (default 41337).
    pub lore_port: u16,
    /// Maximum file content size that can be read (default 100 MiB).
    pub max_file_size: u64,
    /// Timeout for read operations.
    pub operation_timeout: Duration,
}

impl Default for LoreLibConfig {
    fn default() -> Self {
        Self {
            data_root: PathBuf::from("./.data/lore"),
            store_root: PathBuf::from("./.data/lore/stores"),
            lore_port: 41337,
            max_file_size: 100 * 1024 * 1024,
            operation_timeout: Duration::from_secs(60),
        }
    }
}

impl LoreLibConfig {
    /// Path to the immutable store directory.
    pub fn immutable_store_path(&self) -> PathBuf {
        self.store_root.join("immutable")
    }

    /// Path to the mutable store directory.
    pub fn mutable_store_path(&self) -> PathBuf {
        self.store_root.join("mutable")
    }
}
