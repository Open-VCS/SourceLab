//! Lore server process supervision.
//!
//! Manages a persistent `loreserver` child process with typed configuration,
//! TOML generation, health polling, and graceful shutdown.

mod config;
pub mod env;
mod process;
pub mod toml;

pub use config::{LoreConfig, LoreConfigError};
pub use env::{EnvLookup, MapEnvLookup};
pub use process::{LoreProcessManager, LoreStatus};
