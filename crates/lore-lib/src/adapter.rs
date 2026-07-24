//! In-process Lore adapter using direct `lore` and `lore_revision` library calls.
//! No gRPC, no loreserver process.
//!
//! Every public Lore operation is serialized through [`LORE_CALL_GATE`] because
//! the Lore library manages process-global mutable state (store registries,
//! repository locks, and the FFI-level execution context).

use std::collections::HashMap;
use std::path::{Path, PathBuf};
use std::sync::Arc;

use lore_base::runtime::LORE_CONTEXT;
use lore_base::types::Partition;
use lore_revision::event::LoreEvent;
use lore_revision::event::revision_tree::LoreRevisionTreeChildEventData;
use lore_revision::interface::{
    ExecutionContext, LoreEventCallback, LoreGlobalArgs, LoreMetadata, LoreNodeType, LoreString,
};

use lore_revision::relay::EventDispatcher;
use lore_revision::repository::RepositoryAccess;
use tokio::sync::Mutex;
use tracing::{debug, error, info, warn};

use sourcelab_domain::lore::{
    ChangeSet, FileContent, HistoryPage, HistoryQuery, LoreIntegrationError, LoreRepositoryId,
    LoreRepositoryService, LoreRevisionId, RepositoryHandle, RepositoryInfo, RepositoryLocation,
    RepositoryPath, Revision as LoreRevision, RevisionSelector, TreeEntry, TreeEntryKind,
    TreeListing,
};

use crate::config::LoreLibConfig;

// ---------------------------------------------------------------------------
// Globals
// ---------------------------------------------------------------------------

/// Global mutex serializing all direct Lore library calls.
///
/// The Lore library uses process-global mutable state (store registries,
/// FSLocks, the FFI execution context). Two concurrent async ops would
/// interfere; the gate ensures one operation completes before the next starts.
static LORE_CALL_GATE: tokio::sync::Mutex<()> = tokio::sync::Mutex::const_new(());

/// Metadata key for the commit-message summary.
const MESSAGE_KEY: &str = "message";

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

/// Build a [`LoreEventCallback`] that pushes every event into a shared `Vec`.
fn make_capture() -> (LoreEventCallback, Arc<Mutex<Vec<LoreEvent>>>) {
    let events: Arc<Mutex<Vec<LoreEvent>>> = Arc::new(Mutex::new(Vec::new()));
    let events_clone = events.clone();
    let callback: LoreEventCallback = Some(Box::new(move |event: &LoreEvent| {
        // Non-blocking try_lock: in the unlikely event of contention the
        // event is silently dropped. The captured vector is only ever
        // contended when the caller reads it after the operation completes
        // and the library's async dispatch has finished firing callbacks.
        if let Ok(mut guard) = events_clone.try_lock() {
            guard.push(event.clone());
        }
    }));
    (callback, events)
}

/// Build [`LoreGlobalArgs`] for a local, offline, read-only operation against
/// a repository at `path`.
fn globals_for(path: &Path) -> LoreGlobalArgs {
    LoreGlobalArgs {
        repository_path: LoreString::from_str(path.to_str().unwrap_or("")),
        offline: 1,
        local: 1,
        no_gc: 1,
        ..Default::default()
    }
}

/// Extract the first `Metadata` event matching `key` as a `String`.
fn find_metadata(events: &[LoreEvent], key: &str) -> Option<String> {
    events.iter().find_map(|e| {
        if let LoreEvent::Metadata(data) = e {
            if data.key.as_str() == key {
                match &data.value {
                    LoreMetadata::String(s) => Some(s.as_str().to_string()),
                    _ => None,
                }
            } else {
                None
            }
        } else {
            None
        }
    })
}

/// Extract all children from `LoreRevisionTreeChild` events.
fn collect_children(
    events: &[LoreEvent],
    correlation_id: u64,
) -> Vec<LoreRevisionTreeChildEventData> {
    events
        .iter()
        .filter_map(|e| {
            if let LoreEvent::RevisionTreeChild(data) = e {
                if data.id == correlation_id {
                    Some(data.clone())
                } else {
                    None
                }
            } else {
                None
            }
        })
        .collect()
}

