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

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn lore_repository_id_construction() {
        let id = LoreRepositoryId::new("repo-123".to_string());
        assert_eq!(id.as_str(), "repo-123");
    }

    #[test]
    fn lore_repository_id_display() {
        let id = LoreRepositoryId::new("my-repo".to_string());
        assert_eq!(format!("{:?}", id), "LoreRepositoryId(\"my-repo\")");
    }

    #[test]
    fn lore_revision_id_construction() {
        let id = LoreRevisionId::new("abc123".to_string());
        assert_eq!(id.as_str(), "abc123");
    }

    #[test]
    fn lore_revision_id_empty() {
        let id = LoreRevisionId::new(String::new());
        assert_eq!(id.as_str(), "");
    }

    #[test]
    fn lore_revision_id_valid_uuid() {
        let uuid_str = "550e8400-e29b-41d4-a716-446655440000";
        let id = LoreRevisionId::new(uuid_str.to_string());
        assert_eq!(id.as_str(), uuid_str);
    }

    #[test]
    fn revision_selector_variants() {
        let branch = RevisionSelector::Branch("main".to_string());
        let rev = RevisionSelector::Revision(LoreRevisionId::new("r1".to_string()));
        match branch {
            RevisionSelector::Branch(ref name) => assert_eq!(name, "main"),
            _ => panic!("expected Branch"),
        }
        match rev {
            RevisionSelector::Revision(ref id) => assert_eq!(id.as_str(), "r1"),
            _ => panic!("expected Revision"),
        }
    }

    #[test]
    fn tree_entry_kind_variants() {
        assert_eq!(TreeEntryKind::File as u8, 0);
        assert_eq!(TreeEntryKind::Directory as u8, 1);
        assert_ne!(TreeEntryKind::File, TreeEntryKind::Directory);
    }

    #[test]
    fn change_kind_variants() {
        assert_ne!(ChangeKind::Added, ChangeKind::Modified);
        assert_ne!(ChangeKind::Added, ChangeKind::Deleted);
        assert_ne!(ChangeKind::Modified, ChangeKind::Deleted);
    }

    #[test]
    fn file_content_construction() {
        let fc = FileContent {
            bytes: vec![104, 101, 108, 108, 111],
            is_binary: false,
        };
        assert_eq!(fc.bytes, b"hello");
        assert!(!fc.is_binary);

        let binary = FileContent {
            bytes: vec![0, 1, 2],
            is_binary: true,
        };
        assert!(binary.is_binary);
    }

    #[test]
    fn repository_path_parse_valid() {
        let path = RepositoryPath::parse("src/lib.rs").unwrap();
        assert_eq!(path.as_str(), "src/lib.rs");
        assert!(!path.is_root());
    }

    #[test]
    fn repository_path_parse_unicode() {
        let path = RepositoryPath::parse("文件夹/文件.txt").unwrap();
        assert_eq!(path.as_str(), "文件夹/文件.txt");
    }

    #[test]
    fn repository_path_parse_long_path() {
        let long = "a/".repeat(50) + "file.rs";
        let path = RepositoryPath::parse(&long).unwrap();
        assert_eq!(path.as_str(), &long);
    }

    #[test]
    fn repository_path_root() {
        let path = RepositoryPath::root();
        assert!(path.is_root());
        assert_eq!(path.as_str(), "");
    }

    #[test]
    fn repository_path_parse_rejects_absolute() {
        assert!(matches!(
        RepositoryPath::parse("/absolute/path"),
        Err(LoreIntegrationError::InvalidRepositoryPath)
    ));
    }

    #[test]
    fn repository_path_parse_rejects_backslash() {
        assert!(RepositoryPath::parse("folder\\file.rs").is_err());
        assert!(RepositoryPath::parse("\\network\\share").is_err());
    }

    #[test]
    fn repository_path_parse_rejects_double_dot() {
        assert!(RepositoryPath::parse("../escape").is_err());
        assert!(RepositoryPath::parse("a/../../b").is_err());
    }

    #[test]
    fn repository_path_parse_rejects_empty_components() {
        assert!(RepositoryPath::parse("a//b").is_err());
    }

    #[test]
    fn repository_location_structure() {
        let loc = RepositoryLocation {
            repository_id: crate::RepositoryId::new(),
            storage_id: crate::RepositoryStorageId::new(),
            remote_name: "test-remote".to_string(),
            lore_repository_id: Some(LoreRepositoryId::new("lr-1".to_string())),
        };
        assert_eq!(loc.remote_name, "test-remote");
        assert!(loc.lore_repository_id.is_some());
    }

    #[test]
    fn repository_handle_construction() {
        let handle = RepositoryHandle {
            repository_id: LoreRepositoryId::new("handle-1".to_string()),
        };
        assert_eq!(handle.repository_id.as_str(), "handle-1");
    }

    #[test]
    fn repository_info_construction() {
        let info = RepositoryInfo {
            handle: RepositoryHandle {
                repository_id: LoreRepositoryId::new("r1".to_string()),
            },
            integration_version: "1.0".to_string(),
        };
        assert_eq!(info.integration_version, "1.0");
    }

    #[test]
    fn history_query_construction() {
        let q = HistoryQuery {
            limit: 10,
            cursor: None,
        };
        assert_eq!(q.limit, 10);
        assert!(q.cursor.is_none());

        let q2 = HistoryQuery {
            limit: 50,
            cursor: Some(LoreRevisionId::new("cursor-1".to_string())),
        };
        assert_eq!(q2.limit, 50);
        assert!(q2.cursor.is_some());
    }

    #[test]
    fn history_page_construction() {
        let page = HistoryPage {
            revisions: vec![],
            next_cursor: None,
        };
        assert!(page.revisions.is_empty());

        let page2 = HistoryPage {
            revisions: vec![Revision {
                id: LoreRevisionId::new("r1".to_string()),
                summary: "initial commit".to_string(),
            }],
            next_cursor: Some(LoreRevisionId::new("next".to_string())),
        };
        assert_eq!(page2.revisions.len(), 1);
        assert_eq!(page2.revisions[0].summary, "initial commit");
        assert!(page2.next_cursor.is_some());
    }

    #[test]
    fn tree_listing_construction() {
        let listing = TreeListing {
            entries: vec![
                TreeEntry {
                    path: RepositoryPath::parse("readme.md").unwrap(),
                    kind: TreeEntryKind::File,
                },
            ],
        };
        assert_eq!(listing.entries.len(), 1);
        assert_eq!(listing.entries[0].path.as_str(), "readme.md");
    }

    #[test]
    fn change_set_construction() {
        let cs = ChangeSet {
            entries: vec![
                ChangeEntry {
                    path: RepositoryPath::parse("main.rs").unwrap(),
                    kind: ChangeKind::Modified,
                },
            ],
        };
        assert_eq!(cs.entries.len(), 1);
        assert_eq!(cs.entries[0].kind, ChangeKind::Modified);
    }

    #[test]
    fn lore_integration_error_repository_not_found() {
        let err = LoreIntegrationError::RepositoryNotFound;
        assert_eq!(err.to_string(), "Lore repository was not found");
    }

    #[test]
    fn lore_integration_error_invalid_repository_state() {
        let err = LoreIntegrationError::InvalidRepositoryState;
        assert_eq!(err.to_string(), "Lore repository is in an invalid state");
    }

    #[test]
    fn lore_integration_error_invalid_revision_selector() {
        let err = LoreIntegrationError::InvalidRevisionSelector;
        assert_eq!(err.to_string(), "Lore revision selector is invalid");
    }

    #[test]
    fn lore_integration_error_invalid_repository_path() {
        let err = LoreIntegrationError::InvalidRepositoryPath;
        assert_eq!(err.to_string(), "Lore repository path is invalid");
    }

    #[test]
    fn lore_integration_error_unsupported_operation() {
        let err = LoreIntegrationError::UnsupportedOperation;
        assert_eq!(err.to_string(), "Lore operation is unsupported");
    }

    #[test]
    fn lore_integration_error_repository_busy() {
        let err = LoreIntegrationError::RepositoryBusy;
        assert_eq!(err.to_string(), "Lore repository is busy");
    }

    #[test]
    fn lore_integration_error_integrity_failure() {
        let err = LoreIntegrationError::IntegrityFailure;
        assert_eq!(err.to_string(), "Lore repository integrity check failed");
    }

    #[test]
    fn lore_integration_error_storage_failure() {
        let err = LoreIntegrationError::StorageFailure;
        assert_eq!(err.to_string(), "Lore storage operation failed");
    }

    #[test]
    fn lore_integration_error_resource_limit_exceeded() {
        let err = LoreIntegrationError::ResourceLimitExceeded;
        assert_eq!(err.to_string(), "Lore resource limit was exceeded");
    }

    #[test]
    fn lore_integration_error_incompatible_version() {
        let err = LoreIntegrationError::IncompatibleVersion;
        assert_eq!(err.to_string(), "Lore version is incompatible");
    }

    #[test]
    fn lore_integration_error_internal() {
        let err = LoreIntegrationError::Internal;
        assert_eq!(err.to_string(), "Lore integration failed");
    }
}
