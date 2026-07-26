//! SourceLab Lore adapter.
//! In-process Lore library adapter using direct `lore` and `lore_revision` API calls.
//! No gRPC, no loreserver process.

mod adapter;
mod config;
mod log;
mod protocol_host;

pub use adapter::LoreLibAdapter;
pub use config::LoreLibConfig;
pub use log::route_lore_logs;
pub use protocol_host::LoreProtocolHost;
pub use protocol_host::SourceLabAuthService;