/// Extract the first `RevisionTreeLoaded` handle id.
fn find_tree_handle(events: &[LoreEvent]) -> Option<u64> {
    events.iter().find_map(|e| {
        if let LoreEvent::RevisionTreeLoaded(data) = e {
            Some(data.handle_id)
        } else {
            None
        }
    })
}

/// Extract the first `StorageOpened` handle id.
fn find_storage_handle(events: &[LoreEvent]) -> Option<u64> {
    events.iter().find_map(|e| {
        if let LoreEvent::StorageOpened(data) = e {
            Some(data.handle_id)
        } else {
            None
        }
    })
}

/// Map a library error embedded in a `Complete` event to a domain error.
fn map_complete_error(
    error_detail: &lore_revision::event::LoreErrorDetail,
) -> LoreIntegrationError {
    let msg = error_detail.message.as_str().to_lowercase();
    if msg.contains("not found") || msg.contains("no such") {
        LoreIntegrationError::RepositoryNotFound
    } else if msg.contains("limit") || msg.contains("resource") {
        LoreIntegrationError::ResourceLimitExceeded
    } else {
        LoreIntegrationError::StorageFailure
    }
}

// ---------------------------------------------------------------------------
// Internal state
// ---------------------------------------------------------------------------

#[derive(Clone)]
struct OpenRepository {
    workspace: PathBuf,
    partition: Partition,
}

struct LoreLibAdapterInner {
    config: LoreLibConfig,
    repositories: Mutex<HashMap<String, OpenRepository>>, // keyed by storage_id
}

// ---------------------------------------------------------------------------
// Public adapter
// ---------------------------------------------------------------------------

/// In-process Lore adapter that calls `lore` and `lore_revision` public APIs
/// directly. All public repository operations are serialized through a global
/// mutex to protect the Lore library's process-global state.
#[derive(Clone)]
pub struct LoreLibAdapter {
    inner: Arc<LoreLibAdapterInner>,
}

impl LoreLibAdapter {
    /// Create a new adapter instance.
    ///
    /// Validates `LORE_USE_SERVICE` is not set (would indicate an external
    /// server mode this adapter does not support), creates the workspace and
    /// temp directories, and returns a ready-to-use adapter.
    pub fn new(config: LoreLibConfig) -> Result<Self, LoreIntegrationError> {
        if std::env::var("LORE_USE_SERVICE").unwrap_or_default() == "1" {
            return Err(LoreIntegrationError::Internal);
        }

        std::fs::create_dir_all(&config.workspace_root).map_err(|e| {
            error!(
                path = %config.workspace_root.display(),
                error = %e,
                "failed to create workspace root"
            );
            LoreIntegrationError::Internal
        })?;

        std::fs::create_dir_all(&config.temp_root).map_err(|e| {
            error!(
                path = %config.temp_root.display(),
                error = %e,
                "failed to create temp root"
            );
            LoreIntegrationError::Internal
        })?;

        info!("LoreLibAdapter initialized");

        Ok(Self {
            inner: Arc::new(LoreLibAdapterInner {
                config,
                repositories: Mutex::new(HashMap::new()),
            }),
        })
    }

    /// Build the remote URL for a named remote.
    pub fn remote_url(&self, remote_name: &str) -> String {
        format!("lore://127.0.0.1:41337/{remote_name}")
    }

    /// Return the configured workspace root path.
    pub fn workspace_path(&self, _storage_id: &str) -> PathBuf {
        self.inner.config.workspace_root.clone()
    }

    /// Stage files in a workspace (unsupported in the in-process adapter).
    pub async fn stage_files(
        &self,
        _workspace: &Path,
        _paths: &[&str],
    ) -> Result<(), LoreIntegrationError> {
        Err(LoreIntegrationError::UnsupportedOperation)
    }

    /// Commit staged changes (unsupported in the in-process adapter).
    pub async fn commit(
        &self,
        _workspace: &Path,
        _message: &str,
    ) -> Result<String, LoreIntegrationError> {
        Err(LoreIntegrationError::UnsupportedOperation)
    }

    /// Push changes to a remote (unsupported in the in-process adapter).
    pub async fn push(&self, _workspace: &Path) -> Result<(), LoreIntegrationError> {
        Err(LoreIntegrationError::UnsupportedOperation)
    }

