//! Adapter-level tests for `create_repository` metadata directory lifecycle.
//!
//! # Invariants verified
//!
//! 1. **Success**: meta_dir (`data_root/repos/<storage_id>`) with its `.lore/`
//!    contents is PRESERVED after a successful `create_repository()` call.
//!
//! 2. **Error**: if `create_local` (called internally) fails, the meta_dir is
//!    REMOVED so orphaned garbage does not accumulate.
//!
//! The failure seam pre-populates `meta_dir/.lore/` before the adapter call.
//! `create_local` (invoked with `force: false`) refuses to overwrite an
//! existing repository, so it returns `Internal`. The adapter's error branch
//! then removes the now-unnecessary meta_dir.

use sourcelab_domain::lore::{LoreIntegrationError, LoreRepositoryService, RepositoryLocation};
use sourcelab_domain::{RepositoryId, RepositoryStorageId};
use sourcelab_lore_lib::{LoreLibAdapter, LoreLibConfig};

/// Helper: build a RepositoryLocation with a fresh storage ID.
fn fresh_location() -> (RepositoryStorageId, RepositoryLocation) {
    let storage_id = RepositoryStorageId::new();
    let location = RepositoryLocation {
        repository_id: RepositoryId::new(),
        storage_id,
        remote_name: "test".to_string(),
        lore_repository_id: None,
    };
    (storage_id, location)
}

/// Helper: build an adapter rooted at a fresh temp directory.
async fn fresh_adapter() -> (tempfile::TempDir, LoreLibAdapter) {
    let tmp = tempfile::tempdir().expect("temp dir");
    let data_root = tmp.path().join("data");
    let config = LoreLibConfig {
        data_root,
        max_file_size: 100 * 1024 * 1024,
        ..Default::default()
    };
    let adapter = LoreLibAdapter::new(config)
        .await
        .expect("adapter should initialise");
    (tmp, adapter)
}

// ---------------------------------------------------------------------------
// Success path: metadata is preserved
// ---------------------------------------------------------------------------

#[tokio::test]
async fn metadata_dir_retained_on_success() {
    sourcelab_lore_lib::route_lore_logs();

    let (_tmp, adapter) = fresh_adapter().await;
    let (storage_id, location) = fresh_location();
    let data_root = _tmp.path().join("data");
    let meta_dir = data_root.join("repos").join(storage_id.to_string());

    let result = adapter.create_repository(location).await;
    assert!(
        result.is_ok(),
        "create_repository should succeed: {result:?}"
    );

    // The meta_dir (and .lore/ inside it) must survive.
    eprintln!(
        "meta_dir={:?} is_dir={} .lore/is_dir={}",
        meta_dir,
        meta_dir.is_dir(),
        meta_dir.join(".lore").is_dir(),
    );
    assert!(
        meta_dir.is_dir(),
        "meta_dir should be preserved at {meta_dir:?}"
    );
    assert!(
        meta_dir.join(".lore").is_dir(),
        ".lore/ should exist inside meta_dir at {:?}",
        meta_dir.join(".lore"),
    );
}

// ---------------------------------------------------------------------------
// Error path: metadata is cleaned up on failure
// ---------------------------------------------------------------------------

// The failure seam creates a `.lore` directory inside meta_dir BEFORE
// calling create_repository. Since create_local is invoked with
// `force: false`, encountering an existing .lore/ causes the Lore engine
// to fail (returns Internal). The adapter then removes the meta_dir.

#[tokio::test]
async fn metadata_dir_removed_on_create_failure() {
    sourcelab_lore_lib::route_lore_logs();

    let (_tmp, adapter) = fresh_adapter().await;
    let (storage_id, location) = fresh_location();
    let data_root = _tmp.path().join("data");
    let meta_dir = data_root.join("repos").join(storage_id.to_string());

    // Pre-create meta_dir with a .lore/ subdirectory that makes
    // create_local (force=false) refuse to overwrite an existing repo.
    tokio::fs::create_dir_all(&meta_dir.join(".lore"))
        .await
        .expect("pre-create .lore/ for failure seam");

    let result = adapter.create_repository(location).await;
    assert!(
        result.is_err(),
        "create_repository should fail on pre-existing .lore/"
    );

    // Verify the error type (create_local failure maps to Internal).
    match &result {
        Err(LoreIntegrationError::Internal) => {} // expected
        other => panic!("expected Err(Internal), got {other:?}"),
    }

    // The meta_dir must be cleaned up by the error-path branch.
    assert!(
        !meta_dir.is_dir(),
        "meta_dir should be removed on error, but still exists at {meta_dir:?}"
    );
    eprintln!("OK: meta_dir={meta_dir:?} removed after create_local failure");
}
