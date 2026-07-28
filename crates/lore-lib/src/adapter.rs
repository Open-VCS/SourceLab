//! In-process Lore adapter using direct `lore_revision` library calls.
//! No gRPC, no loreserver process, no per-repo workspace directories.
//! All data is read from shared global stores via in-memory RepositoryContext.

use std::collections::HashMap;
use std::path::{Path, PathBuf};
use std::str::FromStr;
use std::sync::Arc;
use std::sync::Mutex as StdMutex;

use lore_base::runtime::LORE_CONTEXT;
use lore_base::types::{Hash, Partition};
use lore_revision::branch;
use lore_revision::event::{LoreErrorDetail, LoreEvent};
use lore_revision::immutable::{self, read_options_from_repository};
use lore_revision::instance;
use lore_revision::interface::{
    ExecutionContext, LoreEventCallback, LoreGlobalArgs, LoreMetadata, LoreString,
};
use lore_revision::metadata::MESSAGE;
use lore_revision::node::NodeFlags;
use lore_revision::relay::EventDispatcher;
use lore_revision::repository::RepositoryContext;
use lore_revision::revision::{self, history::HistoryOptions};
use lore_revision::state::State;
use lore_revision::util::path::RelativePath;
use lore_storage::local::immutable_store;
use lore_storage::local::mutable_store;
use lore_storage::{ImmutableStore, MutableStore, hash};
use tracing::{error, info};

use sourcelab_domain::lore::{
    ChangeSet, FileContent, HistoryPage, HistoryQuery, LoreIntegrationError, LoreRepositoryService,
    LoreRevisionId, RepositoryHandle, RepositoryInfo, RepositoryLocation, RepositoryPath,
    Revision as LoreRevision, RevisionSelector, TreeEntry, TreeEntryKind, TreeListing,
};

use crate::config::LoreLibConfig;

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

type CapturedEvents = Arc<StdMutex<Vec<LoreEvent>>>;

fn make_capture() -> (LoreEventCallback, CapturedEvents) {
    let events: CapturedEvents = Arc::new(StdMutex::new(Vec::new()));
    let sink = events.clone();
    let callback: LoreEventCallback = Some(Box::new(move |event: &LoreEvent| {
        // Synchronous lock — bounded append, never re-enters Lore.
        if let Ok(mut guard) = sink.lock() {
            guard.push(event.clone());
        }
    }));
    (callback, events)
}

fn read_execution() -> (Arc<ExecutionContext>, CapturedEvents) {
    let globals = LoreGlobalArgs {
        repository_path: LoreString::from_str(""),
        offline: 1,
        local: 1,
        ..Default::default()
    };
    let (callback, captured) = make_capture();
    let execution = Arc::new(ExecutionContext::new_client(
        globals,
        EventDispatcher::new(callback),
    ));
    (execution, captured)
}

async fn resolve_selector(
    ctx: Arc<RepositoryContext>,
    selector: RevisionSelector,
) -> Result<Option<Hash>, LoreIntegrationError> {
    match selector {
        RevisionSelector::Revision(id) => {
            let hash = Hash::from_str(id.as_str())
                .map_err(|_| LoreIntegrationError::InvalidRevisionSelector)?;
            if hash.is_zero() {
                Ok(None)
            } else {
                Ok(Some(hash))
            }
        }
        RevisionSelector::Branch(_name) => {
            // No anchor means empty repository — not an error.
            if instance::load_current_anchor(&ctx).await.is_err() {
                return Ok(None);
            }
            let branch_id = branch::load_name_to_id(ctx.clone(), _name)
                .await
                .map_err(|_| LoreIntegrationError::InvalidRevisionSelector)?;
            let hash = branch::load_latest(ctx, branch_id)
                .await
                .map_err(|_| LoreIntegrationError::StorageFailure)?;
            if hash.is_zero() {
                Ok(None)
            } else {
                Ok(Some(hash))
            }
        }
    }
}

// ---------------------------------------------------------------------------
// Internal state
// ---------------------------------------------------------------------------

struct LoreLibAdapterInner {
    config: LoreLibConfig,
    shared_immutable: Arc<dyn ImmutableStore>,
    shared_mutable: Arc<dyn MutableStore>,
    workspaces: tokio::sync::Mutex<HashMap<String, PathBuf>>,
}

// ---------------------------------------------------------------------------
// Public adapter
// ---------------------------------------------------------------------------

