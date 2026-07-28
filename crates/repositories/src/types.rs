//! Organisation, project, repository, and role-policy contracts.

use chrono::{DateTime, Utc};
use serde::{Deserialize, Serialize};

use sourcelab_domain::LoreRepositoryId;

// Re-export primitives for convenience.
pub use sourcelab_primitives::{
    OrganisationId, ProjectId, RepositoryCollaboratorId, RepositoryId, RepositoryStorageId, UserId,
};

#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize, utoipa::ToSchema)]
#[serde(rename_all = "snake_case")]
pub enum CollaboratorRole {
    Read,
    Write,
    Admin,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct RepositoryCollaborator {
    pub id: RepositoryCollaboratorId,
    pub repository_id: RepositoryId,
    pub user_id: UserId,
    pub role: CollaboratorRole,
    pub created_at: DateTime<Utc>,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct Project {
    pub id: ProjectId,
    pub organisation_id: OrganisationId,
    pub slug: String,
    pub name: String,
    pub created_at: DateTime<Utc>,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize, utoipa::ToSchema)]
#[serde(rename_all = "snake_case")]
pub enum RepositoryVisibility {
    Private,
    Public,
}

impl RepositoryVisibility {
    #[must_use]
    pub const fn is_public(self) -> bool {
        match self {
            Self::Private => false,
            Self::Public => true,
        }
    }
}

/// Provisioning lifecycle state for a repository in the Lore remote store.
///
/// # Legal transitions
///
/// ```text
/// provisioning → active | failed
/// failed      → provisioning
/// active      → deleting
/// deleting    → (terminal: row removed or failed)
/// ```
#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize, utoipa::ToSchema)]
#[serde(rename_all = "snake_case")]
pub enum RepositoryProvisioningState {
    /// Lore remote creation is in progress.
    Provisioning,
    /// Repository is active and browsable in the Lore remote store.
    Active,
    /// Provisioning or a subsequent operation failed.
    Failed,
    /// Repository is being removed from the Lore remote store.
    Deleting,
}

impl RepositoryProvisioningState {
    /// Derive the canonical database string representation.
    #[must_use]
    pub const fn as_str(self) -> &'static str {
        match self {
            Self::Provisioning => "provisioning",
            Self::Active => "active",
            Self::Failed => "failed",
            Self::Deleting => "deleting",
        }
    }

    /// Parse from a database string.
    ///
    /// # Errors
    ///
    /// Returns `Err` for unrecognised state strings.
    pub fn from_database_str(s: &str) -> Result<Self, String> {
        match s {
            "provisioning" => Ok(Self::Provisioning),
            "active" => Ok(Self::Active),
            "failed" => Ok(Self::Failed),
            "deleting" => Ok(Self::Deleting),
            _ => Err(format!("unknown provisioning state: {s}")),
        }
    }

    /// Attempt to transition to the given state.
    ///
    /// Returns `Ok(next)` if the transition is legal, `Err(current)` otherwise.
    ///
    /// Legal transitions:
    /// - `provisioning → active | failed`
    /// - `failed → provisioning`
    /// - `active → deleting`
    /// - `deleting → failed`
    pub const fn transition_to(self, next: Self) -> Result<Self, Self> {
        match (self, next) {
            (Self::Provisioning, Self::Active) => Ok(next),
            (Self::Provisioning, Self::Failed) => Ok(next),
            (Self::Failed, Self::Provisioning) => Ok(next),
            (Self::Active, Self::Deleting) => Ok(next),
            (Self::Deleting, Self::Failed) => Ok(next),
            _ => Err(self),
        }
    }
}

/// Canonical repository identity persisted by SourceLab.
///
/// `lore_repository_id` is opaque and set only after successful Lore
/// provisioning. `lore_remote_name` is immutable and derived solely from
/// the generated `storage_id` (`sl-<storage-id>`).
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct Repository {
    pub id: RepositoryId,
    pub project_id: ProjectId,
    pub storage_id: RepositoryStorageId,
    pub owner_id: UserId,
    pub slug: String,
    pub visibility: RepositoryVisibility,
    pub lore_repository_id: Option<LoreRepositoryId>,
    pub lore_remote_name: String,
    pub provisioning_state: RepositoryProvisioningState,
    pub created_at: DateTime<Utc>,
}

