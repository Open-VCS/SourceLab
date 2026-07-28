//! Environment variable lookup for config injection.

use std::collections::HashMap;

/// A trait for looking up environment variables, enabling test injection.
pub trait EnvLookup {
    /// Returns the value of the environment variable `key`, or `None` if unset.
    fn var(&self, key: &str) -> Option<String>;
}

/// A lookup backed by a `HashMap` for deterministic tests.
#[derive(Default)]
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

impl EnvLookup for MapEnvLookup {
    fn var(&self, key: &str) -> Option<String> {
        self.vars.get(key).cloned()
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn test_map_env_default_is_empty() {
        let lookup = MapEnvLookup::new();
        assert!(lookup.var("ANYTHING").is_none());
    }

    #[test]
    fn test_map_env_insert_and_retrieve() {
        let mut lookup = MapEnvLookup::new();
        lookup.insert("KEY", "value");
        assert_eq!(lookup.var("KEY"), Some("value".to_string()));
    }
}
