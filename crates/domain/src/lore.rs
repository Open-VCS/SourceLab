//! Typed, storage-opaque boundary to the Lore repository engine.

use std::future::Future;

use serde::{Deserialize, Serialize};

use crate::{RepositoryId, RepositoryStorageId};

#[derive(Debug, Clone, PartialEq, Eq, Hash, Serialize, Deserialize)]
#[serde(transparent)]
pub struct LoreRepositoryId(String);

impl LoreRepositoryId {
    #[must_use]
    pub fn new(value: String) -> Self {
        Self(value)
    }

    #[must_use]
    pub fn as_str(&self) -> &str {
        &self.0
    }
}

#[derive(Debug, Clone, PartialEq, Eq, Hash, Serialize, Deserialize)]
#[serde(transparent)]
pub struct LoreRevisionId(String);

impl LoreRevisionId {
    #[must_use]
    pub fn new(value: String) -> Self {
        Self(value)
    }

    #[must_use]
    pub fn as_str(&self) -> &str {
        &self.0
    }
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct RepositoryLocation {
    pub repository_id: RepositoryId,
    pub storage_id: RepositoryStorageId,
    pub remote_name: String,
    pub lore_repository_id: Option<LoreRepositoryId>,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct RepositoryHandle {
    pub repository_id: LoreRepositoryId,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct RepositoryInfo {
    pub handle: RepositoryHandle,
    pub integration_version: String,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub enum RevisionSelector {
    Branch(String),
    Revision(LoreRevisionId),
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(transparent)]
pub struct RepositoryPath(String);

impl RepositoryPath {
    /// Creates a root path representing the repository root directory.
    ///
    /// Root paths are a SourceLab-owned concept for tree traversal at the
    /// repository root. They are distinct from user-supplied paths parsed
    /// through `parse()`, which rejects empty and `.` paths.
    #[must_use]
    pub fn root() -> Self {
        Self(String::new())
    }

    /// Returns true if this path represents the repository root.
    #[must_use]
    pub fn is_root(&self) -> bool {
        self.0.is_empty()
    }

    pub fn parse(value: &str) -> Result<Self, LoreIntegrationError> {
        if value.is_empty()
            || value.starts_with('/')
            || value.starts_with('\\')
            || value.contains('\\')
            || value
                .split('/')
                .any(|part| part.is_empty() || part == "." || part == "..")
        {
            return Err(LoreIntegrationError::InvalidRepositoryPath);
        }
        Ok(Self(value.to_owned()))
    }

    #[must_use]
    pub fn as_str(&self) -> &str {
        &self.0
    }
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct HistoryQuery {
    pub limit: u32,
    pub cursor: Option<LoreRevisionId>,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct HistoryPage {
    pub revisions: Vec<Revision>,
    pub next_cursor: Option<LoreRevisionId>,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct Revision {
    pub id: LoreRevisionId,
    pub summary: String,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct TreeListing {
    pub entries: Vec<TreeEntry>,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct TreeEntry {
    pub path: RepositoryPath,
    pub kind: TreeEntryKind,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum TreeEntryKind {
    File,
    Directory,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct FileContent {
    pub bytes: Vec<u8>,
    pub is_binary: bool,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct ChangeSet {
    pub entries: Vec<ChangeEntry>,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct ChangeEntry {
    pub path: RepositoryPath,
    pub kind: ChangeKind,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum ChangeKind {
    Added,
    Modified,
    Deleted,
}

#[derive(Debug, thiserror::Error)]
pub enum LoreIntegrationError {
    #[error("Lore repository was not found")]
    RepositoryNotFound,
    #[error("Lore repository is in an invalid state")]
    InvalidRepositoryState,
    #[error("Lore revision selector is invalid")]
    InvalidRevisionSelector,
    #[error("Lore repository path is invalid")]
    InvalidRepositoryPath,
    #[error("Lore operation is unsupported")]
    UnsupportedOperation,
    #[error("Lore repository is busy")]
    RepositoryBusy,
    #[error("Lore repository integrity check failed")]
    IntegrityFailure,
    #[error("Lore storage operation failed")]
    StorageFailure,
    #[error("Lore resource limit was exceeded")]
    ResourceLimitExceeded,
    #[error("Lore version is incompatible")]
    IncompatibleVersion,
    #[error("Lore integration failed")]
    Internal,
}

pub trait LoreRepositoryService: Send + Sync {
    fn create_repository(
        &self,
        location: RepositoryLocation,
    ) -> impl Future<Output = Result<RepositoryInfo, LoreIntegrationError>> + Send;

    fn open_repository(
        &self,
        location: RepositoryLocation,
    ) -> impl Future<Output = Result<RepositoryHandle, LoreIntegrationError>> + Send;

    fn validate_repository(
        &self,
        repository: RepositoryHandle,
    ) -> impl Future<Output = Result<(), LoreIntegrationError>> + Send;

    fn history(
        &self,
        repository: RepositoryHandle,
        query: HistoryQuery,
    ) -> impl Future<Output = Result<HistoryPage, LoreIntegrationError>> + Send;

    fn revision(
        &self,
        repository: RepositoryHandle,
        selector: RevisionSelector,
    ) -> impl Future<Output = Result<Revision, LoreIntegrationError>> + Send;

    fn tree(
        &self,
        repository: RepositoryHandle,
        selector: RevisionSelector,
        path: RepositoryPath,
    ) -> impl Future<Output = Result<TreeListing, LoreIntegrationError>> + Send;

    fn file(
        &self,
        repository: RepositoryHandle,
        selector: RevisionSelector,
        path: RepositoryPath,
    ) -> impl Future<Output = Result<FileContent, LoreIntegrationError>> + Send;

    fn compare(
        &self,
        repository: RepositoryHandle,
        base: RevisionSelector,
        head: RevisionSelector,
    ) -> impl Future<Output = Result<ChangeSet, LoreIntegrationError>> + Send;

    fn verify_integrity(
        &self,
        repository: RepositoryHandle,
    ) -> impl Future<Output = Result<(), LoreIntegrationError>> + Send;

    fn delete_repository(
        &self,
        repository: RepositoryHandle,
    ) -> impl Future<Output = Result<(), LoreIntegrationError>> + Send;
}