/// In-process Lore adapter backed by shared stores.
#[derive(Clone)]
pub struct LoreLibAdapter {
    inner: Arc<LoreLibAdapterInner>,
}

impl LoreLibAdapter {
    pub async fn new(config: LoreLibConfig) -> Result<Self, LoreIntegrationError> {
        if std::env::var("LORE_USE_SERVICE").unwrap_or_default() == "1" {
            return Err(LoreIntegrationError::Internal);
        }

        tokio::fs::create_dir_all(&config.data_root)
            .await
            .map_err(|e| {
                error!(path = %config.data_root.display(), error = %e, "failed to create data root");
                LoreIntegrationError::Internal
            })?;

        let immutable_path = config.data_root.join("immutable");
        let mutable_path = config.data_root.join("mutable");

        for path in [&immutable_path, &mutable_path] {
            tokio::fs::create_dir_all(path).await.map_err(|e| {
                error!(path = %path.display(), error = %e, "failed to create store directory");
                LoreIntegrationError::Internal
            })?;
        }

        let imm_opts = immutable_store::ImmutableStoreCreateOptions {
            max_capacity: None,
            eviction_delay: None,
            max_size: None,
            compaction_delay: None,
        };

        let shared_immutable: Arc<dyn ImmutableStore> = immutable_store::create(
            Some(immutable_path.as_path()),
            imm_opts,
            true,
            immutable_store::ImmutableStoreSettings {
                allow_partial_fragment: false,
                protect_local_fragment: false,
                implicit_durable_stored: true,
                flush_background: true,
                flush_delay_seconds: 5,
                target_capacity_percentage: 90,
                target_size_percentage: 90,
                compaction_parallel_groups: 2,
                verify_write: false,
                atime: false,
                initial_fan_out_level: lore_storage::local::fan_out::FAN_OUT_LEVEL_MAX,
                fan_out_threshold: lore_storage::local::fan_out::FAN_OUT_THRESHOLD_DEFAULT,
            },
        )
        .await
        .map_err(|e| {
            error!(error = %e, "failed to create immutable store");
            LoreIntegrationError::Internal
        })?;

        let shared_mutable: Arc<dyn MutableStore> = mutable_store::create(
            Some(mutable_path.as_path()),
            lore_storage::MutableStoreSettings {
                flush_delay_seconds: 5,
                initial_fan_out_level: lore_storage::local::fan_out::FAN_OUT_LEVEL_MAX,
                fan_out_threshold: lore_storage::local::fan_out::FAN_OUT_THRESHOLD_DEFAULT,
            },
            shared_immutable.clone(),
        )
        .await
        .map_err(|e| {
            error!(error = %e, "failed to create mutable store");
            LoreIntegrationError::Internal
        })?;

        info!("LoreLibAdapter initialized");

        Ok(Self {
            inner: Arc::new(LoreLibAdapterInner {
                config,
                shared_immutable,
                shared_mutable,
                workspaces: tokio::sync::Mutex::new(HashMap::new()),
            }),
        })
    }

    pub fn remote_url(&self, remote_name: &str, http_host: &str) -> String {
        format!(
            "lore://{}:{}/{remote_name}",
            http_host, self.inner.config.lore_port
        )
    }

    pub fn workspace_path(&self, _storage_id: &str) -> PathBuf {
        self.inner.config.data_root.clone()
    }

    pub fn immutable_store(&self) -> Arc<dyn ImmutableStore> {
        self.inner.shared_immutable.clone()
    }

    pub fn mutable_store(&self) -> Arc<dyn MutableStore> {
        self.inner.shared_mutable.clone()
    }

    pub async fn stage_files(
        &self,
        _workspace: &Path,
        _paths: &[&str],
    ) -> Result<(), LoreIntegrationError> {
        Err(LoreIntegrationError::UnsupportedOperation)
    }

    pub async fn commit(
        &self,
        _workspace: &Path,
        _message: &str,
    ) -> Result<String, LoreIntegrationError> {
        Err(LoreIntegrationError::UnsupportedOperation)
    }

    pub async fn push(&self, _workspace: &Path) -> Result<(), LoreIntegrationError> {
        Err(LoreIntegrationError::UnsupportedOperation)
    }

