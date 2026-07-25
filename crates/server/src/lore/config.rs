//! Lore server configuration and validation.

use std::path::PathBuf;
use std::time::Duration;

use super::env::{
    EnvLookup, StdEnvLookup, env_bool, env_duration_secs, env_path, env_str, env_u16, env_usize,
};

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
    /// Whether the internal QUIC endpoint is enabled (default: false).
    pub quic_internal_enabled: bool,
    /// Whether the QUIC endpoint is enabled (default: true).
    pub quic_enabled: bool,
    /// Whether the gRPC endpoint is enabled (default: true).
    pub grpc_enabled: bool,
}

impl Default for LoreConfig {
    fn default() -> Self {
        Self {
            enabled: true,
            server_binary: PathBuf::from("ThirdParty/lore/loreserver"),
            cli_binary: PathBuf::from("ThirdParty/lore/lore"),
            data_root: PathBuf::from("./.data/lore"),
            bind_host: "127.0.0.1".to_string(),
            lore_port: 41337,
            health_port: 41339,
            start_timeout: Duration::from_secs(30),
            shutdown_timeout: Duration::from_secs(10),
            max_log_lines: 1000,
            insecure_development: false,
            quic_internal_enabled: false,
            quic_enabled: true,
            grpc_enabled: true,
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
    /// Creates a new `LoreConfig` from the process environment.
    ///
    /// # Environment Variables
    ///
    /// - `SOURCELAB_LORE_ENABLED`: Enable Lore supervision (default: `false`)
    /// - `SOURCELAB_LORE_SERVER_BINARY`: Path to `loreserver`
    /// - `SOURCELAB_LORE_CLI_BINARY`: Path to `lore` CLI
    /// - `SOURCELAB_LORE_DATA_ROOT`: Persistent data directory
    /// - `SOURCELAB_LORE_BIND_HOST`: Bind host (default: `127.0.0.1`)
    /// - `SOURCELAB_LORE_PORT`: gRPC+QUIC port (default: `41337`)
    /// - `SOURCELAB_LORE_HEALTH_PORT`: HTTP health port (default: `41339`)
    /// - `SOURCELAB_LORE_START_TIMEOUT_SECS`: Start timeout (default: `30`)
    /// - `SOURCELAB_LORE_SHUTDOWN_TIMEOUT_SECS`: Shutdown timeout (default: `10`)
    /// - `SOURCELAB_LORE_MAX_LOG_LINES`: Max log lines (default: `1000`)
    /// - `SOURCELAB_LORE_INSECURE_DEVELOPMENT`: Allow non-loopback no-auth
    /// - `SOURCELAB_LORE_QUIC_INTERNAL_ENABLED`: Enable internal QUIC endpoint (default: `false`)
    /// - `SOURCELAB_LORE_QUIC_ENABLED`: Enable QUIC endpoint (default: `true`)
    /// - `SOURCELAB_LORE_GRPC_ENABLED`: Enable gRPC endpoint (default: `true`)
    pub fn from_env() -> Self {
        Self::from_lookup(&StdEnvLookup)
    }

    /// Creates a `LoreConfig` from an injected env lookup (test-safe).
    pub fn from_lookup(lookup: &impl EnvLookup) -> Self {
        // SOURCELAB_LORE_ENABLED defaults to true when absent;
        // only explicit "false" or "0" disables Lore.
        let enabled = lookup
            .var("SOURCELAB_LORE_ENABLED")
            .map(|v| v != "false" && v != "0")
            .unwrap_or(true);
        Self {
            enabled,
            server_binary: env_path(
                lookup,
                "SOURCELAB_LORE_SERVER_BINARY",
                "ThirdParty/lore/loreserver",
            ),
            cli_binary: env_path(lookup, "SOURCELAB_LORE_CLI_BINARY", "ThirdParty/lore/lore"),
            data_root: env_path(lookup, "SOURCELAB_LORE_DATA_ROOT", "./.data/lore"),
            bind_host: env_str(lookup, "SOURCELAB_LORE_BIND_HOST", "127.0.0.1"),
            lore_port: env_u16(lookup, "SOURCELAB_LORE_PORT", 41337),
            health_port: env_u16(lookup, "SOURCELAB_LORE_HEALTH_PORT", 41339),
            start_timeout: env_duration_secs(lookup, "SOURCELAB_LORE_START_TIMEOUT", 30),
            shutdown_timeout: env_duration_secs(lookup, "SOURCELAB_LORE_SHUTDOWN_TIMEOUT", 10),
            max_log_lines: env_usize(lookup, "SOURCELAB_LORE_MAX_LOG_LINES", 1000),
            insecure_development: env_bool(lookup, "SOURCELAB_LORE_INSECURE_DEVELOPMENT"),
            quic_internal_enabled: env_bool(lookup, "SOURCELAB_LORE_QUIC_INTERNAL_ENABLED"),
            quic_enabled: lookup
                .var("SOURCELAB_LORE_QUIC_ENABLED")
                .map(|v| v != "false" && v != "0")
                .unwrap_or(true),
            grpc_enabled: lookup
                .var("SOURCELAB_LORE_GRPC_ENABLED")
                .map(|v| v != "false" && v != "0")
                .unwrap_or(true),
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
    ///
    /// The loreserver expects config files named `<environment>.toml` (e.g.
    /// `local.toml`) under the `--config` directory. The `config` crate's
    /// `File::with_name` resolves extensions automatically.
    pub fn config_path(&self) -> PathBuf {
        self.data_root.join("local.toml")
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
    use crate::lore::env::MapEnvLookup;

    #[test]
    fn default_config_is_enabled() {
        let config = LoreConfig::default();
        assert!(config.enabled);
        assert_eq!(config.data_root, PathBuf::from("./.data/lore"));
    }

    #[test]
    fn loopback_detection() {
        let config = LoreConfig {
            bind_host: "127.0.0.1".to_string(),
            ..Default::default()
        };
        assert!(config.is_loopback());

        let config = LoreConfig {
            bind_host: "localhost".to_string(),
            ..Default::default()
        };
        assert!(config.is_loopback());

        let config = LoreConfig {
            bind_host: "::1".to_string(),
            ..Default::default()
        };
        assert!(config.is_loopback());

        let config = LoreConfig {
            bind_host: "0.0.0.0".to_string(),
            ..Default::default()
        };
        assert!(!config.is_loopback());

        let config = LoreConfig {
            bind_host: "192.168.1.1".to_string(),
            ..Default::default()
        };
        assert!(!config.is_loopback());
    }

    #[test]
    fn validate_disabled_config_always_passes() {
        let config = LoreConfig {
            enabled: false,
            ..Default::default()
        };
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

    #[test]
    fn from_lookup_reads_injected_values() {
        let mut lookup = MapEnvLookup::new();
        lookup.insert("SOURCELAB_LORE_ENABLED", "true");
        lookup.insert("SOURCELAB_LORE_PORT", "50000");
        lookup.insert("SOURCELAB_LORE_HEALTH_PORT", "50001");
        lookup.insert("SOURCELAB_LORE_BIND_HOST", "127.0.0.1");

        let config = LoreConfig::from_lookup(&lookup);
        assert!(config.enabled);
        assert_eq!(config.lore_port, 50000);
        assert_eq!(config.health_port, 50001);
        assert_eq!(config.bind_host, "127.0.0.1");
    }

    #[test]
    fn from_lookup_defaults_when_empty() {
        let lookup = MapEnvLookup::new();
        let config = LoreConfig::from_lookup(&lookup);
        assert!(config.enabled);
        assert_eq!(config.data_root, PathBuf::from("./.data/lore"));
        assert_eq!(config.lore_port, 41337);
        assert_eq!(config.health_port, 41339);
        assert_eq!(config.bind_host, "127.0.0.1");
    }

    #[test]
    fn explicit_false_disables_lore() {
        let mut lookup = MapEnvLookup::new();
        lookup.insert("SOURCELAB_LORE_ENABLED", "false");
        let config = LoreConfig::from_lookup(&lookup);
        assert!(!config.enabled);
    }

    #[test]
    fn explicit_true_enables_lore() {
        let mut lookup = MapEnvLookup::new();
        lookup.insert("SOURCELAB_LORE_ENABLED", "true");
        let config = LoreConfig::from_lookup(&lookup);
        assert!(config.enabled);
    }

    #[test]
    fn absent_env_defaults_to_enabled() {
        let lookup = MapEnvLookup::new();
        let config = LoreConfig::from_lookup(&lookup);
        assert!(
            config.enabled,
            "Lore should be enabled by default when env var is absent"
        );
    }

    #[test]
    fn default_data_root_is_dotdata_lore() {
        let config = LoreConfig::default();
        assert_eq!(config.data_root, PathBuf::from("./.data/lore"));
    }
}
