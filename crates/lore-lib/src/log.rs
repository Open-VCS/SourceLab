use tracing::{debug, error, info, trace, warn};

/// Routes Lore's internal log output through the `tracing` system.
/// Call once during server startup before any Lore operations.
pub fn route_lore_logs() {
    lore_base::log::set_log_callback(Some(lore_log_dispatch));
}

fn lore_log_dispatch(level: lore_base::log::LoreLogLevel, location: &str, message: &str) {
    match level {
        lore_base::log::LoreLogLevel::None | lore_base::log::LoreLogLevel::Trace => {
            trace!(target: "lore", "[{location}] {message}");
        }
        lore_base::log::LoreLogLevel::Debug => {
            debug!(target: "lore", "[{location}] {message}");
        }
        lore_base::log::LoreLogLevel::Info => {
            info!(target: "lore", "[{location}] {message}");
        }
        lore_base::log::LoreLogLevel::Warn => {
            warn!(target: "lore", "[{location}] {message}");
        }
        lore_base::log::LoreLogLevel::Error => {
            error!(target: "lore", "[{location}] {message}");
        }
    }
}
