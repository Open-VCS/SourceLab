//! Core primitives for SourceLab: branded IDs, domain errors, pagination, and health types.
//!
//! This crate has no SourceLab-internal dependencies.

pub mod error;
pub mod health;
pub mod id;
pub mod pagination;

pub use error::{DomainError, Result};
pub use id::{
    CommentId, IssueId, LoreTokenId, MembershipId, OrganisationId, ProjectId, PullRequestId,
    RepositoryCollaboratorId, RepositoryId, RepositoryStorageId, SessionId, UserId,
};
pub use health::{
    ComponentHealth, ComponentStatus, DatabaseDiagnostics, DiagnosticsResponse, HealthResponse,
    HealthStatus, LoreDiagnostics, LoreStatus, ReadinessResponse,
};
pub use pagination::{IssueFilterParams, PaginatedResponse, PaginationParams};
