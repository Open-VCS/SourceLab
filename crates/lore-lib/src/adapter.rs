use sourcelab_domain::lore::{
    ChangeSet, FileContent, HistoryPage, HistoryQuery, LoreIntegrationError,
    LoreRepositoryService, RepositoryHandle, RepositoryInfo, RepositoryLocation, RepositoryPath,
    Revision, RevisionSelector, TreeListing,
};

use crate::config::LoreLibConfig;
use crate::store::LoreStores;

pub struct LoreLibAdapter {
    pub(crate) stores: LoreStores,
    pub(crate) config: LoreLibConfig,
}

impl LoreLibAdapter {
    #[must_use]
    pub fn new(stores: LoreStores, config: LoreLibConfig) -> Self {
        Self { stores, config }
    }

    #[must_use]
    pub fn remote_url(&self, remote_name: &str) -> String {
        format!("lore://127.0.0.1:41337/{remote_name}")
    }

    #[must_use]
    pub fn workspace_path(&self, _storage_id: &str) -> std::path::PathBuf {
        self.config.data_root.clone()
    }

    pub async fn stage_files(
        &self,
        _workspace: &std::path::Path,
        _paths: &[&str],
    ) -> Result<(), LoreIntegrationError> {
        Err(LoreIntegrationError::UnsupportedOperation)
    }

    pub async fn commit(
        &self,
        _workspace: &std::path::Path,
        _message: &str,
    ) -> Result<String, LoreIntegrationError> {
        Err(LoreIntegrationError::UnsupportedOperation)
    }

    pub async fn push(&self, _workspace: &std::path::Path) -> Result<(), LoreIntegrationError> {
        Err(LoreIntegrationError::UnsupportedOperation)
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