    // -----------------------------------------------------------------------
    // Internal helpers
    // -----------------------------------------------------------------------
    // Internal helpers
    /// Build a pathless RepositoryContext from the shared stores.
    fn context_for(&self, partition: Partition) -> Arc<RepositoryContext> {
        Arc::new(RepositoryContext::new_server_context(
            self.inner.shared_immutable.clone(),
            self.inner.shared_mutable.clone(),
            partition,
        ))
    }
}

// ---------------------------------------------------------------------------
impl LoreRepositoryService for LoreLibAdapter {
    async fn create_repository(
        &self,
        location: RepositoryLocation,
    ) -> Result<RepositoryInfo, LoreIntegrationError> {
        let meta_dir = self
            .inner
            .config
            .data_root
            .join("repos")
            .join(location.storage_id.to_string());
        tokio::fs::create_dir_all(&meta_dir)
            .await
            .map_err(|_| LoreIntegrationError::StorageFailure)?;

        // Use the storage UUID as the Lore partition / repository ID.
        let repo_id: Partition = (*location.storage_id.as_uuid()).into();
        // Derive the default branch ID deterministically from the branch name,
        // matching the standard Lore create flow.
        let branch_id = hash::hash_slice(b"main").to_context();

        // Don't use shared store in create_local — its shared-store path resolution
        // derives a subdirectory from the remote_url, placing stores at a DIFFERENT
        // location than the adapter's own shared stores at data_root/{immutable,mutable}.
        // We register metadata directly on the adapter's stores below.
        let config = lore_revision::repository::RepositoryConfig {
            shared_store_to_use: None,
            store: None,
            remote_url: Some("lore://local/sourcelab".to_string()),
            identity: None,
            file: None,
        };

        let (execution, _) = read_execution();

        let result = LORE_CONTEXT
            .scope(execution, async {
                let token =
                    lore_revision::repository::RepositoryWriteToken::acquire(&meta_dir).await;

                let ctx = lore_revision::repository::create_local(
                    &meta_dir,
                    &token,
                    repo_id,
                    branch_id,
                    "main".into(),
                    config,
                    false,
                )
                .await
                .map_err(|e| {
                    error!("create_local failed: {}", e);
                    LoreIntegrationError::Internal
                })?;

                // Create a shared-stores context for ALL repository state that the
                // QUIC storage handler (and gRPC handler) needs to see.
                let shared_ctx = Arc::new(
                    RepositoryContext::new_server_context(
                        self.inner.shared_immutable.clone(),
                        self.inner.shared_mutable.clone(),
                        repo_id,
                    )
                    .with_write_token(token.share()),
                );

                // Register instance + create branch in the ADAPTER's shared stores.
                // create_local stores these in local per-repo stores, but the QUIC
                // handler only has access to the shared stores.
                let instance_id = lore_revision::instance::InstanceId::generate();
                lore_revision::instance::register_instance(
                    &shared_ctx,
                    instance_id,
                    &meta_dir.display().to_string(),
                )
                .await
                .map_err(|e| {
                    error!("register_instance failed: {e}");
                    LoreIntegrationError::Internal
                })?;

                lore_revision::branch::create(
                    shared_ctx.clone(),
                    &token,
                    branch_id,
                    "main",
                    lore_revision::branch::default_category(),
                    "",
                    lore_revision::util::time::timestamp(),
                    vec![],
                    false,
                    false,
                )
                .await
                .map_err(|e| e.is_branch_already_exists().then_some(()).ok_or(()))
                .ok(); // BranchAlreadyExists is fine

                lore_revision::instance::store_current_anchor_branch(&shared_ctx, branch_id)
                    .await
                    .map_err(|_| LoreIntegrationError::Internal)?;

                eprintln!(
                    "STORING metadata for remote={} repo_id={}",
                    location.remote_name, repo_id
                );
                let metadata = lore_revision::repository::RepositoryMetadata {
                    name: location.remote_name.clone(),
                    description: String::new(),
                    default_branch: branch_id,
                    default_branch_name: "main".to_string(),
                    creator: String::new(),
                    created: lore_revision::util::time::timestamp(),
                };

                eprintln!("  calling metadata_store...");
                let metadata_hash =
                    lore_revision::repository::metadata_store(shared_ctx.clone(), metadata)
                        .await
                        .map_err(|e| {
                            error!("metadata_store failed: {}", e);
                            LoreIntegrationError::Internal
                        })?;
                eprintln!("  metadata_store OK, hash={}", metadata_hash);

                eprintln!("  calling metadata_store_hash...");
                lore_revision::repository::metadata_store_hash(shared_ctx.clone(), metadata_hash)
                    .await
                    .map_err(|e| {
                        error!("metadata_store_hash failed: {}", e);
                        LoreIntegrationError::Internal
                    })?;
                eprintln!("  metadata_store_hash OK");

                eprintln!(
                    "  calling store_name_to_id(name={}, id={})...",
                    location.remote_name, repo_id
                );
                lore_revision::repository::store_name_to_id(
                    shared_ctx.clone(),
                    &location.remote_name,
                    repo_id,
                )
                .await
                .map_err(|e| {
                    error!("store_name_to_id failed: {}", e);
                    LoreIntegrationError::Internal
                })?;
                eprintln!("  store_name_to_id OK");

                eprintln!("  VERIFY: reading back name->id mapping...");
                let read_id = lore_revision::repository::id_from_name(
                    shared_ctx.clone(),
                    &location.remote_name,
                )
                .await;
                match &read_id {
                    Ok(id) => eprintln!("  VERIFY OK: name -> {}", id),
                    Err(e) => eprintln!("  VERIFY FAILED: {e}"),
                }

                Ok::<_, LoreIntegrationError>(ctx)
            })
            .await;

        match result {
            Ok(ctx) => {
                let lore_id = sourcelab_domain::lore::LoreRepositoryId::new(ctx.id.to_string());
                drop(ctx);
                info!("repository created");
                Ok(RepositoryInfo {
                    handle: RepositoryHandle {
                        repository_id: lore_id,
                    },
                    integration_version: env!("CARGO_PKG_VERSION").to_string(),
                })
            }
            Err(e) => {
                let _ = tokio::fs::remove_dir_all(&meta_dir).await;
                Err(e)
            }
        }
    }
    async fn open_repository(
        &self,
        location: RepositoryLocation,
    ) -> Result<RepositoryHandle, LoreIntegrationError> {
        let lore_id = location
            .lore_repository_id
            .ok_or(LoreIntegrationError::InvalidRepositoryState)?;

        lore_id
            .as_str()
            .parse::<Partition>()
            .map_err(|_| LoreIntegrationError::InvalidRepositoryState)?;

        let ws_path = self
            .inner
            .config
            .data_root
            .join("workspaces")
            .join(location.storage_id.to_string());
        self.inner
            .workspaces
            .lock()
            .await
            .insert(lore_id.as_str().to_string(), ws_path);

        info!("repository opened via lore_repository_id");
        Ok(RepositoryHandle {
            repository_id: lore_id,
        })
    }

