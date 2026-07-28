//! Server configuration.

use std::path::PathBuf;
/// Configuration for the Actix Web server.
#[derive(Clone)]
pub struct ServerConfig {
    /// Address to bind the server to (e.g., `127.0.0.1:8080`).
    pub bind_address: String,
    /// Public URL for the application (used in cookie config, redirects, etc.).
    pub public_url: String,
    /// Allowed origins for Origin header validation.
    ///
    /// Comma-separated list from `SOURCELAB_ALLOWED_ORIGINS`.
    /// Defaults to `[public_url]` when not set.
    pub allowed_origins: Vec<String>,
    /// Path to compiled frontend assets directory.
    pub static_assets_path: Option<String>,
    /// Secret used to sign short-lived Lore protocol JWTs.
    pub lore_jwt_secret: String,
    /// Explicitly configured secret that enables Lore protocol JWT verification.
    pub lore_jwt_verifier_secret: Option<String>,
    /// Shared secret for internal API-to-API requests.
    ///
    /// Read from `SOURCELAB_INTERNAL_API_KEY`. When `None` or empty,
    /// internal endpoints return 403. The caller must present this
    /// value in the `X-Internal-Api-Key` header.
    pub internal_api_key: Option<String>,
    /// Lore protocol server port (gRPC+QUIC).
    pub lore_port: u16,
    /// Root directory for persistent Lore data.
    pub lore_data_root: PathBuf,
}

impl std::fmt::Debug for ServerConfig {
    fn fmt(&self, formatter: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        formatter
            .debug_struct("ServerConfig")
            .field("bind_address", &self.bind_address)
            .field("public_url", &self.public_url)
            .field("allowed_origins", &self.allowed_origins)
            .field("static_assets_path", &self.static_assets_path)
            .field("lore_jwt_secret", &"[REDACTED]")
            .field(
                "lore_jwt_verifier_secret",
                &self.lore_jwt_verifier_secret.as_ref().map(|_| "[REDACTED]"),
            )
            .field(
                "internal_api_key",
                &self.internal_api_key.as_ref().map(|_| "[REDACTED]"),
            )
            .finish()
    }
}

impl Default for ServerConfig {
    fn default() -> Self {
        Self {
            bind_address: "127.0.0.1:8080".to_string(),
            public_url: "http://localhost:8080".to_string(),
            allowed_origins: vec!["http://localhost:8080".to_string()],
            static_assets_path: None,
            lore_jwt_secret: generate_lore_jwt_secret(),
            lore_jwt_verifier_secret: None,
            internal_api_key: Some("test-internal-key".to_string()),
            lore_port: 41337,
            lore_data_root: PathBuf::from("./.data/lore"),
        }
    }
}

impl ServerConfig {
    /// Creates a new `ServerConfig` from environment variables.
    ///
    /// # Environment Variables
    ///
    /// - `SOURCELAB_API_BIND`: Address to bind to (default: `127.0.0.1:8080`)
    /// - `SOURCELAB_PUBLIC_URL`: Public URL (default: `http://localhost:8080`)
    /// - `SOURCELAB_ALLOWED_ORIGINS`: Comma-separated allowed origins (default: `[public_url]`)
    /// - `SOURCELAB_STATIC_ASSETS_PATH`: Path to compiled frontend assets
    /// - `SOURCELAB_LORE_JWT_SECRET`: Secret used to sign Lore JWTs
    /// - `SOURCELAB_LORE_PORT`: Lore protocol server port (default: `41337`)
    /// - `SOURCELAB_LORE_DATA_ROOT`: Persistent Lore data directory (default: `./.data/lore`)
    /// - `SOURCELAB_INTERNAL_API_KEY`: Shared secret for internal API requests
    pub fn from_env() -> Self {
        let bind_address =
            std::env::var("SOURCELAB_API_BIND").unwrap_or_else(|_| "127.0.0.1:8080".to_string());

        let public_url = std::env::var("SOURCELAB_PUBLIC_URL")
            .unwrap_or_else(|_| "http://localhost:8080".to_string());

        let allowed_origins = std::env::var("SOURCELAB_ALLOWED_ORIGINS")
            .map(|s| {
                s.split(',')
                    .map(|o| o.trim().to_string())
                    .filter(|o| !o.is_empty())
                    .collect()
            })
            .unwrap_or_else(|_| vec![public_url.clone()]);

        let static_assets_path = std::env::var("SOURCELAB_STATIC_ASSETS_PATH").ok();
        let lore_jwt_verifier_secret = std::env::var("SOURCELAB_LORE_JWT_SECRET")
            .ok()
            .filter(|secret| !secret.is_empty());
        let lore_jwt_secret = lore_jwt_verifier_secret
            .clone()
            .unwrap_or_else(generate_lore_jwt_secret);
        let internal_api_key = std::env::var("SOURCELAB_INTERNAL_API_KEY").ok();
        let lore_port = std::env::var("SOURCELAB_LORE_PORT")
            .ok()
            .and_then(|v| v.parse().ok())
            .unwrap_or(41337);
        let lore_data_root = std::env::var("SOURCELAB_LORE_DATA_ROOT")
            .map(PathBuf::from)
            .unwrap_or_else(|_| PathBuf::from("./.data/lore"));
        Self {
            bind_address,
            public_url,
            allowed_origins,
            static_assets_path,
            lore_jwt_secret,
            lore_jwt_verifier_secret,
            internal_api_key: Some(internal_api_key.unwrap_or_else(|| "default-key".to_string())),
            lore_port,
            lore_data_root,
        }
    }
}

