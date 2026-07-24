//! SourceLab in-process Lore adapter.
//!
//! Uses `lore-revision` and `lore-storage` library crates directly instead of
//! spawning a child process or connecting via gRPC. Replaces both the
//! `LoreCliAdapter` and the managed loreserver process.

mod adapter;
mod config;
mod store;

pub use adapter::LoreLibAdapter;
pub use store::initialize_stores;
pub use config::LoreLibConfig;
