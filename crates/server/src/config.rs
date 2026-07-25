//! Server configuration.

/// Configuration for the Actix Web server.
#[derive(Debug, Clone)]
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
}

impl Default for ServerConfig {
    fn default() -> Self {
        Self {
            bind_address: "127.0.0.1:8080".to_string(),
            public_url: "http://localhost:8080".to_string(),
            allowed_origins: vec!["http://localhost:8080".to_string()],
            static_assets_path: None,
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

        Self {
            bind_address,
            public_url,
            allowed_origins,
            static_assets_path,
        }
    }
}
