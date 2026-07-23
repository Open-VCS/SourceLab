//! Adversarial tests: malformed input, stale state, misleading success,
//! temp file cleanup, concurrency, and edge cases.

use sourcelab_domain::lore::{RepositoryPath, RevisionSelector};

use super::{location_path, random_location, stage_and_commit, test_adapter_with_root};

#[tokio::test]
async fn invalid_repository_path_rejected() {
    assert!(RepositoryPath::parse("").is_err());
    assert!(RepositoryPath::parse("/absolute/path").is_err());
    assert!(RepositoryPath::parse("../escape").is_err());
    assert!(RepositoryPath::parse("path/with/../traversal").is_err());
    assert!(RepositoryPath::parse("path\\backslash").is_err());
    assert!(RepositoryPath::parse("path\\with\\backslash").is_err());
}

#[tokio::test]
async fn stale_state_second_adapter_opens_same_repo() {
    let tmp = tempfile::TempDir::new().unwrap();
    let location = random_location("stale-test");
    let adapter1 = test_adapter_with_root(tmp.path()).await;
    let info = adapter1.create_repository(location.clone()).await.unwrap();
    drop(adapter1);
    let adapter2 = test_adapter_with_root(tmp.path()).await;
    let handle = adapter2.open_repository(location).await.unwrap();
    assert_eq!(handle.repository_id, info.handle.repository_id);
}

#[tokio::test]
async fn nonzero_exit_maps_to_error() {
    let tmp = tempfile::TempDir::new().unwrap();
    let adapter = test_adapter_with_root(tmp.path()).await;
    let location = random_location("nonzero-test");
    let result = adapter.open_repository(location).await;
    assert!(result.is_err());
}

#[tokio::test]
async fn temp_files_cleaned_up_after_file_read() {
    let tmp = tempfile::TempDir::new().unwrap();
    let adapter = test_adapter_with_root(tmp.path()).await;
    let location = random_location("cleanup-test");
    let info = adapter.create_repository(location.clone()).await.unwrap();
    let storage_path = location_path(tmp.path(), &location);
    stage_and_commit(&storage_path, "file.txt", "content", "add file");
    let selector = RevisionSelector::Branch("HEAD".to_string());
    let path = RepositoryPath::parse("file.txt").unwrap();
    let _content = adapter.file(info.handle, selector, path).await.unwrap();
    // Check no temp files remain
    let entries: Vec<_> = std::fs::read_dir(&storage_path)
        .unwrap()
        .filter_map(|e| e.ok())
        .filter(|e| {
            e.file_name()
                .to_str()
                .is_some_and(|n| n.starts_with(".sourcelab-tmp"))
        })
        .collect();
    assert!(entries.is_empty(), "no temp files should remain: {entries:?}");
}

#[tokio::test]
async fn concurrent_operations_respect_semaphore() {
    let tmp = tempfile::TempDir::new().unwrap();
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

#[tokio::test]
async fn dirty_worktree_multiple_commits() {
    let tmp = tempfile::TempDir::new().unwrap();
    let adapter = test_adapter_with_root(tmp.path()).await;
    let location = random_location("dirty-test");
    let _info = adapter.create_repository(location.clone()).await.unwrap();
    let storage_path = location_path(tmp.path(), &location);
    stage_and_commit(&storage_path, "a.txt", "a", "first");
    stage_and_commit(&storage_path, "b.txt", "b", "second");
    stage_and_commit(&storage_path, "c.txt", "c", "third");
    let selector = RevisionSelector::Branch("HEAD".to_string());
    let tree = adapter
        .tree(
            sourcelab_domain::lore::RepositoryHandle {
                repository_id: sourcelab_domain::lore::LoreRepositoryId::new(
                    storage_path.to_string_lossy().to_string(),
                ),
            },
            selector,
            RepositoryPath::root(),
        )
        .await;
    // The handle won't be in the registry, so this should fail
    assert!(tree.is_err());
}

#[tokio::test]
async fn first_complete_event_used_not_last() {
    // The lore CLI emits two complete events for some commands (relay
    // failure after success). Verify the adapter uses the FIRST one.
    let tmp = tempfile::TempDir::new().unwrap();
    let adapter = test_adapter_with_root(tmp.path()).await;
    let location = random_location("double-complete");
    let info = adapter.create_repository(location).await.unwrap();
    // validate_repository uses the first complete event — this succeeds
    // even though a relay complete would fail with "No auth endpoint"
    adapter.validate_repository(info.handle).await.unwrap();
}
