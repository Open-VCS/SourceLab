//! Managed credentials for Lore protocol access.

use chrono::{DateTime, Utc};
use serde::{Deserialize, Serialize};

use sourcelab_primitives::{DomainError, LoreTokenId, UserId};

/// A capability granted to a Lore access token.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
pub enum LoreScope {
    Read,
    Write,
}

impl LoreScope {
    /// Returns the stable claim and persistence representation.
    #[must_use]
    pub const fn as_str(self) -> &'static str {
        match self {
            Self::Read => "lore:read",
            Self::Write => "lore:write",
        }
    }
}

/// Canonical Lore token scopes, where write capability includes read capability.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
pub struct LoreScopeSet {
    has_write: bool,
}

impl LoreScopeSet {
    /// Creates scopes from a requested capability set.
    ///
    /// # Errors
    ///
    /// Returns [`DomainError::InvalidOperation`] when no scope is requested.
    pub fn from_requested(
        scopes: impl IntoIterator<Item = LoreScope>,
    ) -> Result<Self, DomainError> {
        let mut has_read = false;
        let mut has_write = false;
        for scope in scopes {
            match scope {
                LoreScope::Read => has_read = true,
                LoreScope::Write => has_write = true,
            }
        }
        if !has_read && !has_write {
            return Err(DomainError::InvalidOperation(
                "at least one Lore scope is required".to_string(),
            ));
        }
        Ok(Self { has_write })
    }

    /// Parses a canonical space-delimited scope representation.
    ///
    /// # Errors
    ///
    /// Returns [`DomainError::InvalidOperation`] for malformed or noncanonical scopes.
    pub fn parse(value: &str) -> Result<Self, DomainError> {
        match value {
            "lore:read" => Ok(Self { has_write: false }),
            "lore:read lore:write" => Ok(Self { has_write: true }),
            _ => Err(DomainError::InvalidOperation(
                "invalid Lore token scopes".to_string(),
            )),
        }
    }

    /// Returns the canonical space-delimited representation.
    #[must_use]
    pub const fn as_str(self) -> &'static str {
        if self.has_write {
            "lore:read lore:write"
        } else {
            "lore:read"
        }
    }

    /// Returns whether the scope set grants a capability.
    #[must_use]
    pub const fn contains(self, scope: LoreScope) -> bool {
        match scope {
            LoreScope::Read => true,
            LoreScope::Write => self.has_write,
        }
    }

    /// Returns whether the scope set grants the capability identified by its canonical string.
    #[must_use]
    pub fn contains_str(self, scope: &str) -> bool {
        match scope {
            "lore:read" => true,
            "lore:write" => self.has_write,
            _ => false,
        }
    }

    /// Returns the scopes in canonical claim order.
    #[must_use]
    pub fn values(self) -> Vec<LoreScope> {
        if self.has_write {
            vec![LoreScope::Read, LoreScope::Write]
        } else {
            vec![LoreScope::Read]
        }
    }
}

/// Persisted metadata for a revocable Lore token.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct LoreToken {
    pub id: LoreTokenId,
    pub user_id: UserId,
    pub name: String,
    pub jti: String,
    pub scopes: LoreScopeSet,
    pub created_at: DateTime<Utc>,
    pub expires_at: DateTime<Utc>,
    pub revoked_at: Option<DateTime<Utc>>,
    pub last_used_at: Option<DateTime<Utc>>,
}