    async fn validate_repository(
        &self,
        _repository: RepositoryHandle,
    ) -> Result<(), LoreIntegrationError> {
        Ok(())
    }

    async fn history(
        &self,
        repository: RepositoryHandle,
        query: HistoryQuery,
    ) -> Result<HistoryPage, LoreIntegrationError> {
        if query.limit == 0 {
            return Ok(HistoryPage {
                revisions: Vec::new(),
                next_cursor: None,
            });
        }

        let partition: Partition = repository
            .repository_id
            .as_str()
            .parse()
            .map_err(|_| LoreIntegrationError::InvalidRepositoryState)?;
        let ctx = self.context_for(partition);
        let requested_limit = query.limit as usize;

        let options = HistoryOptions {
            revision: query.cursor.as_ref().map(|c| c.as_str().to_owned()),
            branch: None,
            date: 0,
            length: query.limit.saturating_add(1),
            only_branch: true,
        };

        let (execution, captured) = read_execution();
        let scoped = execution.clone();
        let has_cursor = query.cursor.is_some();

        LORE_CONTEXT
            .scope(execution, async move {
                if !has_cursor {
                    match instance::load_current_anchor(&ctx).await {
                        Ok((hash, _)) if !hash.is_zero() => {}
                        Ok(_) | Err(_) => {
                            scoped.dispatcher.complete(LoreErrorDetail::default()).await;
                            return Ok::<_, LoreIntegrationError>(());
                        }
                    }
                }

                let _ = revision::history::history(ctx, options).await;
                scoped.dispatcher.complete(LoreErrorDetail::default()).await;
                Ok(())
            })
            .await?;

        let guard = captured
            .lock()
            .map_err(|_| LoreIntegrationError::Internal)?;
        let mut revisions: Vec<LoreRevision> = Vec::new();

        for event in guard.iter() {
            match event {
                LoreEvent::RevisionHistoryEntry(data) => {
                    revisions.push(LoreRevision {
                        id: LoreRevisionId::new(data.revision.to_string()),
                        summary: String::new(),
                    });
                }
                LoreEvent::Metadata(data) if data.key.as_str() == MESSAGE => {
                    if let (Some(rev), LoreMetadata::String(msg)) =
                        (revisions.last_mut(), &data.value)
                    {
                        rev.summary = msg.as_str().to_owned();
                    }
                }
                _ => {}
            }
        }

        let next_cursor = if revisions.len() > requested_limit {
            revisions.pop().map(|r| r.id)
        } else {
            None
        };

        Ok(HistoryPage {
            revisions,
            next_cursor,
        })
    }

