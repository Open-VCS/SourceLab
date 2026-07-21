//! Organisation, project, repository, and role-policy contracts.

use chrono::{DateTime, Utc};
use serde::{Deserialize, Serialize};

use crate::{MembershipId, OrganisationId, ProjectId, RepositoryId, RepositoryStorageId, UserId};

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize, utoipa::ToSchema)]
pub struct Organisation {
    #[schema(value_type = String)]
    pub id: OrganisationId,
    pub slug: String,
    pub name: String,
    #[schema(value_type = String)]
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

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize, utoipa::ToSchema)]
pub struct Membership {
    #[schema(value_type = String)]
    pub id: MembershipId,
    #[schema(value_type = String)]
    pub organisation_id: OrganisationId,
    #[schema(value_type = String)]
    pub user_id: UserId,
    pub role: MembershipRole,
    #[schema(value_type = String)]
    pub created_at: DateTime<Utc>,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize, utoipa::ToSchema)]
pub struct Project {
    #[schema(value_type = String)]
    pub id: ProjectId,
    #[schema(value_type = String)]
    pub organisation_id: OrganisationId,
    pub slug: String,
    pub name: String,
    #[schema(value_type = String)]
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

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize, utoipa::ToSchema)]
pub struct Repository {
    #[schema(value_type = String)]
    pub id: RepositoryId,
    #[schema(value_type = String)]
    pub project_id: ProjectId,
    #[schema(value_type = String)]
    pub storage_id: RepositoryStorageId,
    pub slug: String,
    pub visibility: RepositoryVisibility,
    #[schema(value_type = String)]
    pub created_at: DateTime<Utc>,
}
