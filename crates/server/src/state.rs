use std::sync::Arc;

use actix_web::HttpRequest;
use sourcelab_database::Database;
use sourcelab_domain::UserId;
use sourcelab_lore_lib::LoreLibAdapter;

use crate::error::AppError;

#[derive(Clone)]
pub struct AppState {
    pub database: Arc<Database>,
    pub config: crate::ServerConfig,
    pub lore_adapter: Option<Arc<LoreLibAdapter>>,
}

impl AppState {
    pub fn new(
        database: Arc<Database>,
        config: crate::ServerConfig,
        lore_adapter: Option<Arc<LoreLibAdapter>>,
    ) -> Self {
        Self {
            database,
            config,
            lore_adapter,
        }
    }

    pub async fn authenticated_session(&self, req: &HttpRequest) -> Result<UserId, AppError> {
        crate::authentication::authenticated_session(&self.database, req, &self.config.public_url)
            .await
    }

    pub async fn authorize_request(&self, req: &HttpRequest) -> Result<UserId, AppError> {
        crate::authentication::authorize_request(
            &self.database,
            req,
            &self.config.allowed_origins,
            &self.config.public_url,
        )
        .await
    }

    /// Optionally authenticate — returns `Some(user_id)` if a valid session
    /// exists, `None` otherwise (never returns an error).
    pub async fn optional_session(&self, req: &HttpRequest) -> Option<UserId> {
        crate::authentication::authenticated_session(&self.database, req, &self.config.public_url)
            .await
            .ok()
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn test_app_state_new() {
        let config = crate::ServerConfig::default();
        let db_config = sourcelab_database::DatabaseConfig {
            url: "sqlite::memory:".to_string(),
            max_connections: 1,
            min_connections: 1,
            ..Default::default()
        };
        let rt = tokio::runtime::Runtime::new().unwrap();
        let database = rt.block_on(async { sourcelab_database::Database::new(db_config).await.unwrap() });
        let state = AppState::new(Arc::new(database), config, None);
        assert!(state.lore_adapter.is_none());
    }

    #[test]
    fn test_app_state_clone() {
        let config = crate::ServerConfig::default();
        let db_config = sourcelab_database::DatabaseConfig {
            url: "sqlite::memory:".to_string(),
            max_connections: 1,
            min_connections: 1,
            ..Default::default()
        };
        let rt = tokio::runtime::Runtime::new().unwrap();
        let database = rt.block_on(async { sourcelab_database::Database::new(db_config).await.unwrap() });
        let state = AppState::new(Arc::new(database), config, None);
        let cloned = state.clone();
        assert_eq!(cloned.config.public_url, "http://localhost:8080");
    }
}
