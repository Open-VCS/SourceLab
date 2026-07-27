//! SeaORM entity definitions.
//!
//! These are persistence models. They must not become the public API or core
//! domain model. Use explicit mapping between HTTP DTOs, domain models
//! and these entities.

pub mod app_metadata;
pub mod issue;
pub mod issue_comment;
pub mod lore_token;
pub mod membership;
pub mod organisation;
pub mod project;
pub mod pull_request;
pub mod repository;
pub mod repository_collaborator;
pub mod schema_version;
pub mod session;
pub mod user;

pub use app_metadata::Entity as AppMetadata;
pub use issue::Entity as Issue;
pub use issue_comment::Entity as IssueComment;
pub use lore_token::Entity as LoreToken;
pub use membership::Entity as Membership;
pub use organisation::Entity as Organisation;
pub use project::Entity as Project;
pub use pull_request::Entity as PullRequest;
pub use repository::Entity as RepositoryEntity;
pub use repository_collaborator::Entity as RepositoryCollaborator;
pub use schema_version::Entity as SchemaVersion;
pub use session::Entity as Session;
pub use user::Entity as User;
