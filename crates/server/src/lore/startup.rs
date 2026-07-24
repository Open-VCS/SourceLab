//! Lore startup helper for `sourcelab serve`.
//!
//! Encapsulates the mandatory Lore bootstrap sequence: start the managed
//! `loreserver` process and initialize the CLI adapter. Returns errors on
//! failure instead of silently continuing without Lore.

use std::sync::Arc;

use tokio::sync::Mutex;

use super::config::LoreConfig;
use super::process::{LoreProcessManager, LoreStartError};

/// Assembled Lore runtime components.
///
/// Contains the managed process manager and CLI adapter, both required
/// when Lore is enabled.
pub struct LoreRuntime {
    /// The managed loreserver process manager.
    pub manager: Arc<Mutex<LoreProcessManager>>,
    /// The Lore CLI adapter for repository operations.
    pub adapter: Arc<sourcelab_lore_integration::LoreCliAdapter>,
}

/// Errors during Lore startup.
#[derive(Debug, thiserror::Error)]
pub enum LoreStartupError {
    /// The loreserver process failed to start.
    #[error("loreserver start failed: {0}")]
    ProcessStart(#[source] LoreStartError),

    /// The CLI adapter failed to initialize.
    #[error("Lore CLI adapter initialization failed: {0}")]
    AdapterInit(String),
}

/// Starts Lore runtime components based on configuration.
///
/// If `lore_config.enabled` is `true`, this function:
/// 1. Starts the managed `loreserver` process
/// 2. Initializes the `LoreCliAdapter`
///
/// Returns `None` if Lore is disabled. Returns an error if Lore is enabled
/// but either step fails.
pub async fn start_lore_runtime(
    lore_config: &LoreConfig,
) -> Result<Option<LoreRuntime>, LoreStartupError> {
    if !lore_config.enabled {
        return Ok(None);
    }

    // Start the managed loreserver process
    let mut manager = LoreProcessManager::new(lore_config.clone());
    manager
        .start()
        .await
        .map_err(LoreStartupError::ProcessStart)?;
    let manager = Arc::new(Mutex::new(manager));

    // Initialize the CLI adapter
    let mut adapter_config =
        sourcelab_lore_integration::LoreCliConfig::new(lore_config.cli_binary.clone());
    adapter_config.workspace_root = lore_config.data_root.join("workspaces");
    adapter_config.server_host = lore_config.bind_host.clone();
    adapter_config.server_port = lore_config.lore_port;

    let adapter = sourcelab_lore_integration::LoreCliAdapter::new(adapter_config)
        .await
        .map_err(|e| LoreStartupError::AdapterInit(e.to_string()))?;

    tracing::info!("Lore runtime started successfully");

    Ok(Some(LoreRuntime {
        manager,
        adapter: Arc::new(adapter),
    }))
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::lore::env::MapEnvLookup;

    #[tokio::test]
    async fn disabled_config_returns_none() {
        let config = LoreConfig {
            enabled: false,
            ..Default::default()
        };
        let result = start_lore_runtime(&config).await.unwrap();
        assert!(result.is_none());
    }

    #[tokio::test]
    async fn enabled_with_missing_binary_fails() {
        let tmp = tempfile::tempdir().unwrap();
        let config = LoreConfig {
            enabled: true,
            server_binary: tmp.path().join("nonexistent_loreserver"),
            cli_binary: tmp.path().join("nonexistent_lore"),
            data_root: tmp.path().join("data"),
            ..Default::default()
        };
        let result = start_lore_runtime(&config).await;
        assert!(result.is_err(), "should fail with missing binary");
        match result {
            Err(LoreStartupError::ProcessStart(_)) => {} // expected
            Err(other) => panic!("expected ProcessStart error, got: {other}"),
            Ok(_) => panic!("expected error, got Ok"),
        }
    }

    #[tokio::test]
    async fn absent_env_defaults_to_enabled_runtime() {
        let lookup = MapEnvLookup::new();
        let config = LoreConfig::from_lookup(&lookup);
        assert!(config.enabled, "default should be enabled");
        // Can't actually start without real binaries, but config is correct
    }

    #[tokio::test]
    async fn explicit_false_disables_runtime() {
        let mut lookup = MapEnvLookup::new();
        lookup.insert("SOURCELAB_LORE_ENABLED", "false");
        let config = LoreConfig::from_lookup(&lookup);
        let result = start_lore_runtime(&config).await.unwrap();
        assert!(result.is_none(), "explicit false should disable runtime");
    }
}
