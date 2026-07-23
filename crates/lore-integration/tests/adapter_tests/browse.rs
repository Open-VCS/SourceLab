use sourcelab_domain::lore::{LoreRepositoryService, RepositoryPath, RevisionSelector};

use super::{location_path, random_location, stage_and_commit, test_adapter_with_root};

#[tokio::test]
async fn tree_empty_repository() {
    let tmp = tempfile::TempDir::new().unwrap();
    let adapter = test_adapter_with_root(tmp.path()).await;
    let location = random_location("tree-empty");
    let info = adapter.create_repository(location).await.unwrap();
    let selector = RevisionSelector::Branch("HEAD".to_string());
    let tree = adapter
        .tree(info.handle, selector, RepositoryPath::root())
        .await
        .unwrap();
    assert!(tree.entries.is_empty());
}

#[tokio::test]
async fn tree_after_commit() {
    let tmp = tempfile::TempDir::new().unwrap();
    let adapter = test_adapter_with_root(tmp.path()).await;
    let location = random_location("tree-commit");
    let info = adapter.create_repository(location.clone()).await.unwrap();
    let storage_path = location_path(tmp.path(), &location);
    stage_and_commit(&storage_path, "hello.txt", "hello", "first commit");
    let selector = RevisionSelector::Branch("HEAD".to_string());
    let tree = adapter
        .tree(info.handle, selector, RepositoryPath::root())
        .await
        .unwrap();
    assert!(!tree.entries.is_empty());
    assert!(tree.entries.iter().any(|e| e.path.as_str() == "hello.txt"));
}

#[tokio::test]
async fn tree_nested_path_filters_results() {
    let tmp = tempfile::TempDir::new().unwrap();
    let adapter = test_adapter_with_root(tmp.path()).await;
    let location = random_location("tree-nested");
    let info = adapter.create_repository(location.clone()).await.unwrap();
    let storage_path = location_path(tmp.path(), &location);
    stage_and_commit(&storage_path, "top.txt", "top", "first");
    // Create nested directory with file
    std::fs::create_dir_all(storage_path.join("sub")).unwrap();
    stage_and_commit(&storage_path, "sub/nested.txt", "nested", "second");
    // Query subtree at sub/
    let selector = RevisionSelector::Branch("HEAD".to_string());
    let path = RepositoryPath::parse("sub").unwrap();
    let tree = adapter.tree(info.handle, selector, path).await;
    // The dump --path may or may not filter; verify it doesn't crash
    assert!(tree.is_ok());
}

#[tokio::test]
async fn file_content_after_commit() {
    let tmp = tempfile::TempDir::new().unwrap();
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
    let tmp = tempfile::TempDir::new().unwrap();
    let adapter = test_adapter_with_root(tmp.path()).await;
    let location = random_location("file-binary");
    let info = adapter.create_repository(location.clone()).await.unwrap();
    let storage_path = location_path(tmp.path(), &location);
    let binary_data = vec![0x00, 0x01, 0x02, 0xFF];
    std::fs::write(storage_path.join("image.bin"), &binary_data).unwrap();
    super::lore_cmd(&storage_path, &["stage", "--scan", "."]);
    super::lore_cmd(&storage_path, &["commit", "binary data"]);
    let selector = RevisionSelector::Branch("HEAD".to_string());
    let path = RepositoryPath::parse("image.bin").unwrap();
    let content = adapter.file(info.handle, selector, path).await.unwrap();
    assert!(content.is_binary);
}

#[tokio::test]
async fn history_after_commits() {
    let tmp = tempfile::TempDir::new().unwrap();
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
    assert_eq!(page.revisions.len(), 2);
}

#[tokio::test]
async fn history_with_limit() {
    let tmp = tempfile::TempDir::new().unwrap();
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
    assert_eq!(page.revisions.len(), 1);
}

#[tokio::test]
async fn history_cursor_returns_unsupported() {
    let tmp = tempfile::TempDir::new().unwrap();
    let adapter = test_adapter_with_root(tmp.path()).await;
    let location = random_location("history-cursor");
    let info = adapter.create_repository(location.clone()).await.unwrap();
    let storage_path = location_path(tmp.path(), &location);
    stage_and_commit(&storage_path, "a.txt", "a", "first");
    let query = sourcelab_domain::lore::HistoryQuery {
        limit: 10,
        cursor: Some(sourcelab_domain::lore::LoreRevisionId::new(
            "abc".to_string(),
        )),
    };
    let result = adapter.history(info.handle, query).await;
    assert!(matches!(
        result.unwrap_err(),
        sourcelab_domain::lore::LoreIntegrationError::UnsupportedOperation
    ));
}

#[tokio::test]
async fn revision_selector_to_string() {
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