    // -----------------------------------------------------------------------
    // Internal helpers
    // -----------------------------------------------------------------------

    /// Resolve a repository handle to its workspace path and partition.
    async fn resolve_repository(
        &self,
        handle: &RepositoryHandle,
    ) -> Result<OpenRepository, LoreIntegrationError> {
        let guard = self.inner.repositories.lock().await;
        let id = handle.repository_id.as_str();
        guard
            .get(id)
            .cloned()
            .ok_or(LoreIntegrationError::RepositoryNotFound)
    }

    /// Resolve a `RevisionSelector` to a `Hash`.
    async fn resolve_revision_hash(
        &self,
        workspace: &Path,
        selector: &RevisionSelector,
    ) -> Result<lore_base::types::Hash, LoreIntegrationError> {
        match selector {
            RevisionSelector::Revision(id) => {
                let globals = globals_for(workspace);
                let (callback, captured) = make_capture();
                let args = lore::revision::LoreRevisionInfoArgs {
                    revision: LoreString::from_str(id.as_str()),
                    delta: 0,
                    metadata: 0,
                };

                let status = lore::revision::info(globals, args, callback).await;
                if status != 0 {
                    return Err(LoreIntegrationError::InvalidRevisionSelector);
                }

                let guard = captured.lock().await;
                for event in guard.iter() {
                    if let LoreEvent::RevisionInfo(data) = event {
                        return Ok(data.revision);
                    }
                }
                Err(LoreIntegrationError::InvalidRevisionSelector)
            }
            RevisionSelector::Branch(name) => {
                let globals = globals_for(workspace);
                let (callback, captured) = make_capture();
                let args = lore::revision::LoreRevisionHistoryArgs {
                    branch: LoreString::from_str(name),
                    length: 1,
                    ..Default::default()
                };

                let status = lore::revision::history(globals, args, callback).await;
                if status != 0 {
                    return Err(LoreIntegrationError::InvalidRevisionSelector);
                }

                let guard = captured.lock().await;
                for event in guard.iter() {
                    if let LoreEvent::RevisionHistoryEntry(data) = event {
                        return Ok(data.revision);
                    }
                }
                Err(LoreIntegrationError::InvalidRevisionSelector)
            }
        }
    }

    /// Open a storage handle against a workspace, returning the handle id
    /// captured from the `StorageOpened` event.
    async fn open_storage(&self, workspace: &Path) -> Result<u64, LoreIntegrationError> {
        let globals = globals_for(workspace);
        let (callback, captured) = make_capture();
        let args = lore::storage::open::LoreStorageOpenArgs {
            repository_path: LoreString::from_str(workspace.to_str().unwrap_or("")),
            in_memory: 0,
            ..Default::default()
        };

        let status = lore::storage::open::open(globals, args, callback).await;
        if status != 0 {
            return Err(LoreIntegrationError::StorageFailure);
        }

        find_storage_handle(&captured.lock().await).ok_or(LoreIntegrationError::StorageFailure)
    }

    /// Close a storage handle by id.
    async fn close_storage(&self, handle_id: u64) -> Result<(), LoreIntegrationError> {
        let globals = LoreGlobalArgs::default();
        let (callback, _captured) = make_capture();
        let store = lore::storage::handle::LoreStore { handle_id };
        let args = lore::storage::close::LoreStorageCloseArgs { handle: store };

        let status = lore::storage::close::close(globals, args, callback).await;
        if status != 0 {
            warn!(handle = handle_id, "storage close returned non-zero status");
        }
        Ok(())
    }

    /// Load a revision tree handle, returning the handle id from the
    /// `RevisionTreeLoaded` event.
    async fn load_revision_tree(
        &self,
        workspace: &Path,
        store_handle: u64,
        partition: Partition,
        revision_hash: lore_base::types::Hash,
    ) -> Result<u64, LoreIntegrationError> {
        let globals = globals_for(workspace);
        let (callback, captured) = make_capture();
        let store = lore::storage::handle::LoreStore {
            handle_id: store_handle,
        };
        let args = lore::revision_tree::load::LoreRevisionTreeLoadArgs {
            store,
            repository: partition,
            revision_hash,
        };

        let status = lore::revision_tree::load::load(globals, args, callback).await;
        if status != 0 {
            return Err(LoreIntegrationError::InvalidRevisionSelector);
        }

        find_tree_handle(&captured.lock().await).ok_or(LoreIntegrationError::Internal)
    }

