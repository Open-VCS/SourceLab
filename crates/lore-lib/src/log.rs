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

#[cfg(test)]
mod tests {
    use super::*;

    /// Calling route_lore_logs() multiple times must not panic.
    #[test]
    fn route_lore_logs_called_once() {
        route_lore_logs();
        // Second call is safe — set_log_callback replaces the previous.
        route_lore_logs();
    }

    #[test]
    fn dispatch_trace_level() {
        lore_log_dispatch(lore_base::log::LoreLogLevel::Trace, "test.rs:10", "trace msg");
    }

    #[test]
    fn dispatch_none_level() {
        lore_log_dispatch(lore_base::log::LoreLogLevel::None, "mod.rs:1", "none msg");
    }

    #[test]
    fn dispatch_debug_level() {
        lore_log_dispatch(lore_base::log::LoreLogLevel::Debug, "dbg.rs:5", "debug msg");
    }

    #[test]
    fn dispatch_info_level() {
        lore_log_dispatch(lore_base::log::LoreLogLevel::Info, "info.rs:3", "info msg");
    }

    #[test]
    fn dispatch_warn_level() {
        lore_log_dispatch(lore_base::log::LoreLogLevel::Warn, "warn.rs:7", "warn msg");
    }

    #[test]
    fn dispatch_error_level() {
        lore_log_dispatch(lore_base::log::LoreLogLevel::Error, "err.rs:1", "error msg");
    }

    #[test]
    fn dispatch_empty_message() {
        lore_log_dispatch(lore_base::log::LoreLogLevel::Info, "empty.rs", "");
    }

    #[test]
    fn dispatch_empty_location() {
        lore_log_dispatch(lore_base::log::LoreLogLevel::Warn, "", "no location");
    }
}
