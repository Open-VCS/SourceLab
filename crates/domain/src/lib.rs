//! SourceLab domain types and traits.
//!
//! This crate contains the core domain model, error types, and repository traits.
//! It must not depend on SeaORM, actix-web, or any persistence-specific crate.

pub mod access;
pub mod identity;
pub mod issues;
pub mod lore;
pub mod lore_token;
pub mod pull_requests;
pub mod services;

pub use access::{
    CollaboratorRole, Membership, MembershipRole, Organisation, Permission, Project, Repository,
    RepositoryCollaborator, RepositoryProvisioningState, RepositoryVisibility,
};
pub use sourcelab_primitives::{DomainError, Result};
    pub use sourcelab_primitives::{
    CommentId, IssueId, LoreTokenId, MembershipId, OrganisationId, ProjectId, PullRequestId,
    RepositoryCollaboratorId, RepositoryId, RepositoryStorageId, SessionId, UserId,
};
pub use identity::{Session, User};
    pub use issues::{Issue, IssueComment, IssueState};
    pub use lore::{
    ChangeEntry, ChangeKind, ChangeSet, FileContent, HistoryPage, HistoryQuery,
    LoreIntegrationError, LoreRepositoryId, LoreRepositoryService, LoreRevisionId,
    RepositoryHandle, RepositoryInfo, RepositoryLocation, RepositoryPath, Revision,
    RevisionSelector, TreeEntry, TreeEntryKind, TreeListing,
    };
    pub use lore_token::{LoreScope, LoreScopeSet, LoreToken};
    pub use sourcelab_primitives::{IssueFilterParams, PaginatedResponse, PaginationParams};
    pub use pull_requests::{PullRequest, PullRequestState};
pub use sourcelab_primitives::{
    ComponentHealth, ComponentStatus, DatabaseDiagnostics, DiagnosticsResponse, HealthResponse,
    HealthStatus, LoreDiagnostics, LoreStatus, ReadinessResponse,
};