    /// Close a revision tree handle.
    async fn close_revision_tree(&self, tree_handle: u64) -> Result<(), LoreIntegrationError> {
        let globals = LoreGlobalArgs::default();
        let (callback, _captured) = make_capture();
        let handle = lore::revision_tree::handle::LoreRevisionTree {
            handle_id: tree_handle,
        };
        let args = lore::revision_tree::close::LoreRevisionTreeCloseArgs {
            id: 0,
            handle,
        };

        let status = lore::revision_tree::close::close(globals, args, callback).await;
        if status != 0 {
            warn!(handle = tree_handle, "revision tree close returned non-zero status");
        }
        Ok(())
    }
}

// ---------------------------------------------------------------------------
// LoreRepositoryService implementation
// ---------------------------------------------------------------------------

impl LoreRepositoryService for LoreLibAdapter {
    async fn create_repository(
        &self,
        _location: RepositoryLocation,
    ) -> Result<RepositoryInfo, LoreIntegrationError> {
        Err(LoreIntegrationError::UnsupportedOperation)
    }

    async fn open_repository(
        &self,
        location: RepositoryLocation,
    ) -> Result<RepositoryHandle, LoreIntegrationError> {
        let _gate = LORE_CALL_GATE.lock().await;

        let storage_id_str = location.storage_id.to_string();
        let workspace = self.inner.config.workspace_root.join(&storage_id_str);

        // Require that the workspace already exists.
        if !workspace.join(".lore").is_dir() && !workspace.join(".urc").is_dir() {
            warn!(path = %workspace.display(), "repository workspace not found");
            return Err(LoreIntegrationError::RepositoryNotFound);
        }

        let globals = globals_for(&workspace);
        let (callback, _captured) = make_capture();
        let execution = Arc::new(ExecutionContext::new_client(
            globals,
            EventDispatcher::new(callback),
        ));

        // Load the repository to verify it's valid and capture its partition id.
        let partition = LORE_CONTEXT
            .scope(execution, async {
                match lore_revision::repository::load_and_connect(
                    &workspace,
                    RepositoryAccess::ReadOnly,
                )
                .await
                {
                    Ok(repo) => {
                        let pid = repo.id;
                        debug!(partition = ?pid, "repository loaded");
                        // Drop the repo to release its file lock.
                        drop(repo);
                        Ok(pid)
                    }
                    Err(e) => {
                        warn!(error = %e, "failed to load repository");
                        Err(LoreIntegrationError::RepositoryNotFound)
                    }
                }
            })
            .await
            .map_err(|_| LoreIntegrationError::RepositoryNotFound)?;

        let handle = RepositoryHandle {
            repository_id: LoreRepositoryId::new(storage_id_str.clone()),
        };

        self.inner
            .repositories
            .lock()
            .await
            .insert(storage_id_str, OpenRepository { workspace, partition });

        info!("repository opened");
        Ok(handle)
    }

    async fn validate_repository(
        &self,
        _repository: RepositoryHandle,
    ) -> Result<(), LoreIntegrationError> {
        // The repository is validated at open time.
        Ok(())
    }

