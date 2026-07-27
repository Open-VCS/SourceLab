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
/// Default freshness window for automatic syncs (30s).
const DEFAULT_SYNC_FRESHNESS: Duration = Duration::from_secs(30);

/// Configuration for the Lore CLI adapter.
#[derive(Debug, Clone)]
pub struct LoreCliConfig {
    /// Path to the `lore` binary.
    pub binary_path: PathBuf,
    /// Root directory for repository workspace caches. Each repository gets a
    /// subdirectory named by its `RepositoryStorageId` UUID.
    pub workspace_root: PathBuf,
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
    /// Managed loreserver bind host (default "127.0.0.1").
    pub server_host: String,
    /// Managed loreserver gRPC+QUIC port (default 41337).
    pub server_port: u16,
    /// Minimum time between automatic `lore sync` calls for the same
    /// repository. When `None`, sync is disabled entirely (e.g. in tests
    /// without a managed server).
    pub sync_freshness: Option<Duration>,
}

impl LoreCliConfig {
    /// Creates a configuration with the given binary path and defaults.
    ///
    /// The `workspace_root` is set to the current directory; callers should
    /// override it before use.
    #[must_use]
    pub fn new(binary_path: PathBuf) -> Self {
        Self {
            binary_path,
            workspace_root: PathBuf::from("."),
            minimum_version: "0.8.5".to_string(),
            operation_timeout: DEFAULT_OPERATION_TIMEOUT,
            create_timeout: DEFAULT_CREATE_TIMEOUT,
            verify_timeout: DEFAULT_VERIFY_TIMEOUT,
            max_concurrent_ops: DEFAULT_MAX_CONCURRENT_OPS,
            max_output_bytes: DEFAULT_MAX_OUTPUT_BYTES,
            server_host: "127.0.0.1".to_string(),
            server_port: 41337,
            sync_freshness: Some(DEFAULT_SYNC_FRESHNESS),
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

    /// Derives the filesystem path for a workspace cache from its storage ID.
    ///
    /// The path is `{workspace_root}/{storage_id}`.
    #[must_use]
    pub fn workspace_path(&self, storage_id: &str) -> PathBuf {
        self.workspace_root.join(storage_id)
    }

    /// Returns the canonical remote URL for a repository.
    ///
    /// Format: `lore://127.0.0.1:<port>/sl-<storage-id>`
    #[must_use]
    pub fn remote_url(&self, remote_name: &str) -> String {
        format!(
            "lore://{}:{}/{}",
            self.server_host, self.server_port, remote_name
        )
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn remote_url_includes_port() {
        let mut config = LoreCliConfig::new(PathBuf::from("/usr/bin/lore"));
        config.server_host = "127.0.0.1".to_string();
        config.server_port = 41035;
        let url = config.remote_url("testuser/test-repo");
        assert_eq!(url, "lore://127.0.0.1:41035/testuser/test-repo");
    }

    #[test]
    fn test_default_config_creation() {
        let config = LoreCliConfig::new(PathBuf::from("/usr/bin/lore"));
        assert_eq!(config.binary_path, PathBuf::from("/usr/bin/lore"));
        assert_eq!(config.minimum_version, "0.8.5");
        assert_eq!(config.max_concurrent_ops, 4);
        assert_eq!(config.server_host, "127.0.0.1");
        assert_eq!(config.server_port, 41337);
        assert_eq!(config.sync_freshness, Some(Duration::from_secs(30)));
    }

    #[test]
    fn test_workspace_path() {
        let mut config = LoreCliConfig::new(PathBuf::from("/usr/bin/lore"));
        config.workspace_root = PathBuf::from("/data/workspaces");
        let path = config.workspace_path("abc-123");
        assert_eq!(path, PathBuf::from("/data/workspaces/abc-123"));
    }

    #[test]
    fn test_remote_url_default_port() {
        let config = LoreCliConfig::new(PathBuf::from("/usr/bin/lore"));
        let url = config.remote_url("testuser/test-repo");
        assert_eq!(url, "lore://127.0.0.1:41337/testuser/test-repo");
    }

    #[test]
    fn test_remote_url_custom_host() {
        let mut config = LoreCliConfig::new(PathBuf::from("/usr/bin/lore"));
        config.server_host = "10.0.0.1".to_string();
        let url = config.remote_url("testuser/test-repo");
        assert_eq!(url, "lore://10.0.0.1:41337/testuser/test-repo");
    }

    #[test]
    fn test_custom_timeouts() {
        let mut config = LoreCliConfig::new(PathBuf::from("/usr/bin/lore"));
        config.operation_timeout = Duration::from_secs(60);
        config.create_timeout = Duration::from_secs(120);
        config.verify_timeout = Duration::from_secs(300);
        assert_eq!(config.operation_timeout.as_secs(), 60);
        assert_eq!(config.create_timeout.as_secs(), 120);
        assert_eq!(config.verify_timeout.as_secs(), 300);
    }

    #[test]
    fn test_sync_freshness_none() {
        let mut config = LoreCliConfig::new(PathBuf::from("/usr/bin/lore"));
        config.sync_freshness = None;
        assert!(config.sync_freshness.is_none());
    }

    #[test]
    fn test_max_output_bytes() {
        let config = LoreCliConfig::new(PathBuf::from("/usr/bin/lore"));
        assert_eq!(config.max_output_bytes, 16 * 1024 * 1024);
    }

}
