//! Construction, version gate, create, open, validate, and delete tests.

use super::{random_location, test_adapter_with_root};

#[tokio::test]
async fn adapter_construction_succeeds() {
    let tmp = tempfile::TempDir::new().unwrap();
    let adapter = test_adapter_with_root(tmp.path()).await;
    assert!(!adapter.version().full_version.is_empty());
}

#[tokio::test]
async fn adapter_version_is_compatible() {
    let tmp = tempfile::TempDir::new().unwrap();
    let adapter = test_adapter_with_root(tmp.path()).await;
    assert!(adapter.version().is_compatible("0.8.5"));
}

#[tokio::test]
async fn create_repository_returns_info() {
    let tmp = tempfile::TempDir::new().unwrap();
    let adapter = test_adapter_with_root(tmp.path()).await;
    let location = random_location("create-test");
    let info = adapter.create_repository(location).await.unwrap();
    assert!(!info.handle.repository_id.as_str().is_empty());
    assert!(!info.integration_version.is_empty());
}

#[tokio::test]
async fn open_repository_succeeds_after_create() {
    let tmp = tempfile::TempDir::new().unwrap();
    let adapter = test_adapter_with_root(tmp.path()).await;
    let location = random_location("open-test");
    let info = adapter.create_repository(location.clone()).await.unwrap();
    let handle = adapter.open_repository(location).await.unwrap();
    assert_eq!(handle.repository_id, info.handle.repository_id);
}

#[tokio::test]
async fn open_nonexistent_repository_fails() {
    let tmp = tempfile::TempDir::new().unwrap();
    let adapter = test_adapter_with_root(tmp.path()).await;
    let location = random_location("nonexistent");
    let result = adapter.open_repository(location).await;
    assert!(result.is_err());
}

#[tokio::test]
async fn validate_repository_succeeds() {
    let tmp = tempfile::TempDir::new().unwrap();
    let adapter = test_adapter_with_root(tmp.path()).await;
    let location = random_location("validate-test");
    let info = adapter.create_repository(location).await.unwrap();
    adapter.validate_repository(info.handle).await.unwrap();
}

#[tokio::test]
async fn delete_returns_unsupported() {
    let tmp = tempfile::TempDir::new().unwrap();
    let adapter = test_adapter_with_root(tmp.path()).await;
    let location = random_location("delete-test");
    let info = adapter.create_repository(location).await.unwrap();
    let result = adapter.delete_repository(info.handle).await;
    assert!(matches!(
        result.unwrap_err(),
        sourcelab_domain::lore::LoreIntegrationError::UnsupportedOperation
    ));
}

#[tokio::test]
async fn registry_tracks_handles() {
    let tmp = tempfile::TempDir::new().unwrap();
    let adapter = test_adapter_with_root(tmp.path()).await;
    let location = random_location("registry-test");
    assert!(adapter.registry().is_empty().await);
    let _info = adapter.create_repository(location).await.unwrap();
    assert_eq!(adapter.registry().len().await, 1);
}