    async fn history(
        &self,
        repository: RepositoryHandle,
        query: HistoryQuery,
    ) -> Result<HistoryPage, LoreIntegrationError> {
        let _gate = LORE_CALL_GATE.lock().await;
        let repo = self.resolve_repository(&repository).await?;

        let cursor_hash = query
            .cursor
            .as_ref()
            .map(|c| c.as_str().to_string())
            .unwrap_or_default();

        let globals = globals_for(&repo.workspace);
        let (callback, captured) = make_capture();
        let args = lore::revision::LoreRevisionHistoryArgs {
            revision: LoreString::from_str(&cursor_hash),
            length: query.limit + 1, // +1 for pagination lookahead
            ..Default::default()
        };

        let status = lore::revision::history(globals, args, callback).await;
        if status != 0 {
            let guard = captured.lock().await;
            let error_detail = guard
                .iter()
                .find_map(|e| {
                    if let LoreEvent::Complete(data) = e {
                        Some(data.error.clone())
                    } else {
                        None
                    }
                })
                .unwrap_or_default();
            return Err(map_complete_error(&error_detail));
        }

        let guard = captured.lock().await;

        // Collect revision entries with their metadata.
        let mut revisions: Vec<LoreRevision> = Vec::new();
        let mut summary = String::new();

        for event in guard.iter() {
            match event {
                LoreEvent::RevisionHistoryEntry(entry) => {
                    let rev_id = LoreRevisionId::new(entry.revision.to_string());
                    revisions.push(LoreRevision {
                        id: rev_id,
                        summary: summary.clone(),
                    });
                    summary.clear();
                }
                LoreEvent::Metadata(meta) if meta.key.as_str() == MESSAGE_KEY => {
                    if let LoreMetadata::String(s) = &meta.value {
                        summary = s.as_str().to_string();
                    }
                }
                _ => {}
            }
        }

        // Apply cursor skip: if we queried from a specific cursor, the first
        // entry is that cursor revision and should be skipped.
        if query.cursor.is_some() && !revisions.is_empty() {
            revisions.remove(0);
        }

        // Pagination: determine has_more and trim to limit.
        let has_more = revisions.len() > query.limit as usize;
        if has_more {
            revisions.truncate(query.limit as usize);
        }

        let next_cursor = revisions.last().map(|r| {
            LoreRevisionId::new(r.id.as_str().to_string())
        });

        Ok(HistoryPage {
            revisions,
            next_cursor,
        })
    }

    async fn revision(
        &self,
        repository: RepositoryHandle,
        selector: RevisionSelector,
    ) -> Result<LoreRevision, LoreIntegrationError> {
        let _gate = LORE_CALL_GATE.lock().await;
        let repo = self.resolve_repository(&repository).await?;

        let revision_str = match &selector {
            RevisionSelector::Revision(id) => id.as_str().to_string(),
            RevisionSelector::Branch(_) => String::new(),
        };

        let globals = globals_for(&repo.workspace);
        let (callback, captured) = make_capture();

        let args = lore::revision::LoreRevisionInfoArgs {
            revision: LoreString::from_str(&revision_str),
            delta: 0,
            metadata: 1,
        };

        let status = lore::revision::info(globals, args, callback).await;
        if status != 0 {
            return Err(LoreIntegrationError::InvalidRevisionSelector);
        }

        let guard = captured.lock().await;

        let id = guard
            .iter()
            .find_map(|e| {
                if let LoreEvent::RevisionInfo(data) = e {
                    Some(LoreRevisionId::new(data.revision.to_string()))
                } else {
                    None
                }
            })
            .ok_or(LoreIntegrationError::InvalidRevisionSelector)?;

        let summary = find_metadata(&guard, MESSAGE_KEY).unwrap_or_default();

        Ok(LoreRevision { id, summary })
    }

    async fn tree(
        &self,
        repository: RepositoryHandle,
        selector: RevisionSelector,
        path: RepositoryPath,
    ) -> Result<TreeListing, LoreIntegrationError> {
        let _gate = LORE_CALL_GATE.lock().await;
        let repo = self.resolve_repository(&repository).await?;

        // Resolve the revision to a hash.
        let revision_hash = self.resolve_revision_hash(&repo.workspace, &selector).await?;

        // Open storage handle.
        let store_handle = self.open_storage(&repo.workspace).await?;

        // Load revision tree.
        let tree_handle = self
            .load_revision_tree(&repo.workspace, store_handle, repo.partition, revision_hash)
            .await
            .map_err(|e| {
                let _ = self.close_storage(store_handle);
                e
            })?;

        let result = self.tree_impl(&repo.workspace, tree_handle, path).await;

        // Close tree then storage (reverse order).
        let _ = self.close_revision_tree(tree_handle).await;
        let _ = self.close_storage(store_handle).await;

        result
    }