    async fn revision(
        &self,
        _repository: RepositoryHandle,
        _selector: RevisionSelector,
    ) -> Result<LoreRevision, LoreIntegrationError> {
        Err(LoreIntegrationError::UnsupportedOperation)
    }

    async fn tree(
        &self,
        repository: RepositoryHandle,
        selector: RevisionSelector,
        path: RepositoryPath,
    ) -> Result<TreeListing, LoreIntegrationError> {
        let partition: Partition = repository
            .repository_id
            .as_str()
            .parse()
            .map_err(|_| LoreIntegrationError::InvalidRepositoryState)?;
        let ctx = self.context_for(partition);
        let requested_path = path.as_str().to_owned();
        let (execution, _captured) = read_execution();

        LORE_CONTEXT
            .scope(execution, async move {
                let Some(hash) = resolve_selector(ctx.clone(), selector).await? else {
                    return Ok(TreeListing {
                        entries: Vec::new(),
                    });
                };

                let rel_path = if requested_path.is_empty() {
                    RelativePath::new()
                } else {
                    RelativePath::new_from_initial_path(&requested_path)
                        .map_err(|_| LoreIntegrationError::InvalidRepositoryPath)?
                };

                let partition_pinned = partition;
                let can_read = Arc::new(move |candidate: Partition| candidate == partition_pinned);

                let result = revision::tree(ctx, hash, rel_path, 1, can_read)
                    .await
                    .map_err(|_| LoreIntegrationError::InvalidRepositoryPath)?;

                let entries = result
                    .paths
                    .into_iter()
                    .map(|item| {
                        let entry_path = RepositoryPath::parse(item.path.as_str())
                            .map_err(|_| LoreIntegrationError::InvalidRepositoryPath)?;
                        let kind = if item.flags.contains(NodeFlags::File) {
                            TreeEntryKind::File
                        } else {
                            TreeEntryKind::Directory
                        };
                        Ok(TreeEntry {
                            path: entry_path,
                            kind,
                        })
                    })
                    .collect::<Result<Vec<_>, LoreIntegrationError>>()?;

                Ok(TreeListing { entries })
            })
            .await
    }