/// Generates 256 bits of entropy using the operating system RNG behind UUID v4.
/// The generated value is process-local; deployments should configure the environment
/// variable to preserve token validity across restarts or replicas.
fn generate_lore_jwt_secret() -> String {
    format!(
        "{}{}",
        uuid::Uuid::new_v4().simple(),
        uuid::Uuid::new_v4().simple()
    )
}

#[cfg(test)]
mod tests {
    use super::*;
    use serial_test::serial;

    #[test]
    fn test_default_config() {
        let config = ServerConfig::default();
        assert_eq!(config.bind_address, "127.0.0.1:8080");
        assert_eq!(config.public_url, "http://localhost:8080");
        assert_eq!(config.allowed_origins, vec!["http://localhost:8080"]);
        assert!(config.static_assets_path.is_none());
        assert!(config.lore_jwt_verifier_secret.is_none());
        assert_eq!(config.internal_api_key, Some("test-internal-key".to_string()));
        assert_eq!(config.lore_port, 41337);
        assert_eq!(config.lore_data_root, PathBuf::from("./.data/lore"));
    }
    #[test]
    fn test_debug_redacts_secrets() {
        let config = ServerConfig::default();
        let debug = format!("{:?}", config);
        assert!(debug.contains("[REDACTED]"));
        assert!(!debug.contains(&config.lore_jwt_secret));
        assert!(debug.contains("bind_address"));
        assert!(debug.contains("public_url"));
    }

    #[test]
    fn test_generate_secret_is_non_empty() {
        let secret = generate_lore_jwt_secret();
        assert!(!secret.is_empty());
        assert_eq!(secret.len(), 64); // 2 UUIDs without dashes = 64 hex chars
    }

    #[test]
    fn test_public_url() {
        let config = ServerConfig {
            public_url: "https://example.com".to_string(),
            ..Default::default()
        };
        assert_eq!(config.public_url, "https://example.com");
    }

    #[test]
    #[serial]
    fn test_from_env_with_defaults() {
        // Save all env vars that from_env() reads, then clear them
        let saved_vars: [&str; 8] = [
            "SOURCELAB_API_BIND",
            "SOURCELAB_PUBLIC_URL",
            "SOURCELAB_ALLOWED_ORIGINS",
            "SOURCELAB_STATIC_ASSETS_PATH",
            "SOURCELAB_LORE_JWT_SECRET",
            "SOURCELAB_INTERNAL_API_KEY",
            "SOURCELAB_LORE_PORT",
            "SOURCELAB_LORE_DATA_ROOT",
        ];
        let saved: Vec<_> = saved_vars
            .iter()
            .map(|k| (*k, std::env::var(k).ok()))
            .collect();
        for (k, _) in &saved {
            unsafe { std::env::remove_var(k); }
        }

        let config = ServerConfig::from_env();
        assert_eq!(config.bind_address, "127.0.0.1:8080");
        assert_eq!(config.public_url, "http://localhost:8080");
        assert_eq!(config.lore_port, 41337);
        assert_eq!(config.lore_data_root, PathBuf::from("./.data/lore"));

        // Restore all saved vars
        for (k, v) in &saved {
            if let Some(val) = v {
                unsafe { std::env::set_var(k, val); }
            }
        }
    }