impl LoreToken {
    /// Returns whether this token can currently be used.
    #[must_use]
    pub fn is_active_at(&self, now: DateTime<Utc>) -> bool {
        self.revoked_at.is_none() && self.expires_at > now
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn lore_scope_read_as_str() {
        assert_eq!(LoreScope::Read.as_str(), "lore:read");
    }

    #[test]
    fn lore_scope_write_as_str() {
        assert_eq!(LoreScope::Write.as_str(), "lore:write");
    }

    #[test]
    fn lore_scope_set_from_requested_read() {
        let set = LoreScopeSet::from_requested([LoreScope::Read]).unwrap();
        assert_eq!(set.as_str(), "lore:read");
    }

    #[test]
    fn lore_scope_set_from_requested_write() {
        let set = LoreScopeSet::from_requested([LoreScope::Write]).unwrap();
        assert_eq!(set.as_str(), "lore:read lore:write");
    }

    #[test]
    fn lore_scope_set_from_requested_both() {
        let set = LoreScopeSet::from_requested([LoreScope::Read, LoreScope::Write]).unwrap();
        assert!(set.contains(LoreScope::Write));
        assert_eq!(set.as_str(), "lore:read lore:write");
    }

    #[test]
    fn lore_scope_set_from_requested_empty_rejected() {
        let scopes: [LoreScope; 0] = [];
        assert!(LoreScopeSet::from_requested(scopes).is_err());
    }

    #[test]
    fn lore_scope_set_parse_read() {
        let set = LoreScopeSet::parse("lore:read").unwrap();
        assert_eq!(set.as_str(), "lore:read");
    }

    #[test]
    fn lore_scope_set_parse_both() {
        let set = LoreScopeSet::parse("lore:read lore:write").unwrap();
        assert!(set.contains(LoreScope::Write));
    }

    #[test]
    fn lore_scope_set_parse_invalid() {
        assert!(LoreScopeSet::parse("invalid").is_err());
        assert!(LoreScopeSet::parse("").is_err());
        assert!(LoreScopeSet::parse("lore:write lore:read").is_err());
    }

    #[test]
    fn lore_scope_set_contains_read() {
        let set = LoreScopeSet::from_requested([LoreScope::Read]).unwrap();
        assert!(set.contains(LoreScope::Read));
        assert!(!set.contains(LoreScope::Write));
    }

    #[test]
    fn lore_scope_set_contains_write() {
        let set = LoreScopeSet::from_requested([LoreScope::Write]).unwrap();
        assert!(set.contains(LoreScope::Read));
        assert!(set.contains(LoreScope::Write));
    }

    #[test]
    fn lore_scope_set_contains_str() {
        let set = LoreScopeSet::from_requested([LoreScope::Read]).unwrap();
        assert!(set.contains_str("lore:read"));
        assert!(!set.contains_str("lore:write"));
        assert!(!set.contains_str("unknown"));
    }

    #[test]
    fn lore_scope_set_contains_str_write() {
        let set = LoreScopeSet::from_requested([LoreScope::Write]).unwrap();
        assert!(set.contains_str("lore:read"));
        assert!(set.contains_str("lore:write"));
    }

    #[test]
    fn lore_scope_set_values_read_only() {
        let set = LoreScopeSet::from_requested([LoreScope::Read]).unwrap();
        let vals = set.values();
        assert_eq!(vals, vec![LoreScope::Read]);
    }

    #[test]
    fn lore_scope_set_values_write_includes_read() {
        let set = LoreScopeSet::from_requested([LoreScope::Write]).unwrap();
        let vals = set.values();
        assert_eq!(vals, vec![LoreScope::Read, LoreScope::Write]);
    }

    #[test]
    fn lore_token_is_active_when_not_expired_and_not_revoked() {
        let now = Utc::now();
        let token = LoreToken {
            id: sourcelab_primitives::LoreTokenId::new(),
            user_id: sourcelab_primitives::UserId::new(),
            name: "dev-token".to_string(),
            jti: "jti-123".to_string(),
            scopes: LoreScopeSet::from_requested([LoreScope::Read]).unwrap(),
            created_at: now,
            expires_at: now + chrono::Duration::hours(1),
            revoked_at: None,
            last_used_at: None,
        };
        assert!(token.is_active_at(now));
    }

    #[test]
    fn lore_token_is_inactive_when_expired() {
        let now = Utc::now();
        let token = LoreToken {
            id: sourcelab_primitives::LoreTokenId::new(),
            user_id: sourcelab_primitives::UserId::new(),
            name: "expired-token".to_string(),
            jti: "jti-expired".to_string(),
            scopes: LoreScopeSet::from_requested([LoreScope::Read]).unwrap(),
            created_at: now - chrono::Duration::hours(2),
            expires_at: now - chrono::Duration::hours(1),
            revoked_at: None,
            last_used_at: None,
        };
        assert!(!token.is_active_at(now));
    }

    #[test]
    fn lore_token_is_inactive_when_revoked() {
        let now = Utc::now();
        let token = LoreToken {
            id: sourcelab_primitives::LoreTokenId::new(),
            user_id: sourcelab_primitives::UserId::new(),
            name: "revoked-token".to_string(),
            jti: "jti-revoked".to_string(),
            scopes: LoreScopeSet::from_requested([LoreScope::Read]).unwrap(),
            created_at: now,
            expires_at: now + chrono::Duration::hours(1),
            revoked_at: Some(now),
            last_used_at: None,
        };
        assert!(!token.is_active_at(now));
    }

    #[test]
    fn lore_token_with_last_used() {
        let now = Utc::now();
        let token = LoreToken {
            id: sourcelab_primitives::LoreTokenId::new(),
            user_id: sourcelab_primitives::UserId::new(),
            name: "used-token".to_string(),
            jti: "jti-used".to_string(),
            scopes: LoreScopeSet::from_requested([LoreScope::Write]).unwrap(),
            created_at: now - chrono::Duration::days(7),
            expires_at: now + chrono::Duration::days(30),
            revoked_at: None,
            last_used_at: Some(now - chrono::Duration::days(1)),
        };
        assert!(token.is_active_at(now));
        assert_eq!(token.name, "used-token");
    }
}
