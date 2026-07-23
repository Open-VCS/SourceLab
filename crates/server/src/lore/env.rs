//! Environment variable lookup for config injection.

use std::collections::HashMap;
use std::path::PathBuf;
use std::time::Duration;

/// A trait for looking up environment variables, enabling test injection.
pub trait EnvLookup {
    /// Returns the value of the environment variable `key`, or `None` if unset.
    fn var(&self, key: &str) -> Option<String>;
}

/// Production env lookup backed by `std::env::var`.
pub(crate) struct StdEnvLookup;

impl EnvLookup for StdEnvLookup {
    fn var(&self, key: &str) -> Option<String> {
        std::env::var(key).ok()
    }
}

/// A lookup backed by a `HashMap` for deterministic tests.
pub struct MapEnvLookup {
    vars: HashMap<String, String>,
}

impl MapEnvLookup {
    /// Creates a new empty map.
    pub fn new() -> Self {
        Self {
            vars: HashMap::new(),
        }
    }

    /// Inserts a key-value pair.
    pub fn insert(&mut self, key: impl Into<String>, value: impl Into<String>) {
        self.vars.insert(key.into(), value.into());
    }
}

impl Default for MapEnvLookup {
    fn default() -> Self {
        Self::new()
    }
}

impl EnvLookup for MapEnvLookup {
    fn var(&self, key: &str) -> Option<String> {
        self.vars.get(key).cloned()
    }
}

/// Helper to parse a boolean env var value.
pub(crate) fn env_bool(lookup: &impl EnvLookup, key: &str) -> bool {
    lookup
        .var(key)
        .map(|v| v == "true" || v == "1")
        .unwrap_or(false)
}

/// Helper to parse a string env var with a default.
pub(crate) fn env_str(lookup: &impl EnvLookup, key: &str, default: &str) -> String {
    lookup.var(key).unwrap_or_else(|| default.to_string())
}

/// Helper to parse a path env var with a default.
pub(crate) fn env_path(lookup: &impl EnvLookup, key: &str, default: &str) -> PathBuf {
    PathBuf::from(env_str(lookup, key, default))
}

/// Helper to parse a u16 env var with a default.
pub(crate) fn env_u16(lookup: &impl EnvLookup, key: &str, default: u16) -> u16 {
    lookup
        .var(key)
        .and_then(|v| v.parse().ok())
        .unwrap_or(default)
}

/// Helper to parse a Duration-from-secs env var with a default.
pub(crate) fn env_duration_secs(lookup: &impl EnvLookup, key: &str, default: u64) -> Duration {
    let secs_key = format!("{key}_SECS");
    let secs = env_u16(lookup, &secs_key, default as u16);
    Duration::from_secs(secs as u64)
}

/// Helper to parse a usize env var with a default.
pub(crate) fn env_usize(lookup: &impl EnvLookup, key: &str, default: usize) -> usize {
    lookup
        .var(key)
        .and_then(|v| v.parse().ok())
        .unwrap_or(default)
}
