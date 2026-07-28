//! SourceLab domain types and traits.
//!
//! This crate contains the core domain model, error types, and repository traits.
//! It must not depend on SeaORM, actix-web, or any persistence-specific crate.

pub mod lore;
pub use lore::{
    ChangeEntry, ChangeKind, ChangeSet, FileContent, HistoryPage, HistoryQuery,
    LoreIntegrationError, LoreRepositoryId, LoreRepositoryService, LoreRevisionId,
    RepositoryHandle, RepositoryInfo, RepositoryLocation, RepositoryPath, Revision,
    RevisionSelector, TreeEntry, TreeEntryKind, TreeListing,
};
pub use sourcelab_primitives::{IssueFilterParams, PaginatedResponse, PaginationParams};
pub use sourcelab_primitives::{DomainError, Result};
    pub use sourcelab_primitives::{
    CommentId, IssueId, LoreTokenId, MembershipId, OrganisationId, ProjectId, PullRequestId,
    RepositoryCollaboratorId, RepositoryId, RepositoryStorageId, SessionId, UserId,
};
pub use sourcelab_primitives::{
    ComponentHealth, ComponentStatus, DatabaseDiagnostics, DiagnosticsResponse, HealthResponse,
    HealthStatus, LoreDiagnostics, LoreStatus, ReadinessResponse,
};
