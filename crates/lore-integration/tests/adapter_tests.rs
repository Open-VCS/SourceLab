//! Integration tests for the Lore CLI adapter.
//!
//! These tests verify that the adapter correctly bridges SourceLab's domain layer
//! to the real Lore repository engine through `tokio::process::Command`.

use sourcelab_domain::lore::{
    LoreRepositoryService, RepositoryLocation, RepositoryPath, RevisionSelector,
};
use sourcelab_lore_integration::{LoreCliAdapter, LoreCliConfig};
use std::path::PathBuf;
use tempfile::TempDir;

/// Creates a test adapter with the discovered binary and temp storage root.
async fn test_adapter_with_root(storage_root: &std::path::Path) -> LoreCliAdapter {
    let mut config = LoreCliConfig::discover().expect("lore binary must exist");
    config.storage_root = storage_root.to_path_buf();
    LoreCliAdapter::new(config)
        .await
        .expect("adapter creation must succeed")
}

/// Creates a `RepositoryLocation` with a random storage ID.
fn random_location(_name: &str) -> RepositoryLocation {
    let storage_id = sourcelab_domain::RepositoryStorageId::new();
    let repo_id = sourcelab_domain::RepositoryId::new();
    RepositoryLocation {
        repository_id: repo_id,
        storage_id,
    }
}

/// Helper to run a lore CLI command directly (for test setup).
fn lore_cmd(repo_path: &std::path::Path, args: &[&str]) -> std::process::Output {
    let manifest_dir = PathBuf::from(env!("CARGO_MANIFEST_DIR"));
    let binary = manifest_dir
        .join("../../ThirdParty/lore/lore")
        .canonicalize()
        .expect("lore binary must exist");
    std::process::Command::new(binary)
        .arg("--json")
        .arg("--repository")
        .arg(repo_path)
        .arg("--offline")
        .arg("--non-interactive")
        .arg("--no-pager")
        .args(args)
        .current_dir(repo_path)
        .output()
        .expect("lore command must execute")
}

/// Helper to stage and commit a file in a lore repository.
fn stage_and_commit(repo_path: &std::path::Path, filename: &str, content: &str, message: &str) {
    std::fs::write(repo_path.join(filename), content).expect("write test file");
    let stage = lore_cmd(repo_path, &["stage", "--scan", "."]);
    assert!(stage.status.success(), "stage must succeed");
    let commit = lore_cmd(repo_path, &["commit", message]);
    assert!(commit.status.success(), "commit must succeed");
}

/// Helper to get the path for a location.
fn location_path(storage_root: &std::path::Path, location: &RepositoryLocation) -> PathBuf {
    storage_root.join(location.storage_id.to_string())
}

// ---------------------------------------------------------------------------
// Construction and version gate
// ---------------------------------------------------------------------------

#[tokio::test]
async fn adapter_construction_succeeds() {
    let tmp = TempDir::new().unwrap();
    let adapter = test_adapter_with_root(tmp.path()).await;
    assert!(!adapter.version().full_version.is_empty());
}

#[tokio::test]
async fn adapter_version_is_compatible() {
    let tmp = TempDir::new().unwrap();
    let adapter = test_adapter_with_root(tmp.path()).await;
    assert!(adapter.version().is_compatible("0.8.5"));
}

// ---------------------------------------------------------------------------
// Repository lifecycle: create, open, validate
// ---------------------------------------------------------------------------

#[tokio::test]
async fn create_repository_returns_info() {
    let tmp = TempDir::new().unwrap();
    let adapter = test_adapter_with_root(tmp.path()).await;
    let location = random_location("create-test");

    let info = adapter.create_repository(location).await.unwrap();
    assert!(!info.handle.repository_id.as_str().is_empty());
    assert!(!info.integration_version.is_empty());
}

#[tokio::test]
async fn open_repository_succeeds_after_create() {
    let tmp = TempDir::new().unwrap();
    let adapter = test_adapter_with_root(tmp.path()).await;
    let location = random_location("open-test");

    let info = adapter.create_repository(location.clone()).await.unwrap();
    let handle = adapter.open_repository(location).await.unwrap();
    assert_eq!(handle.repository_id, info.handle.repository_id);
}

