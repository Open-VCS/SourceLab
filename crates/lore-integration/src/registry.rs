//! Workspace cache registry.
//!
//! Maps `RepositoryHandle` identifiers to trusted filesystem workspace paths.
//! Paths are only registered through `create` or `open` operations;
//! user-provided repository IDs are never turned into physical paths.

use std::collections::HashMap;
use std::path::PathBuf;
use std::sync::Arc;

use sourcelab_domain::lore::{LoreIntegrationError, RepositoryHandle};
use tokio::sync::RwLock;

/// Registry mapping repository handles to workspace cache paths.
///
/// This registry is owned by the adapter and resolves handles to trusted
/// paths that were registered at `create` or `open` time.
#[derive(Clone)]
pub struct RepositoryRegistry {
    inner: Arc<RwLock<HashMap<String, PathBuf>>>,
}

impl RepositoryRegistry {
    /// Creates a new empty registry.
    #[must_use]
    pub fn new() -> Self {
        Self {
            inner: Arc::new(RwLock::new(HashMap::new())),
        }
    }

    /// Registers a repository handle with its workspace cache path.
    pub async fn register(&self, handle: &RepositoryHandle, path: PathBuf) {
        let mut map = self.inner.write().await;
        map.insert(handle.repository_id.as_str().to_string(), path);
    }

    /// Resolves a repository handle to its workspace cache path.
    ///
    /// # Errors
    ///
    /// Returns `Err(LoreIntegrationError::RepositoryNotFound)` if the
    /// handle is not registered.
    pub async fn resolve(
        &self,
        handle: &RepositoryHandle,
    ) -> Result<PathBuf, LoreIntegrationError> {
        let map = self.inner.read().await;
        map.get(handle.repository_id.as_str())
            .cloned()
            .ok_or(LoreIntegrationError::RepositoryNotFound)
    }

    /// Removes a repository handle from the registry.
    pub async fn unregister(&self, handle: &RepositoryHandle) {
        let mut map = self.inner.write().await;
        map.remove(handle.repository_id.as_str());
    }

    /// Returns the number of registered repositories.
    pub async fn len(&self) -> usize {
        let map = self.inner.read().await;
        map.len()
    }

    /// Returns true if the registry is empty.
    pub async fn is_empty(&self) -> bool {
        let map = self.inner.read().await;
        map.is_empty()
    }
}

impl Default for RepositoryRegistry {
    fn default() -> Self {
        Self::new()
    }
}
