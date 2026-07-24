//! Feasibility test: prove or disprove that the Lore library can create,
//! open, and read repositories entirely in-process — no `loreserver` binary,
//! no gRPC, no CLI subprocess.
//!
//! This test exercises real `lore_revision` and `lore_storage` APIs against
//! a temp directory. No vendor (ThirdParty/) files are modified.
//!
//! Each phase is independent. If any phase fails, its output documents the
//! specific barrier to direct in-process integration.

use std::future::Future;
use std::path::Path;
use std::sync::Arc;

use lore_base::runtime::LORE_CONTEXT;
use lore_revision::interface::{ExecutionContext, LoreGlobalArgs};
use lore_revision::relay::EventDispatcher;
use lore_revision::repository::{
    RepositoryAccess, RepositoryConfig, RepositoryWriteToken, create_local,
    load_and_connect,
};

// ---------------------------------------------------------------------------
// Helper: run an async block inside a Lore execution context
// ---------------------------------------------------------------------------
async fn with_ctx<T>(repo_path: &Path, f: impl Future<Output = T> + Send) -> T {
    let globals = LoreGlobalArgs {
        repository_path: repo_path.to_string_lossy().to_string().into(),
        offline: 1,
        local: 1,
        ..Default::default()
    };
    let ctx = Arc::new(ExecutionContext::new_client(
        globals,
        EventDispatcher::no_dispatch(),
    ));
    LORE_CONTEXT.scope(ctx, f).await
}

// ---------------------------------------------------------------------------
// Phase 1: Store initialization (already proven by store.rs)
// ---------------------------------------------------------------------------
#[tokio::test]
async fn lore_stores_initialize_in_process() {
    let tmp = tempfile::tempdir().expect("temp dir");
    let immutable_path = tmp.path().join("immutable");
    let mutable_path = tmp.path().join("mutable");

    tokio::fs::create_dir_all(&immutable_path)
        .await
        .expect("create immutable dir");
    tokio::fs::create_dir_all(&mutable_path)
        .await
        .expect("create mutable dir");

    use lore_storage::local::immutable_store;
    use lore_storage::local::mutable_store;

    let imm: Arc<dyn lore_storage::ImmutableStore> = immutable_store::create(
        Some(immutable_path.as_path()),
        immutable_store::ImmutableStoreCreateOptions::none(),
        false,
        immutable_store::ImmutableStoreSettings::default(),
    )
    .await
    .expect("immutable store created");

    let _mutable: Arc<dyn lore_storage::MutableStore> = mutable_store::create(
        Some(mutable_path.as_path()),
        lore_storage::MutableStoreSettings::default(),
        imm.clone(),
    )
    .await
    .expect("mutable store created");

    assert!(immutable_path.is_dir(), "immutable dir exists");
    assert!(mutable_path.is_dir(), "mutable dir exists");
    eprintln!("PASS phase 1: stores initialized in-process");
}

// ---------------------------------------------------------------------------
// Phase 2: Repository creation via create_local
// ---------------------------------------------------------------------------
#[tokio::test]
async fn lore_repo_creates_in_process() {
    let tmp = tempfile::tempdir().expect("temp dir");
    let repo_path = tmp.path().join("my-repo");

    let repo_id = lore_revision::lore::RepositoryId::default();
    let branch_id = lore_revision::lore::BranchId::default();
    let config = RepositoryConfig {
        remote_url: None,
        identity: None,
        shared_store_to_use: None,
        store: None,
        file: None,
    };

    let result: Result<
        Arc<lore_revision::repository::RepositoryContext>,
        lore_revision::repository::RepositoryError,
    > = with_ctx(&repo_path, async {
        let token = RepositoryWriteToken::acquire(&repo_path).await;
        create_local(
            &repo_path,
            &token,
            repo_id,
            branch_id,
            "main".into(),
            config,
            false,
        )
        .await
    })
    .await;

    match result {
        Ok(repo) => {
            assert!(repo_path.join(".lore").is_dir(), ".lore/ created");
            eprintln!(
                "PASS phase 2: repo '{}' created at {}",
                repo.id,
                repo_path.display()
            );
        }
        Err(e) => {
            eprintln!("FAIL phase 2: create_local error: {e}");
            panic!("create_local failed: {e}");
        }
    }
}

// ---------------------------------------------------------------------------
// Phase 3: Open existing repository via load_and_connect
// ---------------------------------------------------------------------------
#[tokio::test]
async fn lore_repo_opens_in_process() {
    let tmp = tempfile::tempdir().expect("temp dir");
    let repo_path = tmp.path().join("my-repo");

    let repo_id = lore_revision::lore::RepositoryId::default();
    let branch_id = lore_revision::lore::BranchId::default();
    let config = RepositoryConfig {
        remote_url: None,
        identity: None,
        shared_store_to_use: None,
        store: None,
        file: None,
    };

    let created_id: lore_revision::lore::RepositoryId =
        with_ctx(&repo_path, async {
            let token = RepositoryWriteToken::acquire(&repo_path).await;
            let repo = create_local(
                &repo_path,
                &token,
                repo_id,
                branch_id,
                "main".into(),
                config,
                false,
            )
            .await
            .expect("create_local");
            repo.id
        })
        .await;

    let open_result: Result<
        Arc<lore_revision::repository::RepositoryContext>,
        lore_revision::repository::RepositoryError,
    > = with_ctx(&repo_path, async {
        load_and_connect(&repo_path, RepositoryAccess::ReadOnly).await
    })
    .await;

    match open_result {
        Ok(opened) => {
            assert_eq!(opened.id, created_id, "same repo ID after reopen");
            eprintln!("PASS phase 3: opened repo '{}' read-only", opened.id);
        }
        Err(e) => {
            eprintln!("FAIL phase 3: load_and_connect error: {e}");
            panic!("load_and_connect failed: {e}");
        }
    }
}
