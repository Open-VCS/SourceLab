use std::sync::Arc;

use sourcelab_domain::lore::{
    ChangeSet, FileContent, HistoryPage, HistoryQuery, LoreIntegrationError,
    LoreRepositoryService, RepositoryHandle, RepositoryInfo, RepositoryLocation, RepositoryPath,
    Revision, RevisionSelector, TreeListing,
};

use crate::config::LoreLibConfig;
use crate::store::LoreStores;

/// In-process Lore adapter using `lore-revision` and `lore-storage` directly.
pub struct LoreLibAdapter {
    pub(crate) stores: LoreStores,
    pub(crate) config: LoreLibConfig,
}

impl LoreLibAdapter {
    /// Create a new adapter with initialized stores.
    #[must_use]
    pub fn new(stores: LoreStores, config: LoreLibConfig) -> Self {
        Self { stores, config }
    }
}

impl LoreRepositoryService for LoreLibAdapter {
    async fn create_repository(
        &self,
        _location: RepositoryLocation,
    ) -> Result<RepositoryInfo, LoreIntegrationError> {
        Err(LoreIntegrationError::UnsupportedOperation)
    }

    async fn open_repository(
        &self,
        _location: RepositoryLocation,
    ) -> Result<RepositoryHandle, LoreIntegrationError> {
        Err(LoreIntegrationError::UnsupportedOperation)
    }

    async fn validate_repository(
        &self,
        _repository: RepositoryHandle,
    ) -> Result<(), LoreIntegrationError> {
        Err(LoreIntegrationError::UnsupportedOperation)
    }

    async fn history(
        &self,
        _repository: RepositoryHandle,
        _query: HistoryQuery,
    ) -> Result<HistoryPage, LoreIntegrationError> {
        Err(LoreIntegrationError::UnsupportedOperation)
    }

    async fn revision(
        &self,
        _repository: RepositoryHandle,
        _selector: RevisionSelector,
    ) -> Result<Revision, LoreIntegrationError> {
        Err(LoreIntegrationError::UnsupportedOperation)
    }

    async fn tree(
        &self,
        _repository: RepositoryHandle,
        _selector: RevisionSelector,
        _path: RepositoryPath,
    ) -> Result<TreeListing, LoreIntegrationError> {
        Err(LoreIntegrationError::UnsupportedOperation)
    }

    async fn file(
        &self,
        _repository: RepositoryHandle,
        _selector: RevisionSelector,
        _path: RepositoryPath,
    ) -> Result<FileContent, LoreIntegrationError> {
        Err(LoreIntegrationError::UnsupportedOperation)
    }

    async fn compare(
        &self,
        _repository: RepositoryHandle,
        _base: RevisionSelector,
        _head: RevisionSelector,
    ) -> Result<ChangeSet, LoreIntegrationError> {
        Err(LoreIntegrationError::UnsupportedOperation)
    }

    async fn verify_integrity(
        &self,
        _repository: RepositoryHandle,
    ) -> Result<(), LoreIntegrationError> {
        Err(LoreIntegrationError::UnsupportedOperation)
    }

    async fn delete_repository(
        &self,
        _repository: RepositoryHandle,
    ) -> Result<(), LoreIntegrationError> {
        Err(LoreIntegrationError::UnsupportedOperation)
    }
}
