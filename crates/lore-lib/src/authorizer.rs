//! In-process authorization for SourceLab Lore protocol operations.
//!
//! The server crate provides an implementation backed by the database and domain
//! service, and wires it into `LoreProtocolHost` at startup.

use std::fmt;
use std::sync::Arc;

/// Authorization decision for a single protocol operation.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Authorize {
    Allowed,
    Denied,
}

impl fmt::Display for Authorize {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Authorize::Allowed => write!(f, "Allowed"),
            Authorize::Denied => write!(f, "Denied"),
        }
    }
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

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn authorize_allowed_variant() {
        assert_eq!(format!("{}", Authorize::Allowed), "Allowed");
    }

    #[test]
    fn authorize_denied_variant() {
        assert_eq!(format!("{}", Authorize::Denied), "Denied");
    }

    #[test]
    fn authorize_equality() {
        assert_eq!(Authorize::Allowed, Authorize::Allowed);
        assert_eq!(Authorize::Denied, Authorize::Denied);
        assert_ne!(Authorize::Allowed, Authorize::Denied);
    }

    #[test]
    fn authorize_clone_and_copy() {
        let a = Authorize::Allowed;
        let b = a;
        assert_eq!(a, b);
    }

    #[test]
    fn shared_authorizer_can_be_none() {
        let empty: SharedAuthorizer = None;
        assert!(empty.is_none());
    }

    #[test]
    fn shared_authorizer_can_be_some() {
        struct PermitAll;
        #[async_trait::async_trait]
        impl LoreAuthorizer for PermitAll {
            async fn authorize_anonymous_read(&self, _: &str) -> Authorize {
                Authorize::Allowed
            }
            async fn verify_token(&self, _: &str, _: &str) -> Result<String, String> {
                Ok("user".to_string())
            }
            async fn authorize_read(&self, _: &str, _: &str) -> Authorize {
                Authorize::Allowed
            }
            async fn authorize_write(&self, _: &str, _: &str) -> Authorize {
                Authorize::Allowed
            }
        }

        let auth: SharedAuthorizer = Some(Arc::new(PermitAll));
        assert!(auth.is_some());
    }
    /// Compile-time assertion that `Arc<dyn LoreAuthorizer>` satisfies Send + Sync.
    #[test]
    fn lore_authorizer_is_send_sync() {
        fn assert_send_sync<T: Send + Sync>() {}
        assert_send_sync::<Arc<dyn LoreAuthorizer>>();
    }

    #[tokio::test]
    async fn permit_all_allows_everything() {
        struct PermitAll;
        #[async_trait::async_trait]
        impl LoreAuthorizer for PermitAll {
            async fn authorize_anonymous_read(&self, _: &str) -> Authorize { Authorize::Allowed }
            async fn verify_token(&self, _: &str, _: &str) -> Result<String, String> { Ok("user".to_string()) }
            async fn authorize_read(&self, _: &str, _: &str) -> Authorize { Authorize::Allowed }
            async fn authorize_write(&self, _: &str, _: &str) -> Authorize { Authorize::Allowed }
        }
        let auth = PermitAll;
        assert_eq!(auth.authorize_anonymous_read("repo").await, Authorize::Allowed);
        assert_eq!(auth.verify_token("tok", "read").await, Ok("user".to_string()));
        assert_eq!(auth.authorize_read("uid", "repo").await, Authorize::Allowed);
        assert_eq!(auth.authorize_write("uid", "repo").await, Authorize::Allowed);
    }
}
