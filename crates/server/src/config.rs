//! Server configuration.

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
        let lore_jwt_secret = std::env::var("SOURCELAB_LORE_JWT_SECRET")
            .ok()
            .filter(|secret| !secret.is_empty())
            .unwrap_or_else(generate_lore_jwt_secret);

        Self {
            bind_address,
            public_url,
            allowed_origins,
            static_assets_path,
            lore_jwt_secret,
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
