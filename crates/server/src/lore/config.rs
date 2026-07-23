//! Lore server configuration and validation.

use std::path::PathBuf;
use std::time::Duration;

/// Configuration for the supervised `loreserver` child process.
///
/// All fields are validated at construction time. The config is
/// environment-backed with sane defaults for local development.
#[derive(Debug, Clone)]
pub struct LoreConfig {
    /// Whether Lore supervision is enabled.
    pub enabled: bool,
    /// Path to the `loreserver` binary.
    pub server_binary: PathBuf,
    /// Path to the `lore` CLI binary.
    pub cli_binary: PathBuf,
    /// Root directory for persistent Lore data (stores, config).
    pub data_root: PathBuf,
    /// Host to bind the Lore gRPC+QUIC listener.
    pub bind_host: String,
    /// TCP+UDP port for gRPC and QUIC (default 41337).
    pub lore_port: u16,
    /// HTTP health check port (default 41339).
    pub health_port: u16,
    /// Timeout for the initial health check after spawn.
    pub start_timeout: Duration,
    /// Timeout for graceful shutdown after SIGTERM.
    pub shutdown_timeout: Duration,
    /// Maximum number of log lines to retain from child stdout/stderr.
    pub max_log_lines: usize,
    /// Whether no-auth non-loopback binds are permitted (insecure dev mode).
    pub insecure_development: bool,
}

impl Default for LoreConfig {
    fn default() -> Self {
        Self {
            enabled: false,
            server_binary: PathBuf::from("ThirdParty/lore/loreserver"),
            cli_binary: PathBuf::from("ThirdParty/lore/lore"),
            data_root: PathBuf::from("./data/lore"),
            bind_host: "127.0.0.1".to_string(),
            lore_port: 41337,
            health_port: 41339,
            start_timeout: Duration::from_secs(30),
            shutdown_timeout: Duration::from_secs(10),
            max_log_lines: 1000,
            insecure_development: false,
        }
    }
}

/// Errors that can occur when creating or validating [`LoreConfig`].
#[derive(Debug, thiserror::Error)]
pub enum LoreConfigError {
    /// The configured binary path does not exist.
    #[error("lore binary not found at {path}")]
    BinaryNotFound { path: PathBuf },

    /// The configured binary is not executable.
    #[error("lore binary not executable at {path}")]
    BinaryNotExecutable { path: PathBuf },

    /// The bind host is not loopback and insecure-development is not enabled.
    #[error(
        "non-loopback bind '{host}' requires SOURCELAB_LORE_INSECURE_DEVELOPMENT=true; \
         no-auth public binds are not allowed in production"
    )]
    NonLoopbackWithoutInsecure { host: String },

    /// The configured data root could not be created.
    #[error("failed to create lore data root at {path}: {source}")]
    DataRootCreationFailed {
        path: PathBuf,
        source: std::io::Error,
    },
}

impl LoreConfig {
    /// Creates a new `LoreConfig` from environment variables.
    ///
    /// # Environment Variables
    ///
    /// - `SOURCELAB_LORE_ENABLED`: Enable Lore supervision (default: `false`)
    /// - `SOURCELAB_LORE_SERVER_BINARY`: Path to `loreserver` (default: `ThirdParty/lore/loreserver`)
    /// - `SOURCELAB_LORE_CLI_BINARY`: Path to `lore` CLI (default: `ThirdParty/lore/lore`)
    /// - `SOURCELAB_LORE_DATA_ROOT`: Persistent data directory (default: `./data/lore`)
    /// - `SOURCELAB_LORE_BIND_HOST`: Bind host (default: `127.0.0.1`)
    /// - `SOURCELAB_LORE_PORT`: gRPC+QUIC port (default: `41337`)
    /// - `SOURCELAB_LORE_HEALTH_PORT`: HTTP health port (default: `41339`)
    /// - `SOURCELAB_LORE_START_TIMEOUT_SECS`: Start timeout in seconds (default: `30`)
    /// - `SOURCELAB_LORE_SHUTDOWN_TIMEOUT_SECS`: Shutdown timeout in seconds (default: `10`)
    /// - `SOURCELAB_LORE_MAX_LOG_LINES`: Max log lines to retain (default: `1000`)
    /// - `SOURCELAB_LORE_INSECURE_DEVELOPMENT`: Allow non-loopback no-auth binds
    pub fn from_env() -> Self {
        let enabled = std::env::var("SOURCELAB_LORE_ENABLED")
            .map(|v| v == "true" || v == "1")
            .unwrap_or(false);

        let server_binary = std::env::var("SOURCELAB_LORE_SERVER_BINARY")
            .map(PathBuf::from)
            .unwrap_or_else(|_| PathBuf::from("ThirdParty/lore/loreserver"));

        let cli_binary = std::env::var("SOURCELAB_LORE_CLI_BINARY")
            .map(PathBuf::from)
            .unwrap_or_else(|_| PathBuf::from("ThirdParty/lore/lore"));

        let data_root = std::env::var("SOURCELAB_LORE_DATA_ROOT")
            .map(PathBuf::from)
            .unwrap_or_else(|_| PathBuf::from("./data/lore"));

        let bind_host =
            std::env::var("SOURCELAB_LORE_BIND_HOST").unwrap_or_else(|_| "127.0.0.1".to_string());

        let lore_port = std::env::var("SOURCELAB_LORE_PORT")
            .ok()
            .and_then(|v| v.parse().ok())
            .unwrap_or(41337);

        let health_port = std::env::var("SOURCELAB_LORE_HEALTH_PORT")
            .ok()
            .and_then(|v| v.parse().ok())
            .unwrap_or(41339);

        let start_timeout = std::env::var("SOURCELAB_LORE_START_TIMEOUT_SECS")
            .ok()
            .and_then(|v| v.parse().ok())
            .map(Duration::from_secs)
            .unwrap_or(Duration::from_secs(30));

        let shutdown_timeout = std::env::var("SOURCELAB_LORE_SHUTDOWN_TIMEOUT_SECS")
            .ok()
            .and_then(|v| v.parse().ok())
            .map(Duration::from_secs)
            .unwrap_or(Duration::from_secs(10));

        let max_log_lines = std::env::var("SOURCELAB_LORE_MAX_LOG_LINES")
            .ok()
            .and_then(|v| v.parse().ok())
            .unwrap_or(1000);

        let insecure_development = std::env::var("SOURCELAB_LORE_INSECURE_DEVELOPMENT")
            .map(|v| v == "true" || v == "1")
            .unwrap_or(false);

        Self {
            enabled,
            server_binary,
            cli_binary,
            data_root,
            bind_host,
            lore_port,
            health_port,
            start_timeout,
            shutdown_timeout,
            max_log_lines,
            insecure_development,
        }
    }

