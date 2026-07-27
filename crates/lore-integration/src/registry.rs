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

#[cfg(test)]
mod tests {
    use super::*;
    use sourcelab_domain::lore::{LoreRepositoryId, RepositoryHandle};
    use std::path::PathBuf;

    fn make_handle(id: &str) -> RepositoryHandle {
        RepositoryHandle {
            repository_id: LoreRepositoryId::new(id.to_string()),
        }
    }

    #[tokio::test]
    async fn new_registry_is_empty() {
        let reg = RepositoryRegistry::new();
        assert_eq!(reg.len().await, 0);
        assert!(reg.is_empty().await);
    }

    #[tokio::test]
    async fn register_and_resolve() {
        let reg = RepositoryRegistry::new();
        let handle = make_handle("test-id");
        let path = PathBuf::from("/tmp/test");
        reg.register(&handle, path.clone()).await;
        let resolved = reg.resolve(&handle).await.unwrap();
        assert_eq!(resolved, path);
    }

    #[tokio::test]
    async fn resolve_unknown_handle_returns_error() {
        let reg = RepositoryRegistry::new();
        let handle = make_handle("unknown");
        let err = reg.resolve(&handle).await.unwrap_err();
        assert!(matches!(err, LoreIntegrationError::RepositoryNotFound));
    }

    #[tokio::test]
    async fn unregister_removes_handle() {
        let reg = RepositoryRegistry::new();
        let handle = make_handle("test-id");
        reg.register(&handle, PathBuf::from("/tmp/test")).await;
        reg.unregister(&handle).await;
        let err = reg.resolve(&handle).await.unwrap_err();
        assert!(matches!(err, LoreIntegrationError::RepositoryNotFound));
    }

    #[tokio::test]
    async fn len_after_register_and_unregister() {
        let reg = RepositoryRegistry::new();
        let h1 = make_handle("id1");
        let h2 = make_handle("id2");
        assert_eq!(reg.len().await, 0);
        reg.register(&h1, PathBuf::from("/tmp/1")).await;
        assert_eq!(reg.len().await, 1);
        reg.register(&h2, PathBuf::from("/tmp/2")).await;
        assert_eq!(reg.len().await, 2);
        reg.unregister(&h1).await;
        assert_eq!(reg.len().await, 1);
    }

    #[tokio::test]
    async fn default_impl_is_empty() {
        let reg = RepositoryRegistry::default();
        assert!(reg.is_empty().await);
    }

    #[tokio::test]
    async fn concurrent_access() {
        let reg = RepositoryRegistry::new();
        let mut handles = Vec::new();
        for i in 0..10 {
            let reg = reg.clone();
            handles.push(tokio::spawn(async move {
                let handle = make_handle(&format!("id-{i}"));
                reg.register(&handle, PathBuf::from(format!("/tmp/{i}"))).await;
                let resolved = reg.resolve(&handle).await.unwrap();
                assert_eq!(resolved, PathBuf::from(format!("/tmp/{i}")));
            }));
        }
        for h in handles {
            h.await.unwrap();
        }
        assert_eq!(reg.len().await, 10);
    }

    #[tokio::test]
    async fn register_overwrites_existing() {
        let reg = RepositoryRegistry::new();
        let handle = make_handle("test-id");
        reg.register(&handle, PathBuf::from("/tmp/old")).await;
        reg.register(&handle, PathBuf::from("/tmp/new")).await;
        let resolved = reg.resolve(&handle).await.unwrap();
        assert_eq!(resolved, PathBuf::from("/tmp/new"));
    }
}
