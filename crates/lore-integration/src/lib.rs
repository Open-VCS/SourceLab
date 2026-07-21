//! SourceLab Lore Repository Service Adapter
//!
//! This crate provides a typed adapter that bridges SourceLab's domain layer
//! to the real Lore repository engine. It implements the `LoreRepositoryService`
//! trait using direct Rust crate linking (no subprocess, no FFI).
//!
//! ## Integration Architecture
//!
//! The adapter wraps Lore's async Rust API and provides:
//! - Typed error mapping from Lore errors to `LoreIntegrationError`
//! - Cancellation support via `CancellationToken`
//! - Timeout enforcement per operation
//! - Version readiness checks
//! - Event collection from Lore's callback system
//!
//! ## Safety
//!
//! This crate never spawns `loreserver` subprocesses, shells out to CLI tools,
//! or exposes internal Lore types across the domain boundary.

pub mod adapter;
pub mod error;
pub mod event_collector;
pub mod version;

pub use adapter::LoreAdapter;
pub use error::LoreAdapterError;
pub use version::LoreVersionInfo;