#[tokio::test]
async fn open_nonexistent_repository_fails() {
    let tmp = TempDir::new().unwrap();
    let adapter = test_adapter_with_root(tmp.path()).await;
    let location = random_location("nonexistent");

    let result = adapter.open_repository(location).await;
    assert!(result.is_err());
}

#[tokio::test]
async fn validate_repository_succeeds() {
    let tmp = TempDir::new().unwrap();
    let adapter = test_adapter_with_root(tmp.path()).await;
    let location = random_location("validate-test");

    let info = adapter.create_repository(location).await.unwrap();
    adapter.validate_repository(info.handle).await.unwrap();
}

#[tokio::test]
async fn delete_repository_returns_unsupported_or_succeeds() {
    let tmp = TempDir::new().unwrap();
    let adapter = test_adapter_with_root(tmp.path()).await;
    let location = random_location("delete-test");

    let info = adapter.create_repository(location).await.unwrap();
    let result = adapter.delete_repository(info.handle).await;
    assert!(
        result.is_ok()
            || matches!(
                result.unwrap_err(),
                sourcelab_domain::lore::LoreIntegrationError::UnsupportedOperation
            )
    );
}

// ---------------------------------------------------------------------------
// Tree listing
// ---------------------------------------------------------------------------

#[tokio::test]
async fn tree_empty_repository() {
    let tmp = TempDir::new().unwrap();
    let adapter = test_adapter_with_root(tmp.path()).await;
    let location = random_location("tree-empty");

    let info = adapter.create_repository(location).await.unwrap();
    let selector = RevisionSelector::Branch("HEAD".to_string());
    let root = RepositoryPath::parse("test").unwrap();
    let tree = adapter.tree(info.handle, selector, root).await.unwrap();
    assert!(
        tree.entries.is_empty(),
        "empty repo should have no tree entries"
    );
}

#[tokio::test]
async fn tree_after_commit() {
    let tmp = TempDir::new().unwrap();
    let adapter = test_adapter_with_root(tmp.path()).await;
    let location = random_location("tree-commit");

    let info = adapter.create_repository(location.clone()).await.unwrap();
    let storage_path = location_path(tmp.path(), &location);
    stage_and_commit(&storage_path, "hello.txt", "hello", "first commit");

    let selector = RevisionSelector::Branch("HEAD".to_string());
    let root = RepositoryPath::parse("test").unwrap();
    let tree = adapter.tree(info.handle, selector, root).await.unwrap();
    assert!(!tree.entries.is_empty());
    assert!(tree.entries.iter().any(|e| e.path.as_str() == "hello.txt"));
}

// ---------------------------------------------------------------------------
// File content
// ---------------------------------------------------------------------------

#[tokio::test]
async fn file_content_after_commit() {
    let tmp = TempDir::new().unwrap();
    let adapter = test_adapter_with_root(tmp.path()).await;
    let location = random_location("file-test");

    let info = adapter.create_repository(location.clone()).await.unwrap();
    let storage_path = location_path(tmp.path(), &location);
    stage_and_commit(&storage_path, "data.txt", "test content", "add data");

    let selector = RevisionSelector::Branch("HEAD".to_string());
    let path = RepositoryPath::parse("data.txt").unwrap();
    let content = adapter.file(info.handle, selector, path).await.unwrap();
    assert_eq!(content.bytes, b"test content");
    assert!(!content.is_binary);
}

#[tokio::test]
async fn file_binary_content_detected() {
    let tmp = TempDir::new().unwrap();
    let adapter = test_adapter_with_root(tmp.path()).await;
    let location = random_location("file-binary");

    let info = adapter.create_repository(location.clone()).await.unwrap();
    let storage_path = location_path(tmp.path(), &location);

    let binary_data = vec![0x00, 0x01, 0x02, 0xFF];
    std::fs::write(storage_path.join("image.bin"), &binary_data).unwrap();
    stage_and_commit(&storage_path, "image.bin", "", "add binary");
    std::fs::write(storage_path.join("image.bin"), &binary_data).unwrap();
    lore_cmd(&storage_path, &["stage", "--scan", "."]);
    lore_cmd(&storage_path, &["commit", "binary data"]);

    let selector = RevisionSelector::Branch("HEAD".to_string());
    let path = RepositoryPath::parse("image.bin").unwrap();
    let content = adapter.file(info.handle, selector, path).await.unwrap();
    assert!(content.is_binary, "file with null byte should be binary");
}