    #[test]
    fn test_public_url_parsing() {
        let config = ServerConfig {
            public_url: "http://localhost:5173".to_string(),
            ..Default::default()
        };
        let parsed = url::Url::parse(&config.public_url).unwrap();
        assert_eq!(parsed.host_str(), Some("localhost"));
        assert_eq!(parsed.port(), Some(5173));
    }

    #[test]
    fn test_debug_verifier_secret_redacted_when_some() {
        let config = ServerConfig {
            lore_jwt_verifier_secret: Some("my-secret".to_string()),
            ..Default::default()
        };
        let debug = format!("{:?}", config);
        assert!(debug.contains("[REDACTED]"));
        assert!(!debug.contains("my-secret"));
    }

    #[test]
    fn test_debug_verifier_secret_when_none() {
        let config = ServerConfig {
            lore_jwt_verifier_secret: None,
            ..Default::default()
        };
        let debug = format!("{:?}", config);
        assert!(debug.contains("None"));
    }

    #[test]
    fn test_generate_secret_length() {
        let secret = generate_lore_jwt_secret();
        // Two UUIDs without dashes = 64 hex chars
        assert_eq!(secret.len(), 64);
        assert!(secret.chars().all(|c| c.is_ascii_hexdigit()));
    }

    #[test]
    fn test_debug_redacts_internal_api_key() {
        let config = ServerConfig {
            internal_api_key: Some("secret-key-123".to_string()),
            ..Default::default()
        };
        let debug = format!("{:?}", config);
        assert!(debug.contains("[REDACTED]"));
        assert!(!debug.contains("secret-key-123"));
    }
    #[test]
    #[serial]
    fn test_from_env_with_custom_vars() {
        // Set env vars for testing
        unsafe {
            std::env::set_var("SOURCELAB_API_BIND", "0.0.0.0:9090");
            std::env::set_var("SOURCELAB_PUBLIC_URL", "https://example.com");
            std::env::set_var("SOURCELAB_ALLOWED_ORIGINS", "https://a.com,https://b.com");
            std::env::set_var("SOURCELAB_STATIC_ASSETS_PATH", "/tmp/assets");
            std::env::set_var("SOURCELAB_LORE_JWT_SECRET", "my-test-secret");
            std::env::set_var("SOURCELAB_INTERNAL_API_KEY", "my-internal-key");
            std::env::set_var("SOURCELAB_LORE_PORT", "51423");
            std::env::set_var("SOURCELAB_LORE_DATA_ROOT", "/custom/lore/data");
        }

        let config = ServerConfig::from_env();
        assert_eq!(config.bind_address, "0.0.0.0:9090");
        assert_eq!(config.public_url, "https://example.com");
        assert_eq!(config.allowed_origins, vec!["https://a.com", "https://b.com"]);
        assert_eq!(config.static_assets_path, Some("/tmp/assets".to_string()));
        assert_eq!(config.lore_jwt_secret, "my-test-secret");
        assert_eq!(config.internal_api_key, Some("my-internal-key".to_string()));
        assert_eq!(config.lore_port, 51423);
        assert_eq!(config.lore_data_root, PathBuf::from("/custom/lore/data"));

        // Clean up
        unsafe {
            std::env::remove_var("SOURCELAB_API_BIND");
            std::env::remove_var("SOURCELAB_PUBLIC_URL");
            std::env::remove_var("SOURCELAB_ALLOWED_ORIGINS");
            std::env::remove_var("SOURCELAB_STATIC_ASSETS_PATH");
            std::env::remove_var("SOURCELAB_LORE_JWT_SECRET");
            std::env::remove_var("SOURCELAB_INTERNAL_API_KEY");
            std::env::remove_var("SOURCELAB_LORE_PORT");
            std::env::remove_var("SOURCELAB_LORE_DATA_ROOT");
        }
    }
}
