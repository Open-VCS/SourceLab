//! Managed credentials for Lore protocol access.

use chrono::{DateTime, Utc};
use serde::{Deserialize, Serialize};

use crate::{DomainError, LoreTokenId, UserId};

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