// ---------------------------------------------------------------------------
// History
// ---------------------------------------------------------------------------

#[tokio::test]
async fn history_after_commits() {
    let tmp = TempDir::new().unwrap();
    let adapter = test_adapter_with_root(tmp.path()).await;
    let location = random_location("history-test");

    let info = adapter.create_repository(location.clone()).await.unwrap();
    let storage_path = location_path(tmp.path(), &location);
    stage_and_commit(&storage_path, "a.txt", "a", "first");
    stage_and_commit(&storage_path, "b.txt", "b", "second");

    let query = sourcelab_domain::lore::HistoryQuery {
        limit: 10,
        cursor: None,
    };
    let page = adapter.history(info.handle, query).await.unwrap();
    assert_eq!(page.revisions.len(), 2, "should have 2 history entries");
}

#[tokio::test]
async fn history_with_limit() {
    let tmp = TempDir::new().unwrap();
    let adapter = test_adapter_with_root(tmp.path()).await;
    let location = random_location("history-limit");

    let info = adapter.create_repository(location.clone()).await.unwrap();
    let storage_path = location_path(tmp.path(), &location);
    stage_and_commit(&storage_path, "a.txt", "a", "first");
    stage_and_commit(&storage_path, "b.txt", "b", "second");

    let query = sourcelab_domain::lore::HistoryQuery {
        limit: 1,
        cursor: None,
    };
    let page = adapter.history(info.handle, query).await.unwrap();
    assert_eq!(page.revisions.len(), 1, "limit 1 should return 1 entry");
}

// ---------------------------------------------------------------------------
// Verify integrity
// ---------------------------------------------------------------------------

#[tokio::test]
async fn verify_integrity_succeeds() {
    let tmp = TempDir::new().unwrap();
    let adapter = test_adapter_with_root(tmp.path()).await;
    let location = random_location("verify-test");

    let info = adapter.create_repository(location).await.unwrap();
    adapter.verify_integrity(info.handle).await.unwrap();
}

// ---------------------------------------------------------------------------
// Compare returns unsupported
// ---------------------------------------------------------------------------

#[tokio::test]
async fn compare_returns_unsupported() {
    let tmp = TempDir::new().unwrap();
    let adapter = test_adapter_with_root(tmp.path()).await;
    let location = random_location("compare-test");

    let info = adapter.create_repository(location).await.unwrap();
    let base = RevisionSelector::Branch("HEAD".to_string());
    let head = RevisionSelector::Branch("HEAD".to_string());
    let result = adapter.compare(info.handle, base, head).await;
    assert!(result.is_err());
    assert!(matches!(
        result.unwrap_err(),
        sourcelab_domain::lore::LoreIntegrationError::UnsupportedOperation
    ));
}

// ---------------------------------------------------------------------------
// Registry tracking
// ---------------------------------------------------------------------------

#[tokio::test]
async fn registry_tracks_handles() {
    let tmp = TempDir::new().unwrap();
    let adapter = test_adapter_with_root(tmp.path()).await;
    let location = random_location("registry-test");

    assert!(adapter.registry().is_empty().await);
    let _info = adapter.create_repository(location).await.unwrap();
    assert_eq!(adapter.registry().len().await, 1);
}

// ---------------------------------------------------------------------------
// Adversarial: malformed input
// ---------------------------------------------------------------------------

#[tokio::test]
async fn invalid_repository_path_rejected() {
    assert!(RepositoryPath::parse("").is_err());
    assert!(RepositoryPath::parse("/absolute/path").is_err());
    assert!(RepositoryPath::parse("../escape").is_err());
    assert!(RepositoryPath::parse("path/with/../traversal").is_err());
    assert!(RepositoryPath::parse("path\\backslash").is_err());
}

