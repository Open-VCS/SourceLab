//! Configuration for the Lore CLI adapter.

use std::path::PathBuf;
use std::time::Duration;

/// Default timeout for lore operations (30s).
const DEFAULT_OPERATION_TIMEOUT: Duration = Duration::from_secs(30);
/// Default timeout for repository creation (60s).
const DEFAULT_CREATE_TIMEOUT: Duration = Duration::from_secs(60);
/// Default timeout for integrity verification (120s).
const DEFAULT_VERIFY_TIMEOUT: Duration = Duration::from_secs(120);
/// Default maximum concurrent operations.
const DEFAULT_MAX_CONCURRENT_OPS: usize = 4;
/// Default maximum stdout/stderr capture size (16 MiB).
const DEFAULT_MAX_OUTPUT_BYTES: usize = 16 * 1024 * 1024;

/// Configuration for the Lore CLI adapter.
#[derive(Debug, Clone)]
pub struct LoreCliConfig {
    /// Path to the `lore` binary.
    pub binary_path: PathBuf,
    /// Root directory for repository storage. Each repository gets a
    /// subdirectory named by its `RepositoryStorageId` UUID.
    pub storage_root: PathBuf,
    /// Minimum supported Lore version (e.g. "0.8.5").
    pub minimum_version: String,
    /// Default timeout for operations.
    pub operation_timeout: Duration,
    /// Timeout for repository creation.
    pub create_timeout: Duration,
    /// Timeout for integrity verification.
    pub verify_timeout: Duration,
    /// Maximum concurrent CLI invocations.
    pub max_concurrent_ops: usize,
    /// Maximum bytes captured from stdout/stderr per invocation.
    pub max_output_bytes: usize,
}

impl LoreCliConfig {
    /// Creates a configuration with the given binary path and defaults.
    ///
    /// The `storage_root` is set to the current directory; callers should
    /// override it before use.
    #[must_use]
    pub fn new(binary_path: PathBuf) -> Self {
        Self {
            binary_path,
            storage_root: PathBuf::from("."),
            minimum_version: "0.8.5".to_string(),
            operation_timeout: DEFAULT_OPERATION_TIMEOUT,
            create_timeout: DEFAULT_CREATE_TIMEOUT,
            verify_timeout: DEFAULT_VERIFY_TIMEOUT,
            max_concurrent_ops: DEFAULT_MAX_CONCURRENT_OPS,
            max_output_bytes: DEFAULT_MAX_OUTPUT_BYTES,
        }
    }

    /// Discovers the lore binary relative to the crate manifest directory.
    ///
    /// # Errors
    ///
    /// Returns `Err` if the binary does not exist or cannot be resolved.
    pub fn discover() -> Result<Self, std::io::Error> {
        let manifest_dir = PathBuf::from(env!("CARGO_MANIFEST_DIR"));
        let binary = manifest_dir
            .join("../../ThirdParty/lore/lore")
            .canonicalize()?;
        Ok(Self::new(binary))
    }

    /// Derives the filesystem path for a repository from its storage ID.
    ///
    /// The path is `{storage_root}/{storage_id}`.
    #[must_use]
    pub fn repository_path(&self, storage_id: &str) -> PathBuf {
        self.storage_root.join(storage_id)
    }
}
