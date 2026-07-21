//! SeaORM entity definitions.
//!
//! These are persistence models. They must not become the public API or core
//! domain model. Use explicit mapping between HTTP DTOs, domain models,
//! and these entities.

pub mod app_metadata;
pub mod schema_version;

pub use app_metadata::Entity as AppMetadata;
pub use schema_version::Entity as SchemaVersion;