    async fn file(
        &self,
        repository: RepositoryHandle,
        selector: RevisionSelector,
        path: RepositoryPath,
    ) -> Result<FileContent, LoreIntegrationError> {
        let _gate = LORE_CALL_GATE.lock().await;
        let repo = self.resolve_repository(&repository).await?;

        // Resolve the revision to a hash.
        let revision_hash = self.resolve_revision_hash(&repo.workspace, &selector).await?;

        // Open storage handle.
        let store_handle = self.open_storage(&repo.workspace).await?;

        // Load revision tree.
        let tree_handle = self
            .load_revision_tree(&repo.workspace, store_handle, repo.partition, revision_hash)
            .await
            .map_err(|e| {
                let _ = self.close_storage(store_handle);
                e
            })?;

        let result = self
            .file_impl(
                &repo.workspace,
                tree_handle,
                store_handle,
                &repo.partition,
                path,
            )
            .await;

        // Close tree then storage (reverse order).
        let _ = self.close_revision_tree(tree_handle).await;
        let _ = self.close_storage(store_handle).await;

        result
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

// ---------------------------------------------------------------------------
// Private tree & file implementations
// ---------------------------------------------------------------------------

impl LoreLibAdapter {
    /// Resolve a path against a loaded revision tree and collect children.
    async fn tree_impl(
        &self,
        workspace: &Path,
        tree_handle: u64,
        path: RepositoryPath,
    ) -> Result<TreeListing, LoreIntegrationError> {
        let globals = globals_for(workspace);
        let (callback, captured) = make_capture();
        let tree = lore::revision_tree::handle::LoreRevisionTree {
            handle_id: tree_handle,
        };

        let path_str = path.as_str();
        let resolve_args = lore::revision_tree::resolve_path::LoreRevisionTreeResolvePathArgs {
            id: 1,
            handle: tree,
            path: LoreString::from_str(if path.is_root() { "" } else { path_str }),
        };

        let status = lore::revision_tree::resolve_path::resolve_path(
            globals.clone(),
            resolve_args,
            callback,
        )
        .await;

        if status != 0 {
            return Err(LoreIntegrationError::InvalidRepositoryPath);
        }

        let guard = captured.lock().await;

        // Find the resolved node id from the ResolvePathComplete event.
        let node_id = guard
            .iter()
            .find_map(|e| {
                if let LoreEvent::RevisionTreeResolvePathComplete(data) = e {
                    if data.error_code == lore_revision::event::LoreErrorCode::None {
                        Some(data.node_id)
                    } else {
                        None
                    }
                } else {
                    None
                }
            })
            .ok_or(LoreIntegrationError::InvalidRepositoryPath)?;

        // Now list children of that node.
        let (callback2, captured2) = make_capture();
        let list_args =
            lore::revision_tree::list_children::LoreRevisionTreeListChildrenArgs {
                id: 2,
                handle: tree,
                parent_node_id: node_id,
            };

        let status2 = lore::revision_tree::list_children::list_children(
            globals,
            list_args,
            callback2,
        )
        .await;

        if status2 != 0 {
            return Err(LoreIntegrationError::InvalidRepositoryPath);
        }

        let child_guard = captured2.lock().await;
        let children = collect_children(&child_guard, 2);

        let entries: Vec<TreeEntry> = children
            .iter()
            .map(|child| {
                let kind = match child.kind {
                    k if k == LoreNodeType::File as u32 => TreeEntryKind::File,
                    _ => TreeEntryKind::Directory,
                };
                let child_path = if path.is_root() {
                    child.name.as_str().to_string()
                } else {
                    format!("{}/{}", path_str, child.name.as_str())
                };
                let entry_path =
                    RepositoryPath::parse(&child_path).unwrap_or_else(|_| RepositoryPath::root());
                TreeEntry {
                    path: entry_path,
                    kind,
                }
            })
            .collect();

        Ok(TreeListing { entries })
    }

    /// Read file content from a revision tree.
    async fn file_impl(
        &self,
        workspace: &Path,
        tree_handle: u64,
        store_handle: u64,
        partition: &Partition,
        path: RepositoryPath,
    ) -> Result<FileContent, LoreIntegrationError> {
        let globals = globals_for(workspace);
        let tree = lore::revision_tree::handle::LoreRevisionTree {
            handle_id: tree_handle,
        };

        // Resolve path to node.
        let (callback, captured) = make_capture();
        let path_str = path.as_str();
        let resolve_args = lore::revision_tree::resolve_path::LoreRevisionTreeResolvePathArgs {
            id: 1,
            handle: tree,
            path: LoreString::from_str(path_str),
        };

        let status =
            lore::revision_tree::resolve_path::resolve_path(globals.clone(), resolve_args, callback)
                .await;

        if status != 0 {
            return Err(LoreIntegrationError::InvalidRepositoryPath);
        }

        let guard = captured.lock().await;

        // Get the node id from resolve result.
        let node_id = guard
            .iter()
            .find_map(|e| {
                if let LoreEvent::RevisionTreeResolvePathComplete(data) = e {
                    if data.error_code == lore_revision::event::LoreErrorCode::None {
                        Some(data.node_id)
                    } else {
                        None
                    }
                } else {
                    None
                }
            })
            .ok_or(LoreIntegrationError::InvalidRepositoryPath)?;

        // Get node info to check it's a file and get its address.
        let (callback2, captured2) = make_capture();
        let info_args = lore::revision_tree::node_info::LoreRevisionTreeNodeInfoArgs {
            id: 2,
            handle: tree,
            node_id,
        };

        let status2 =
            lore::revision_tree::node_info::node_info(globals.clone(), info_args, callback2).await;

        if status2 != 0 {
            return Err(LoreIntegrationError::InvalidRepositoryPath);
        }

        let info_guard = captured2.lock().await;

        let node_info = info_guard
            .iter()
            .find_map(|e| {
                if let LoreEvent::RevisionTreeNodeInfo(data) = e {
                    if data.error_code == lore_revision::event::LoreErrorCode::None {
                        Some(data.clone())
                    } else {
                        None
                    }
                } else {
                    None
                }
            })
            .ok_or(LoreIntegrationError::InvalidRepositoryPath)?;

        // Verify it's a file node.
        if node_info.kind != LoreNodeType::File as u32 {
            return Err(LoreIntegrationError::InvalidRepositoryPath);
        }

        // Verify file size is within limits.
        let max_size = self.inner.config.max_file_size;
        if node_info.size > max_size {
            return Err(LoreIntegrationError::ResourceLimitExceeded);
        }

        // Create a temp directory for file extraction.
        let temp_id = uuid::Uuid::new_v4();
        let temp_dir = self.inner.config.temp_root.join(temp_id.to_string());
        tokio::fs::create_dir_all(&temp_dir)
            .await
            .map_err(|_| LoreIntegrationError::StorageFailure)?;

        // Prepare the output path in the temp dir (same filename as requested).
        let file_name = path_str.split('/').last().unwrap_or("content");
        let output_path = temp_dir.join(file_name);

        // Extract file using storage get_file.
        let store = lore::storage::handle::LoreStore {
            handle_id: store_handle,
        };

        let (callback3, captured3) = make_capture();
        let get_file_args = lore::storage::get_file::LoreStorageGetFileArgs {
            handle: store,
            items: lore_revision::interface::LoreArray::from_vec(vec![
                lore::storage::get_file::LoreStorageGetFileItem {
                    id: 3,
                    partition: *partition,
                    address: node_info.address,
                    path: LoreString::from_path(&output_path),
                    local_cache: 0,
                },
            ]),
        };

        let status3 =
            lore::storage::get_file::get_file(globals, get_file_args, callback3).await;

        // Check for errors.
        let has_error = if status3 != 0 {
            true
        } else {
            let g3 = captured3.lock().await;
            g3.iter().any(|e| {
                if let LoreEvent::StorageGetItemComplete(data) = e {
                    data.error_code != lore_revision::event::LoreErrorCode::None
                } else {
                    false
                }
            })
        };

        if has_error {
            let _ = tokio::fs::remove_dir_all(&temp_dir).await;
            return Err(LoreIntegrationError::StorageFailure);
        }

        // Read the extracted file.
        let bytes = tokio::fs::read(&output_path).await.map_err(|e| {
            error!(path = %output_path.display(), error = %e, "failed to read extracted file");
            let _ = tokio::fs::remove_dir_all(&temp_dir);
            LoreIntegrationError::StorageFailure
        })?;

        // Detect binary content (null byte heuristic).
        let is_binary = bytes.contains(&0);

        // Clean up temp dir.
        let _ = tokio::fs::remove_dir_all(&temp_dir).await;

        Ok(FileContent { bytes, is_binary })
    }
}
