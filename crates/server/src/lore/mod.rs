//! Lore server process supervision.
//!
//! Manages a persistent `loreserver` child process with typed configuration,
//! TOML generation, health polling, and graceful shutdown.

mod config;
mod process;
pub mod toml;

pub use config::{LoreConfig, LoreConfigError};
pub use process::{LoreProcessManager, LoreStatus};