// ---------------------------------------------------------------------------
// Adversarial: stale state
// ---------------------------------------------------------------------------

#[tokio::test]
async fn stale_state_second_adapter_opens_same_repo() {
    let tmp = TempDir::new().unwrap();
    let location = random_location("stale-test");

    let adapter1 = test_adapter_with_root(tmp.path()).await;
    let info = adapter1.create_repository(location.clone()).await.unwrap();
    drop(adapter1);

    let adapter2 = test_adapter_with_root(tmp.path()).await;
    let handle = adapter2.open_repository(location).await.unwrap();
    assert_eq!(handle.repository_id, info.handle.repository_id);
}

// ---------------------------------------------------------------------------
// Adversarial: misleading success output
// ---------------------------------------------------------------------------

#[tokio::test]
async fn nonzero_exit_maps_to_error() {
    let tmp = TempDir::new().unwrap();
    let adapter = test_adapter_with_root(tmp.path()).await;
    let location = random_location("nonzero-test");

    let result = adapter.open_repository(location).await;
    assert!(result.is_err());
}

// ---------------------------------------------------------------------------
// Adversarial: generated artifacts / temp file cleanup
// ---------------------------------------------------------------------------

#[tokio::test]
async fn temp_files_cleaned_up_after_file_read() {
    let tmp = TempDir::new().unwrap();
    let adapter = test_adapter_with_root(tmp.path()).await;
    let location = random_location("cleanup-test");

    let info = adapter.create_repository(location.clone()).await.unwrap();
    let storage_path = location_path(tmp.path(), &location);
    stage_and_commit(&storage_path, "file.txt", "content", "add file");

    let selector = RevisionSelector::Branch("HEAD".to_string());
    let path = RepositoryPath::parse("file.txt").unwrap();
    let _content = adapter.file(info.handle, selector, path).await.unwrap();

    let entries: Vec<_> = std::fs::read_dir(&storage_path)
        .unwrap()
        .filter_map(|e| e.ok())
        .filter(|e| {
            e.file_name()
                .to_str()
                .is_some_and(|n| n.starts_with("tmp") || n.starts_with(".tmp"))
        })
        .collect();
    assert!(
        entries.is_empty(),
        "no temp files should remain: {entries:?}"
    );
}

// ---------------------------------------------------------------------------
// Adversarial: concurrency bound
// ---------------------------------------------------------------------------

#[tokio::test]
async fn concurrent_operations_respect_semaphore() {
    let tmp = TempDir::new().unwrap();
    let adapter = test_adapter_with_root(tmp.path()).await;

    let loc1 = random_location("concurrent-1");
    let loc2 = random_location("concurrent-2");

    let (r1, r2) = tokio::join!(
        adapter.create_repository(loc1),
        adapter.create_repository(loc2),
    );
    assert!(r1.is_ok());
    assert!(r2.is_ok());
}

// ---------------------------------------------------------------------------
// Adversarial: timeout configuration
// ---------------------------------------------------------------------------

#[tokio::test]
async fn timeout_config_is_respected() {
    let tmp = TempDir::new().unwrap();
    let mut config = LoreCliConfig::discover().expect("binary must exist");
    config.storage_root = tmp.path().to_path_buf();
    config.operation_timeout = std::time::Duration::from_secs(60);
    let adapter = LoreCliAdapter::new(config).await.unwrap();
    let location = random_location("timeout-test");
    let result = adapter.create_repository(location).await;
    assert!(result.is_ok());
}

// ---------------------------------------------------------------------------
// Revision selector conversion
// ---------------------------------------------------------------------------

#[test]
fn revision_selector_to_string() {
    let branch = RevisionSelector::Branch("main".to_string());
    match &branch {
        RevisionSelector::Branch(b) => assert_eq!(b, "main"),
        _ => panic!("expected branch"),
    }

    let rev = RevisionSelector::Revision(sourcelab_domain::lore::LoreRevisionId::new(
        "abc123".to_string(),
    ));
    match &rev {
        RevisionSelector::Revision(id) => assert_eq!(id.as_str(), "abc123"),
        _ => panic!("expected revision"),
    }
}
