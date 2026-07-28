//! Repository management crate for SourceLab.
//!
//! This crate owns the service trait, repository adapters, and mapping
//! layer for project, repository, and collaborator persistence.

pub mod mapping;
pub mod repo;
pub mod service;
pub mod types;

pub use repo::{ProjectRepository, RepositoryRepository};
pub use service::repository::RepositoryService;
pub use types::{
    CollaboratorRole, Project, ProjectId, Repository, RepositoryCollaborator,
    RepositoryCollaboratorId, RepositoryId, RepositoryProvisioningState, RepositoryStorageId,
    RepositoryVisibility,
};
