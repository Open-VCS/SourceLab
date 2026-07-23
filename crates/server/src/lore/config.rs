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

/// A trait for looking up environment variables, enabling test injection.
pub trait EnvLookup {
    /// Returns the value of the environment variable `key`, or `None` if unset.
    fn var(&self, key: &str) -> Option<String>;
}

/// Production env lookup backed by `std::env::var`.
struct StdEnvLookup;

impl EnvLookup for StdEnvLookup {
    fn var(&self, key: &str) -> Option<String> {
        std::env::var(key).ok()
    }
}

/// A lookup backed by a `HashMap` for deterministic tests.
pub struct MapEnvLookup {
    vars: std::collections::HashMap<String, String>,
}

impl MapEnvLookup {
    /// Creates a new empty map.
    pub fn new() -> Self {
        Self {
            vars: std::collections::HashMap::new(),
        }
    }

    /// Inserts a key-value pair.
    pub fn insert(&mut self, key: impl Into<String>, value: impl Into<String>) {
        self.vars.insert(key.into(), value.into());
    }
}

impl Default for MapEnvLookup {
    fn default() -> Self {
        Self::new()
    }
}

impl EnvLookup for MapEnvLookup {
    fn var(&self, key: &str) -> Option<String> {
        self.vars.get(key).cloned()
    }
}

/// Helper to parse a boolean env var value.
fn env_bool(lookup: &impl EnvLookup, key: &str) -> bool {
    lookup
        .var(key)
        .map(|v| v == "true" || v == "1")
        .unwrap_or(false)
}

/// Helper to parse a string env var with a default.
fn env_str(lookup: &impl EnvLookup, key: &str, default: &str) -> String {
    lookup.var(key).unwrap_or_else(|| default.to_string())
}

/// Helper to parse a path env var with a default.
fn env_path(lookup: &impl EnvLookup, key: &str, default: &str) -> PathBuf {
    PathBuf::from(env_str(lookup, key, default))
}

/// Helper to parse a u16 env var with a default.
fn env_u16(lookup: &impl EnvLookup, key: &str, default: u16) -> u16 {
    lookup
        .var(key)
        .and_then(|v| v.parse().ok())
        .unwrap_or(default)
}

/// Helper to parse a Duration-from-secs env var with a default.
fn env_duration_secs(lookup: &impl EnvLookup, key: &str, default: u64) -> Duration {
    Duration::from_secs(env_u16(lookup, &format!("{key}_SECS"), default as u16) as u64)
}

/// Helper to parse a usize env var with a default.
fn env_usize(lookup: &impl EnvLookup, key: &str, default: usize) -> usize {
    lookup
        .var(key)
        .and_then(|v| v.parse().ok())
        .unwrap_or(default)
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
    pub fn from_env() -> Self {
        Self::from_lookup(&StdEnvLookup)
    }

    /// Creates a `LoreConfig` from an injected env lookup (test-safe).
    pub fn from_lookup(lookup: &impl EnvLookup) -> Self {
        Self {
            enabled: env_bool(lookup, "SOURCELAB_LORE_ENABLED"),
            server_binary: env_path(
                lookup,
                "SOURCELAB_LORE_SERVER_BINARY",
                "ThirdParty/lore/loreserver",
            ),
            cli_binary: env_path(lookup, "SOURCELAB_LORE_CLI_BINARY", "ThirdParty/lore/lore"),
            data_root: env_path(lookup, "SOURCELAB_LORE_DATA_ROOT", "./data/lore"),
            bind_host: env_str(lookup, "SOURCELAB_LORE_BIND_HOST", "127.0.0.1"),
            lore_port: env_u16(lookup, "SOURCELAB_LORE_PORT", 41337),
            health_port: env_u16(lookup, "SOURCELAB_LORE_HEALTH_PORT", 41339),
            start_timeout: env_duration_secs(lookup, "SOURCELAB_LORE_START_TIMEOUT", 30),
            shutdown_timeout: env_duration_secs(lookup, "SOURCELAB_LORE_SHUTDOWN_TIMEOUT", 10),
            max_log_lines: env_usize(lookup, "SOURCELAB_LORE_MAX_LOG_LINES", 1000),
            insecure_development: env_bool(lookup, "SOURCELAB_LORE_INSECURE_DEVELOPMENT"),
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
        std::fs::create_dir_all(&self.data_root).map_err(|e| LoreConfigError::DataRootCreationFailed {
            path: self.data_root.clone(),
            source: e,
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
        assert!(!config.enabled);
        assert_eq!(config.lore_port, 41337);
        assert_eq!(config.health_port, 41339);
        assert_eq!(config.bind_host, "127.0.0.1");
    }
}
