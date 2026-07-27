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

#[cfg(test)]
mod tests {
    use super::*;
    use std::time::Duration;

    #[test]
    fn default_config_has_expected_values() {
        let config = LoreLibConfig::default();
        assert_eq!(config.lore_port, 41337);
        assert_eq!(config.max_file_size, 100 * 1024 * 1024);
        assert_eq!(config.operation_timeout, Duration::from_secs(60));
        assert_eq!(config.data_root, PathBuf::from("./.data/lore"));
        assert_eq!(config.store_root, PathBuf::from("./.data/lore/stores"));
    }

    #[test]
    fn custom_config_values_are_preserved() {
        let config = LoreLibConfig {
            lore_port: 9999,
            max_file_size: 42,
            operation_timeout: Duration::from_secs(10),
            data_root: PathBuf::from("/custom/root"),
            store_root: PathBuf::from("/custom/stores"),
        };
        assert_eq!(config.lore_port, 9999);
        assert_eq!(config.max_file_size, 42);
        assert_eq!(config.operation_timeout, Duration::from_secs(10));
        assert_eq!(config.data_root, PathBuf::from("/custom/root"));
        assert_eq!(config.store_root, PathBuf::from("/custom/stores"));
    }

    #[test]
    fn store_paths_are_relative_to_store_root() {
        let config = LoreLibConfig::default();
        assert_eq!(config.immutable_store_path(), config.store_root.join("immutable"));
        assert_eq!(config.mutable_store_path(), config.store_root.join("mutable"));
    }

    #[test]
    fn store_paths_use_custom_store_root() {
        let config = LoreLibConfig {
            store_root: PathBuf::from("/custom/stores"),
            ..Default::default()
        };
        assert_eq!(config.immutable_store_path(), PathBuf::from("/custom/stores/immutable"));
        assert_eq!(config.mutable_store_path(), PathBuf::from("/custom/stores/mutable"));
    }

    #[test]
    fn partial_defaults_fall_back_to_default() {
        let config = LoreLibConfig {
            lore_port: 20000,
            ..Default::default()
        };
        assert_eq!(config.lore_port, 20000);
        assert_eq!(config.max_file_size, 100 * 1024 * 1024);
        assert_eq!(config.operation_timeout, Duration::from_secs(60));
    }
}
