use std::path::PathBuf;
use std::time::Duration;

/// Configuration for the in-process Lore adapter.
#[derive(Debug, Clone)]
pub struct LoreLibConfig {
    /// Root directory for Lore store data (immutable, mutable stores).
    pub data_root: PathBuf,

    /// Timeout for read operations.
    pub operation_timeout: Duration,
}

impl Default for LoreLibConfig {
    fn default() -> Self {
        Self {
            data_root: PathBuf::from("./.data/lore"),
            operation_timeout: Duration::from_secs(30),
        }
    }
}

impl LoreLibConfig {
    /// Path to the immutable store directory.
    pub fn immutable_store_path(&self) -> PathBuf {
        self.data_root.join("immutable")
    }

    /// Path to the mutable store directory.
    pub fn mutable_store_path(&self) -> PathBuf {
        self.data_root.join("mutable")
    }
}