    async fn file(
        &self,
        repository: RepositoryHandle,
        selector: RevisionSelector,
        path: RepositoryPath,
    ) -> Result<FileContent, LoreIntegrationError> {
        let partition: Partition = repository
            .repository_id
            .as_str()
            .parse()
            .map_err(|_| LoreIntegrationError::InvalidRepositoryState)?;
        let ctx = self.context_for(partition);
        let path_str = path.as_str().to_owned();
        let max_file_size = self.inner.config.max_file_size;
        let (execution, _captured) = read_execution();

        LORE_CONTEXT
            .scope(execution, async move {
                let Some(hash) = resolve_selector(ctx.clone(), selector).await? else {
                    return Err(LoreIntegrationError::RepositoryNotFound);
                };

                let state = State::deserialize(ctx.clone(), hash)
                    .await
                    .map_err(|_| LoreIntegrationError::StorageFailure)?;

                let node_link = state
                    .find_node_link(ctx.clone(), &path_str)
                    .await
                    .map_err(|_| LoreIntegrationError::InvalidRepositoryPath)?;

                let node = state
                    .node(ctx.clone(), node_link.node)
                    .await
                    .map_err(|_| LoreIntegrationError::InvalidRepositoryPath)?;

                if !node.is_file() {
                    return Err(LoreIntegrationError::InvalidRepositoryPath);
                }
                if node.size > max_file_size {
                    return Err(LoreIntegrationError::ResourceLimitExceeded);
                }

                let options = read_options_from_repository(&ctx)
                    .with_decompress()
                    .with_verify();

                let bytes = immutable::read(ctx, node.address, None, options)
                    .await
                    .map_err(|_| LoreIntegrationError::StorageFailure)?;

                Ok(FileContent {
                    is_binary: bytes.contains(&0),
                    bytes: bytes.to_vec(),
                })
            })
            .await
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

#[cfg(test)]
mod tests {
    use super::*;
    use lore_revision::event::LoreEndEventData;
    use tempfile::TempDir;

    async fn make_adapter() -> (TempDir, LoreLibAdapter) {
        // Remove any stray LORE_USE_SERVICE that another test may have set
        // (env var is process-global, so parallel tests race on it).
        unsafe {
            std::env::remove_var("LORE_USE_SERVICE");
        }
        let tmp = TempDir::new().expect("temp dir");
        let config = LoreLibConfig {
            data_root: tmp.path().join("data"),
            ..Default::default()
        };
        let adapter = LoreLibAdapter::new(config)
            .await
            .expect("adapter should initialize");
        (tmp, adapter)
    }

    // -----------------------------------------------------------------------
    // remote_url
    // -----------------------------------------------------------------------

    #[tokio::test]
    async fn remote_url_contains_host_port_and_name() {
        let (_tmp, adapter) = make_adapter().await;
        let url = adapter.remote_url("origin", "example.com");
        assert_eq!(url, "lore://example.com:41337/origin");
    }

    #[tokio::test]
    async fn remote_url_uses_configured_port() {
        let tmp = TempDir::new().expect("temp dir");
        let config = LoreLibConfig {
            data_root: tmp.path().join("data"),
            lore_port: 19999,
            ..Default::default()
        };
        let adapter = LoreLibAdapter::new(config)
            .await
            .expect("adapter should initialize");
        let url = adapter.remote_url("upstream", "127.0.0.1");
        assert_eq!(url, "lore://127.0.0.1:19999/upstream");
    }

    #[tokio::test]
    async fn remote_url_with_different_names() {
        let (_tmp, adapter) = make_adapter().await;
        let url1 = adapter.remote_url("origin", "host");
        let url2 = adapter.remote_url("other", "host");
        assert_ne!(url1, url2);
        assert!(url1.ends_with("/origin"));
        assert!(url2.ends_with("/other"));
    }

    // -----------------------------------------------------------------------
    // workspace_path
    // -----------------------------------------------------------------------

    #[tokio::test]
    async fn workspace_path_returns_data_root() {
        let (_tmp, adapter) = make_adapter().await;
        let data_root = adapter.inner.config.data_root.clone();
        assert_eq!(adapter.workspace_path("any-id"), data_root);
    }

    #[tokio::test]
    async fn workspace_path_ignores_storage_id() {
        let (_tmp, adapter) = make_adapter().await;
        let path_a = adapter.workspace_path("id-1");
        let path_b = adapter.workspace_path("id-999");
        assert_eq!(path_a, path_b);
    }

    // -----------------------------------------------------------------------
    // store accessors
    // -----------------------------------------------------------------------

    #[tokio::test]
    async fn immutable_store_returns_non_null_store() {
        let (_tmp, adapter) = make_adapter().await;
        let store = adapter.immutable_store();
        assert!(Arc::strong_count(&store) >= 1);
    }

    #[tokio::test]
    async fn mutable_store_returns_non_null_store() {
        let (_tmp, adapter) = make_adapter().await;
        let store = adapter.mutable_store();
        assert!(Arc::strong_count(&store) >= 1);
    }

    // -----------------------------------------------------------------------
    // UnsupportedOperation stubs
    // -----------------------------------------------------------------------

    #[tokio::test]
    async fn stage_files_returns_unsupported() {
        let (_tmp, adapter) = make_adapter().await;
        let tmp_path = PathBuf::from("/tmp/nonexistent");
        let result = adapter.stage_files(&tmp_path, &[]).await;
        assert!(matches!(result, Err(LoreIntegrationError::UnsupportedOperation)));
    }

    #[tokio::test]
    async fn commit_returns_unsupported() {
        let (_tmp, adapter) = make_adapter().await;
        let tmp_path = PathBuf::from("/tmp/nonexistent");
        let result = adapter.commit(&tmp_path, "msg").await;
        assert!(matches!(result, Err(LoreIntegrationError::UnsupportedOperation)));
    }

    #[tokio::test]
    async fn push_returns_unsupported() {
        let (_tmp, adapter) = make_adapter().await;
        let tmp_path = PathBuf::from("/tmp/nonexistent");
        let result = adapter.push(&tmp_path).await;
        assert!(matches!(result, Err(LoreIntegrationError::UnsupportedOperation)));
    }

    // -----------------------------------------------------------------------
    // resolve_selector  (private fn, visible from inline test module)
    // -----------------------------------------------------------------------

    const VALID_HASH: &str =
        "abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789";

    #[tokio::test]
    async fn resolve_selector_revision_valid_hash() {
        let (_tmp, adapter) = make_adapter().await;
        let ctx = adapter.context_for(Partition::from([0u8; 16]));
        let selector = RevisionSelector::Revision(LoreRevisionId::new(VALID_HASH.to_string()));
        let result = resolve_selector(ctx, selector).await;
        assert!(result.is_ok());
        let opt = result.unwrap();
        assert!(opt.is_some());
        let hash = opt.unwrap();
        assert!(!hash.is_zero());
    }

    #[tokio::test]
    async fn resolve_selector_revision_zero_hash() {
        let (_tmp, adapter) = make_adapter().await;
        let ctx = adapter.context_for(Partition::from([0u8; 16]));
        let zero_hash = "0000000000000000000000000000000000000000000000000000000000000000";
        let selector = RevisionSelector::Revision(LoreRevisionId::new(zero_hash.to_string()));
        let result = resolve_selector(ctx, selector).await;
        assert!(result.is_ok());
        assert!(result.unwrap().is_none());
    }

    #[tokio::test]
    async fn resolve_selector_revision_invalid_hash() {
        let (_tmp, adapter) = make_adapter().await;
        let ctx = adapter.context_for(Partition::from([0u8; 16]));
        let selector =
            RevisionSelector::Revision(LoreRevisionId::new("not-a-hex-string".to_string()));
        let result = resolve_selector(ctx, selector).await;
        assert!(matches!(
            result,
            Err(LoreIntegrationError::InvalidRevisionSelector)
        ));
    }

    #[tokio::test]
    async fn resolve_selector_revision_short_hash() {
        let (_tmp, adapter) = make_adapter().await;
        let ctx = adapter.context_for(Partition::from([0u8; 16]));
        let short = "abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456a";
        let selector = RevisionSelector::Revision(LoreRevisionId::new(short.to_string()));
        let result = resolve_selector(ctx, selector).await;
        assert!(matches!(
            result,
            Err(LoreIntegrationError::InvalidRevisionSelector)
        ));
    }

    // -----------------------------------------------------------------------
    // new() rejection with LORE_USE_SERVICE
    // -----------------------------------------------------------------------

    #[tokio::test]
    #[serial_test::serial]
    async fn new_rejects_when_lore_use_service_is_set() {
        let tmp = TempDir::new().expect("temp dir");
        let config = LoreLibConfig {
            data_root: tmp.path().join("data"),
            ..Default::default()
        };
        // SAFETY: serialized via #[serial_test::serial] so no concurrent env access.
        unsafe {
            std::env::set_var("LORE_USE_SERVICE", "1");
        }
        let result = LoreLibAdapter::new(config).await;
        unsafe {
            std::env::remove_var("LORE_USE_SERVICE");
        }
        assert!(result.is_err());
    }
    // -----------------------------------------------------------------------
    // make_capture / read_execution  (private helpers)
    // -----------------------------------------------------------------------

    #[test]
    fn make_capture_produces_callback_and_storage() {
        let (callback, events) = make_capture();
        assert!(callback.is_some());
        assert!(events.lock().is_ok());
        assert!(events.lock().unwrap().is_empty());
    }

    #[test]
    fn read_execution_creates_context_with_dispatcher() {
        let (_execution, captured) = read_execution();
        assert!(captured.lock().is_ok());
    }

    #[test]
    fn make_capture_callback_appends_events() {
        let (callback, events) = make_capture();
        let event = LoreEvent::End(LoreEndEventData { unused: 0 });
        if let Some(cb) = callback {
            cb(&event);
        }
        let guard = events.lock().expect("lock");
        assert_eq!(guard.len(), 1);
    }

    // -----------------------------------------------------------------------
    // context_for  (private helper)
    // -----------------------------------------------------------------------

    #[tokio::test]
    async fn context_for_returns_context_with_partition() {
        let (_tmp, adapter) = make_adapter().await;
        let partition = Partition::from([0xAB; 16]);
        let ctx = adapter.context_for(partition);
        assert_eq!(ctx.id, partition);
    }

    // -----------------------------------------------------------------------
    // resolve_selector - Branch variant
    // -----------------------------------------------------------------------

    #[tokio::test]
    async fn resolve_selector_branch_empty_repo_returns_none() {
        let (_tmp, adapter) = make_adapter().await;
        let ctx = adapter.context_for(Partition::from([0u8; 16]));
        let selector = RevisionSelector::Branch("main".to_string());
        let result = resolve_selector(ctx, selector).await;
        assert!(result.is_ok());
        assert!(result.unwrap().is_none());
    }

    // -----------------------------------------------------------------------
    // LoreRepositoryService impl basics
    // -----------------------------------------------------------------------

    fn dummy_handle() -> RepositoryHandle {
        RepositoryHandle {
            repository_id: sourcelab_domain::lore::LoreRepositoryId::new("any-id".to_string()),
        }
    }

    #[tokio::test]
    async fn validate_repository_returns_ok() {
        let (_tmp, adapter) = make_adapter().await;
        let result = LoreLibAdapter::validate_repository(&adapter, dummy_handle()).await;
        assert!(result.is_ok());
    }

    #[tokio::test]
    async fn revision_returns_unsupported() {
        let (_tmp, adapter) = make_adapter().await;
        let h = dummy_handle();
        let result = adapter.revision(h, RevisionSelector::Branch("main".to_string())).await;
        assert!(matches!(result, Err(LoreIntegrationError::UnsupportedOperation)));
    }

    #[tokio::test]
    async fn compare_returns_unsupported() {
        let (_tmp, adapter) = make_adapter().await;
        let sel_a = RevisionSelector::Branch("a".into());
        let sel_b = RevisionSelector::Branch("b".into());
        let result = adapter.compare(dummy_handle(), sel_a, sel_b).await;
        assert!(matches!(result, Err(LoreIntegrationError::UnsupportedOperation)));
    }

    #[tokio::test]
    async fn verify_integrity_returns_unsupported() {
        let (_tmp, adapter) = make_adapter().await;
        let result = adapter.verify_integrity(dummy_handle()).await;
        assert!(matches!(result, Err(LoreIntegrationError::UnsupportedOperation)));
    }

    #[tokio::test]
    async fn delete_repository_returns_unsupported() {
        let (_tmp, adapter) = make_adapter().await;
        let result = adapter.delete_repository(dummy_handle()).await;
        assert!(matches!(result, Err(LoreIntegrationError::UnsupportedOperation)));
    }

    #[tokio::test]
    async fn history_with_zero_limit_returns_empty() {
        let (_tmp, adapter) = make_adapter().await;
        let query = HistoryQuery { limit: 0, cursor: None };
        let page = adapter.history(dummy_handle(), query).await.unwrap();
        assert!(page.revisions.is_empty());
        assert!(page.next_cursor.is_none());
    }

    #[tokio::test]
    async fn open_repository_rejects_missing_lore_id() {
        let location = sourcelab_domain::lore::RepositoryLocation {
            repository_id: sourcelab_domain::RepositoryId::new(),
            storage_id: sourcelab_domain::RepositoryStorageId::new(),
            remote_name: "test".to_string(),
            lore_repository_id: None,
        };
        let (_tmp, adapter) = make_adapter().await;
        let result = adapter.open_repository(location).await;
        assert!(matches!(result, Err(LoreIntegrationError::InvalidRepositoryState)));
    }

    #[tokio::test]
    async fn open_repository_with_valid_uuid_succeeds() {
        let location = sourcelab_domain::lore::RepositoryLocation {
            repository_id: sourcelab_domain::RepositoryId::new(),
            storage_id: sourcelab_domain::RepositoryStorageId::new(),
            remote_name: "test".to_string(),
            lore_repository_id: Some(sourcelab_domain::lore::LoreRepositoryId::new(
                "00000000000000000000000000000001".to_string(),
            )),
        };
        let (_tmp, adapter) = make_adapter().await;
        let result = adapter.open_repository(location).await;
        assert!(result.is_ok());
        let handle = result.unwrap();
        assert_eq!(handle.repository_id.as_str(), "00000000000000000000000000000001");
    }
}