impl Repository {
    /// Compute the immutable remote name from owner and slug.
    ///
    /// Format: `{owner}/{slug}`
    #[must_use]
    pub fn format_remote_name(owner: &str, slug: &str) -> String {
        format!("{}/{}", owner, slug)
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn repository_visibility_private_not_public() {
        assert!(!RepositoryVisibility::Private.is_public());
    }

    #[test]
    fn repository_visibility_public_is_public() {
        assert!(RepositoryVisibility::Public.is_public());
    }

    #[test]
    fn provisioning_state_as_str_exhaustive() {
        assert_eq!(RepositoryProvisioningState::Provisioning.as_str(), "provisioning");
        assert_eq!(RepositoryProvisioningState::Active.as_str(), "active");
        assert_eq!(RepositoryProvisioningState::Failed.as_str(), "failed");
        assert_eq!(RepositoryProvisioningState::Deleting.as_str(), "deleting");
    }

    #[test]
    fn provisioning_state_from_database_str_roundtrip() {
        let states = [
            RepositoryProvisioningState::Provisioning,
            RepositoryProvisioningState::Active,
            RepositoryProvisioningState::Failed,
            RepositoryProvisioningState::Deleting,
        ];
        for state in states {
            let s = state.as_str();
            let back = RepositoryProvisioningState::from_database_str(s).unwrap();
            assert_eq!(state, back);
        }
    }

    #[test]
    fn provisioning_state_from_database_str_unknown() {
        assert!(RepositoryProvisioningState::from_database_str("unknown").is_err());
        assert!(RepositoryProvisioningState::from_database_str("").is_err());
    }

    #[test]
    fn provisioning_state_legal_provisioning_to_active() {
        let result = RepositoryProvisioningState::Provisioning
            .transition_to(RepositoryProvisioningState::Active);
        assert_eq!(result, Ok(RepositoryProvisioningState::Active));
    }

    #[test]
    fn provisioning_state_legal_provisioning_to_failed() {
        let result = RepositoryProvisioningState::Provisioning
            .transition_to(RepositoryProvisioningState::Failed);
        assert_eq!(result, Ok(RepositoryProvisioningState::Failed));
    }

    #[test]
    fn provisioning_state_legal_failed_to_provisioning() {
        let result = RepositoryProvisioningState::Failed
            .transition_to(RepositoryProvisioningState::Provisioning);
        assert_eq!(result, Ok(RepositoryProvisioningState::Provisioning));
    }

    #[test]
    fn provisioning_state_legal_active_to_deleting() {
        let result = RepositoryProvisioningState::Active
            .transition_to(RepositoryProvisioningState::Deleting);
        assert_eq!(result, Ok(RepositoryProvisioningState::Deleting));
    }

    #[test]
    fn provisioning_state_legal_deleting_to_failed() {
        let result = RepositoryProvisioningState::Deleting
            .transition_to(RepositoryProvisioningState::Failed);
        assert_eq!(result, Ok(RepositoryProvisioningState::Failed));
    }

    #[test]
    fn provisioning_state_illegal_provisioning_to_deleting() {
        let result = RepositoryProvisioningState::Provisioning
            .transition_to(RepositoryProvisioningState::Deleting);
        assert_eq!(result, Err(RepositoryProvisioningState::Provisioning));
    }

    #[test]
    fn provisioning_state_illegal_provisioning_to_provisioning() {
        let result = RepositoryProvisioningState::Provisioning
            .transition_to(RepositoryProvisioningState::Provisioning);
        assert_eq!(result, Err(RepositoryProvisioningState::Provisioning));
    }

    #[test]
    fn provisioning_state_illegal_active_to_provisioning() {
        let result = RepositoryProvisioningState::Active
            .transition_to(RepositoryProvisioningState::Provisioning);
        assert_eq!(result, Err(RepositoryProvisioningState::Active));
    }

    #[test]
    fn provisioning_state_illegal_active_to_failed() {
        let result = RepositoryProvisioningState::Active
            .transition_to(RepositoryProvisioningState::Failed);
        assert_eq!(result, Err(RepositoryProvisioningState::Active));
    }

    #[test]
    fn provisioning_state_illegal_active_to_active() {
        let result = RepositoryProvisioningState::Active
            .transition_to(RepositoryProvisioningState::Active);
        assert_eq!(result, Err(RepositoryProvisioningState::Active));
    }

    #[test]
    fn provisioning_state_illegal_failed_to_active() {
        let result = RepositoryProvisioningState::Failed
            .transition_to(RepositoryProvisioningState::Active);
        assert_eq!(result, Err(RepositoryProvisioningState::Failed));
    }

    #[test]
    fn provisioning_state_illegal_failed_to_deleting() {
        let result = RepositoryProvisioningState::Failed
            .transition_to(RepositoryProvisioningState::Deleting);
        assert_eq!(result, Err(RepositoryProvisioningState::Failed));
    }

    #[test]
    fn provisioning_state_illegal_failed_to_failed() {
        let result = RepositoryProvisioningState::Failed
            .transition_to(RepositoryProvisioningState::Failed);
        assert_eq!(result, Err(RepositoryProvisioningState::Failed));
    }

    #[test]
    fn provisioning_state_illegal_deleting_to_active() {
        let result = RepositoryProvisioningState::Deleting
            .transition_to(RepositoryProvisioningState::Active);
        assert_eq!(result, Err(RepositoryProvisioningState::Deleting));
    }

    #[test]
    fn provisioning_state_illegal_deleting_to_provisioning() {
        let result = RepositoryProvisioningState::Deleting
            .transition_to(RepositoryProvisioningState::Provisioning);
        assert_eq!(result, Err(RepositoryProvisioningState::Deleting));
    }

    #[test]
    fn provisioning_state_illegal_deleting_to_deleting() {
        let result = RepositoryProvisioningState::Deleting
            .transition_to(RepositoryProvisioningState::Deleting);
        assert_eq!(result, Err(RepositoryProvisioningState::Deleting));
    }

    #[test]
    fn repository_format_remote_name() {
        let name = Repository::format_remote_name("owner", "repo");
        assert_eq!(name, "owner/repo");
    }

    #[test]
    fn repository_format_remote_name_with_special_chars() {
        let name = Repository::format_remote_name("org-name", "my-project_1");
        assert_eq!(name, "org-name/my-project_1");
    }

    #[test]
    fn repository_format_remote_name_deterministic() {
        let name1 = Repository::format_remote_name("a", "b");
        let name2 = Repository::format_remote_name("a", "b");
        assert_eq!(name1, name2);
    }

    #[test]
    fn repository_construction() {
        let repo = Repository {
            id: RepositoryId::new(),
            project_id: ProjectId::new(),
            storage_id: RepositoryStorageId::new(),
            owner_id: UserId::new(),
            slug: "my-repo".to_string(),
            visibility: RepositoryVisibility::Public,
            lore_repository_id: Some(LoreRepositoryId::new("lr-1".to_string())),
            lore_remote_name: "owner/slug".to_string(),
            provisioning_state: RepositoryProvisioningState::Active,
            created_at: Utc::now(),
        };
        assert_eq!(repo.slug, "my-repo");
        assert!(repo.lore_repository_id.is_some());
    }

    #[test]
    fn repository_without_lore_id() {
        let repo = Repository {
            id: RepositoryId::new(),
            project_id: ProjectId::new(),
            storage_id: RepositoryStorageId::new(),
            owner_id: UserId::new(),
            slug: "new-repo".to_string(),
            visibility: RepositoryVisibility::Private,
            lore_repository_id: None,
            lore_remote_name: "owner/new-repo".to_string(),
            provisioning_state: RepositoryProvisioningState::Provisioning,
            created_at: Utc::now(),
        };
        assert!(repo.lore_repository_id.is_none());
        assert_eq!(repo.provisioning_state, RepositoryProvisioningState::Provisioning);
    }
}
