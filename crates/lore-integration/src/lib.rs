//! SourceLab Lore CLI Adapter
//!
//! Typed adapter bridging SourceLab's domain layer to the real Lore repository
//! engine through `tokio::process::Command`. Implements `LoreRepositoryService`
//! by invoking the supplied Lore binary with explicit argv, bounded timeouts,
//! bounded concurrency, and deterministic NDJSON event parsing.
//!
//! # Safety
//!
//! This crate never spawns shell processes, links Lore crates, or exposes Lore
//! event types across the domain boundary. All repository paths are resolved
//! through a trusted workspace cache registry.

pub mod adapter;
pub mod config;
pub mod events;
pub mod provisioning;
pub mod registry;
pub mod runner;
pub mod version;

pub use adapter::LoreCliAdapter;
pub use config::LoreCliConfig;
pub use provisioning::{LoreProvisioningError, LoreProvisioningService};
pub use registry::RepositoryRegistry;
pub use version::LoreVersionInfo;
