//! Application state shared across handlers.

use std::sync::Arc;

use actix_web::HttpRequest;
use sourcelab_database::Database;
use sourcelab_domain::UserId;
use tokio::sync::Mutex;

use crate::error::AppError;
use crate::lore::LoreProcessManager;

/// Shared application state.
#[derive(Clone)]
pub struct AppState {
    /// Database connection.
    pub database: Arc<Database>,
    /// Server configuration.
    pub config: crate::ServerConfig,
    /// Optional Lore process manager.
    pub lore: Option<Arc<Mutex<LoreProcessManager>>>,
    /// Optional Lore CLI adapter for repository operations.
    pub lore_adapter: Option<Arc<sourcelab_lore_integration::LoreCliAdapter>>,
}

impl AppState {
    pub fn new(
        database: Database,
        config: crate::ServerConfig,
        lore: Option<Arc<Mutex<LoreProcessManager>>>,
        lore_adapter: Option<Arc<sourcelab_lore_integration::LoreCliAdapter>>,
    ) -> Self {
        Self {
            database: Arc::new(database),
            config,
            lore,
            lore_adapter,
        }
    }

    /// Validate session cookie and return the authenticated user's ID.
    ///
    /// Performs session lookup and expiry checking but does NOT enforce
    /// CSRF or origin validation — use [`Self::authorize_request`] for that.
    pub async fn authenticated_session(&self, req: &HttpRequest) -> Result<UserId, AppError> {
        crate::authentication::authenticated_session(&self.database, req, &self.config.public_url)
            .await
    }

    /// Full request authorization: session cookie + CSRF (unsafe) + origin (unsafe).
    ///
    /// For safe methods (GET, HEAD, OPTIONS) validates only the session cookie.
    /// For unsafe methods (POST, PUT, DELETE, PATCH) additionally validates the
    /// CSRF token from the `X-CSRF-Token` header and the `Origin` header
    /// against the configured public URL.
    pub async fn authorize_request(&self, req: &HttpRequest) -> Result<UserId, AppError> {
        crate::authentication::authorize_request(&self.database, req, &self.config.public_url).await
    }
}
