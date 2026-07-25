//! Organisation, project, repository, and role-policy contracts.

use chrono::{DateTime, Utc};
use serde::{Deserialize, Serialize};

use crate::lore::LoreRepositoryId;
use crate::{
    MembershipId, OrganisationId, ProjectId, RepositoryCollaboratorId, RepositoryId,
    RepositoryStorageId, UserId,
};

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct Organisation {
    pub id: OrganisationId,
    pub slug: String,
    pub name: String,
    pub created_at: DateTime<Utc>,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize, utoipa::ToSchema)]
#[serde(rename_all = "snake_case")]
pub enum MembershipRole {
    Guest,
    Reporter,
    Developer,
    Maintainer,
    Owner,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize, utoipa::ToSchema)]
#[serde(rename_all = "snake_case")]
pub enum Permission {
    ViewRepository,
    CreateIssue,
    CommentOnIssue,
    PushRepository,
    ManageProject,
    AdministerRepository,
    ManageMemberships,
    ManageOrganisation,
}

impl MembershipRole {
    #[must_use]
    pub const fn allows(self, permission: Permission) -> bool {
        match (self, permission) {
            (Self::Guest, Permission::ViewRepository) => true,
            (Self::Guest, Permission::CreateIssue) => false,
            (Self::Guest, Permission::CommentOnIssue) => false,
            (Self::Guest, Permission::PushRepository) => false,
            (Self::Guest, Permission::ManageProject) => false,
            (Self::Guest, Permission::AdministerRepository) => false,
            (Self::Guest, Permission::ManageMemberships) => false,
            (Self::Guest, Permission::ManageOrganisation) => false,
            (Self::Reporter, Permission::ViewRepository) => true,
            (Self::Reporter, Permission::CreateIssue) => true,
            (Self::Reporter, Permission::CommentOnIssue) => true,
            (Self::Reporter, Permission::PushRepository) => false,
            (Self::Reporter, Permission::ManageProject) => false,
            (Self::Reporter, Permission::AdministerRepository) => false,
            (Self::Reporter, Permission::ManageMemberships) => false,
            (Self::Reporter, Permission::ManageOrganisation) => false,
            (Self::Developer, Permission::ViewRepository) => true,
            (Self::Developer, Permission::CreateIssue) => true,
            (Self::Developer, Permission::CommentOnIssue) => true,
            (Self::Developer, Permission::PushRepository) => true,
            (Self::Developer, Permission::ManageProject) => false,
            (Self::Developer, Permission::AdministerRepository) => false,
            (Self::Developer, Permission::ManageMemberships) => false,
            (Self::Developer, Permission::ManageOrganisation) => false,
            (Self::Maintainer, Permission::ViewRepository) => true,
            (Self::Maintainer, Permission::CreateIssue) => true,
            (Self::Maintainer, Permission::CommentOnIssue) => true,
            (Self::Maintainer, Permission::PushRepository) => true,
            (Self::Maintainer, Permission::ManageProject) => true,
            (Self::Maintainer, Permission::AdministerRepository) => true,
            (Self::Maintainer, Permission::ManageMemberships) => false,
            (Self::Maintainer, Permission::ManageOrganisation) => false,
            (Self::Owner, Permission::ViewRepository) => true,
            (Self::Owner, Permission::CreateIssue) => true,
            (Self::Owner, Permission::CommentOnIssue) => true,
            (Self::Owner, Permission::PushRepository) => true,
            (Self::Owner, Permission::ManageProject) => true,
            (Self::Owner, Permission::AdministerRepository) => true,
            (Self::Owner, Permission::ManageMemberships) => true,
            (Self::Owner, Permission::ManageOrganisation) => true,
        }
    }
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct Membership {
    pub id: MembershipId,
    pub organisation_id: OrganisationId,
    pub user_id: UserId,
    pub role: MembershipRole,
    pub created_at: DateTime<Utc>,
}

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
