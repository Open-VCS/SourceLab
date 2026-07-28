//! Server-side [`LoreAuthorizer`] implementation backed by database lookups.

use std::sync::Arc;

use async_trait::async_trait;
use chrono::Utc;
use sourcelab_database::Database;
use sourcelab_tokens::LoreTokenRepository;
use sourcelab_repositories::{CollaboratorRole, RepositoryRepository};
use sourcelab_domain::UserId;
use sourcelab_lore_lib::{Authorize, LoreAuthorizer};

/// In-process Lore protocol authorizer that queries the SourceLab database
/// for token validity, repository visibility, and permission checks.
pub struct ServerAuthorizer {
    db: Arc<Database>,
    jwt_secret: String,
}

impl ServerAuthorizer {
    /// Creates an authorizer with the shared database and Lore signing secret.
    #[must_use]
    pub fn new(db: Arc<Database>, jwt_secret: &str) -> Self {
        Self {
            db,
            jwt_secret: jwt_secret.to_string(),
        }
    }
}

#[async_trait]
impl LoreAuthorizer for ServerAuthorizer {
    async fn authorize_anonymous_read(&self, lore_repository_id: &str) -> Authorize {
        let repo_repo = RepositoryRepository::new(self.db.connection());
        match repo_repo
            .find_by_lore_repository_id(lore_repository_id)
            .await
        {
            Ok(Some(repo)) if repo.visibility.is_public() => Authorize::Allowed,
            _ => Authorize::Denied,
        }
    }

    async fn verify_token(&self, token: &str, required_scope: &str) -> Result<String, String> {
        let claims = crate::lore_jwt::verify_managed(&self.jwt_secret, token)?;

        let now = Utc::now();
        let token_repo = LoreTokenRepository::new(self.db.connection());
        let persisted = token_repo
            .find_active_by_jti(&claims.jti, now)
            .await
            .map_err(|_| "token lookup failed".to_string())?
            .ok_or_else(|| "token revoked or expired".to_string())?;

        if !persisted.scopes.contains_str(required_scope) {
            return Err("insufficient token scope".to_string());
        }

        Ok(claims.sub)
    }

    async fn authorize_read(&self, user_id: &str, lore_repository_id: &str) -> Authorize {
        eprintln!("[DEBUG authz] authorize_read user={} repo_id='{}' (len={})", user_id, lore_repository_id, lore_repository_id.len());
        let user_id = match uuid::Uuid::parse_str(user_id).ok().map(UserId::from_uuid) {
            Some(id) => id,
            None => return Authorize::Denied,
        };

        let repo_repo = RepositoryRepository::new(self.db.connection());
        let repo = match repo_repo
            .find_by_lore_repository_id(lore_repository_id)
            .await
        {
            Ok(Some(repo)) => {
                eprintln!("[DEBUG authz] FOUND: id={:?} owner={:?} visibility={:?}", repo.id, repo.owner_id, repo.visibility);
                repo
            }
            Ok(None) => {
                eprintln!("[DEBUG authz] NOT FOUND in DB");
                return Authorize::Denied;
            }
            Err(_) => return Authorize::Denied,
        };

        if repo.visibility.is_public() {
            return Authorize::Allowed;
        }

        let has = repo_repo
            .has_collaborator_with_permission(
                repo.id,
                user_id,
                CollaboratorRole::Read,
            )
            .await
            .unwrap_or(false);
        if has {
            return Authorize::Allowed;
        }

        Authorize::Denied
    }

    async fn authorize_write(&self, user_id: &str, lore_repository_id: &str) -> Authorize {
        let user_id = match uuid::Uuid::parse_str(user_id).ok().map(UserId::from_uuid) {
            Some(id) => id,
            None => return Authorize::Denied,
        };

        let repo_repo = RepositoryRepository::new(self.db.connection());
        let repo = match repo_repo
            .find_by_lore_repository_id(lore_repository_id)
            .await
        {
            Ok(Some(repo)) => repo,
            _ => return Authorize::Denied,
        };

        if repo_repo
            .has_collaborator_with_permission(
                repo.id,
                user_id,
                CollaboratorRole::Write,
            )
            .await
            .unwrap_or(false)
        {
            return Authorize::Allowed;
        }

        Authorize::Denied
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::sync::Arc;

    #[test]
    fn test_server_authorizer_new() {
        let cfg = sourcelab_database::DatabaseConfig {
            url: "sqlite::memory:".to_string(), max_connections: 1, min_connections: 1, ..Default::default()
        };
        let rt = tokio::runtime::Runtime::new().unwrap();
        let database = rt.block_on(async { Database::new(cfg).await.unwrap() });
        let auth = ServerAuthorizer::new(Arc::new(database), "test-secret");
        assert_eq!(auth.jwt_secret, "test-secret");
    }

    #[test]
    fn test_authorize_anonymous_read_no_repo() {
        let cfg = sourcelab_database::DatabaseConfig {
            url: "sqlite::memory:".to_string(), max_connections: 1, min_connections: 1, ..Default::default()
        };
        let rt = tokio::runtime::Runtime::new().unwrap();
        let database = rt.block_on(async { Database::new(cfg).await.unwrap() });
        let auth = ServerAuthorizer::new(Arc::new(database), "secret");
        let result = rt.block_on(async { auth.authorize_anonymous_read("nonexistent").await });
        assert_eq!(result, Authorize::Denied);
    }

    #[test]
    fn test_authorize_read_invalid_user_id() {
        let cfg = sourcelab_database::DatabaseConfig {
            url: "sqlite::memory:".to_string(), max_connections: 1, min_connections: 1, ..Default::default()
        };
        let rt = tokio::runtime::Runtime::new().unwrap();
        let database = rt.block_on(async { Database::new(cfg).await.unwrap() });
        let auth = ServerAuthorizer::new(Arc::new(database), "secret");
        let result = rt.block_on(async { auth.authorize_read("not-a-uuid", "repo1").await });
        assert_eq!(result, Authorize::Denied);
    }

    #[test]
    fn test_authorize_write_invalid_user_id() {
        let cfg = sourcelab_database::DatabaseConfig {
            url: "sqlite::memory:".to_string(), max_connections: 1, min_connections: 1, ..Default::default()
        };
        let rt = tokio::runtime::Runtime::new().unwrap();
        let database = rt.block_on(async { Database::new(cfg).await.unwrap() });
        let auth = ServerAuthorizer::new(Arc::new(database), "secret");
        let result = rt.block_on(async { auth.authorize_write("not-a-uuid", "repo1").await });
        assert_eq!(result, Authorize::Denied);
    }

    #[test]
    fn test_authorize_anonymous_read_empty_db() {
        let cfg = sourcelab_database::DatabaseConfig {
            url: "sqlite::memory:".to_string(), max_connections: 1, min_connections: 1, ..Default::default()
        };
        let rt = tokio::runtime::Runtime::new().unwrap();
        let database = rt.block_on(async {
            let db = Database::new(cfg).await.unwrap();
            db.apply_sqlite_pragmas().await.unwrap();
            db
        });
        let auth = ServerAuthorizer::new(Arc::new(database), "secret");
        let result = rt.block_on(async { auth.authorize_anonymous_read("unknown").await });
        assert_eq!(result, Authorize::Denied);
    }
}