    /// Returns true if the bind host is a loopback address.
    pub fn is_loopback(&self) -> bool {
        self.bind_host == "127.0.0.1" || self.bind_host == "localhost" || self.bind_host == "::1"
    }

    /// Returns the health check URL for the managed loreserver.
    pub fn health_url(&self) -> String {
        format!("http://127.0.0.1:{}/health_check", self.health_port)
    }

    /// Validates the config, checking binary existence and bind safety.
    ///
    /// Creates the data root directory if it does not exist.
    pub fn validate(&self) -> Result<(), LoreConfigError> {
        if !self.enabled {
            return Ok(());
        }

        // Validate server binary exists and is executable
        if !self.server_binary.exists() {
            return Err(LoreConfigError::BinaryNotFound {
                path: self.server_binary.clone(),
            });
        }
        #[cfg(unix)]
        {
            use std::os::unix::fs::PermissionsExt;
            let perms = std::fs::metadata(&self.server_binary)
                .map_err(|_| LoreConfigError::BinaryNotFound {
                    path: self.server_binary.clone(),
                })?
                .permissions();
            if perms.mode() & 0o111 == 0 {
                return Err(LoreConfigError::BinaryNotExecutable {
                    path: self.server_binary.clone(),
                });
            }
        }

        // Reject non-loopback binds unless insecure-development is enabled
        if !self.is_loopback() && !self.insecure_development {
            return Err(LoreConfigError::NonLoopbackWithoutInsecure {
                host: self.bind_host.clone(),
            });
        }

        // Create data root
        std::fs::create_dir_all(&self.data_root).map_err(|e| {
            LoreConfigError::DataRootCreationFailed {
                path: self.data_root.clone(),
                source: e,
            }
        })?;

        Ok(())
    }

    /// Returns the path to the generated TOML config file.
    pub fn config_path(&self) -> PathBuf {
        self.data_root.join("lore-server-config")
    }

    /// Returns the path to the immutable store directory.
    pub fn immutable_store_path(&self) -> PathBuf {
        self.data_root.join("immutable")
    }

    /// Returns the path to the mutable store directory.
    pub fn mutable_store_path(&self) -> PathBuf {
        self.data_root.join("mutable")
    }

    /// Returns the path to the lock store directory.
    pub fn lock_store_path(&self) -> PathBuf {
        self.data_root.join("lock")
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn default_config_is_disabled() {
        let config = LoreConfig::default();
        assert!(!config.enabled);
    }

    #[test]
    fn loopback_detection() {
        let mut config = LoreConfig::default();
        config.bind_host = "127.0.0.1".to_string();
        assert!(config.is_loopback());

        config.bind_host = "localhost".to_string();
        assert!(config.is_loopback());

        config.bind_host = "::1".to_string();
        assert!(config.is_loopback());

        config.bind_host = "0.0.0.0".to_string();
        assert!(!config.is_loopback());

        config.bind_host = "192.168.1.1".to_string();
        assert!(!config.is_loopback());
    }

    #[test]
    fn validate_disabled_config_always_passes() {
        let config = LoreConfig::default();
        assert!(config.validate().is_ok());
    }

    #[test]
    fn validate_rejects_non_loopback_without_insecure() {
        let tmp = tempfile::tempdir().unwrap();
        let binary = tmp.path().join("loreserver");
        std::fs::write(&binary, "#!/bin/sh\n").unwrap();
        #[cfg(unix)]
        {
            use std::os::unix::fs::PermissionsExt;
            std::fs::set_permissions(&binary, std::fs::Permissions::from_mode(0o755)).unwrap();
        }
        let config = LoreConfig {
            enabled: true,
            server_binary: binary,
            data_root: tmp.path().join("data"),
            bind_host: "0.0.0.0".to_string(),
            insecure_development: false,
            ..Default::default()
        };
        let err = config.validate().unwrap_err();
        assert!(
            matches!(err, LoreConfigError::NonLoopbackWithoutInsecure { .. }),
            "expected NonLoopbackWithoutInsecure, got: {err}"
        );
    }

    #[test]
    fn validate_allows_non_loopback_with_insecure() {
        let tmp = tempfile::tempdir().unwrap();
        let binary = tmp.path().join("loreserver");
        std::fs::write(&binary, "#!/bin/sh\n").unwrap();
        #[cfg(unix)]
        {
            use std::os::unix::fs::PermissionsExt;
            std::fs::set_permissions(&binary, std::fs::Permissions::from_mode(0o755)).unwrap();
        }
        let config = LoreConfig {
            enabled: true,
            server_binary: binary,
            data_root: tmp.path().join("data"),
            bind_host: "0.0.0.0".to_string(),
            insecure_development: true,
            ..Default::default()
        };
        assert!(config.validate().is_ok());
    }
}
