//! In-process authorization for SourceLab Lore protocol operations.
//!
//! The server crate provides an implementation backed by the database and domain
//! service, and wires it into `LoreProtocolHost` at startup.

use std::sync::Arc;

/// Authorization decision for a single protocol operation.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Authorize {
    Allowed,
    Denied,
}

/// Verifies a JWT and resolves repository access decisions in-process.
///
/// The server crate implements this by loading the persisted jti record from the
/// `lore_tokens` table, checking expiration and revoked_at, confirming the
/// required scope, and then querying the current repository owner/collaborator/
/// organisation permissions — without an internal HTTP loopback.
#[async_trait::async_trait]
pub trait LoreAuthorizer: Send + Sync {
    /// Check whether a repository is publicly readable without a credential.
    async fn authorize_anonymous_read(&self, lore_repository_id: &str) -> Authorize;

    /// Verify a Lore JWT and return the resolved user ID.
    ///
    /// # Errors
    ///
    /// Returns an error string when the token is expired, revoked, malformed, or
    /// lacks the required scope.
    async fn verify_token(&self, token: &str, required_scope: &str) -> Result<String, String>;

    /// Check whether the resolved user currently has read access to a repository.
    async fn authorize_read(&self, user_id: &str, lore_repository_id: &str) -> Authorize;

    /// Check whether the resolved user currently has write (push) access.
    async fn authorize_write(&self, user_id: &str, lore_repository_id: &str) -> Authorize;
}

/// Convenience alias for the authorizer that `SourceLabAuthService` holds.
pub type SharedAuthorizer = Option<Arc<dyn LoreAuthorizer>>;
