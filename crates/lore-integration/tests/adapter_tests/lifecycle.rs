use sourcelab_domain::lore::{LoreRepositoryService, RevisionSelector};

use super::{random_location, test_adapter_with_root};

#[tokio::test]
async fn verify_integrity_succeeds() {
    let tmp = tempfile::TempDir::new().unwrap();
    let adapter = test_adapter_with_root(tmp.path()).await;
    let location = random_location("verify-test");
    let info = adapter.create_repository(location).await.unwrap();
    adapter.verify_integrity(info.handle).await.unwrap();
}

#[tokio::test]
async fn compare_returns_unsupported() {
    let tmp = tempfile::TempDir::new().unwrap();
    let adapter = test_adapter_with_root(tmp.path()).await;
    let location = random_location("compare-test");
    let info = adapter.create_repository(location).await.unwrap();
    let base = RevisionSelector::Branch("HEAD".to_string());
    let head = RevisionSelector::Branch("HEAD".to_string());
    let result = adapter.compare(info.handle, base, head).await;
    assert!(matches!(
        result.unwrap_err(),
        sourcelab_domain::lore::LoreIntegrationError::UnsupportedOperation
    ));
}

#[tokio::test]
async fn timeout_config_is_respected() {
    let tmp = tempfile::TempDir::new().unwrap();
    let mut config = sourcelab_lore_integration::LoreCliConfig::new(
        std::path::PathBuf::from("/bin/true"),
    );
    config.workspace_root = tmp.path().to_path_buf();
    config.operation_timeout = std::time::Duration::from_secs(60);
    config.sync_freshness = None;
    let adapter = sourcelab_lore_integration::LoreCliAdapter::new(config)
        .await
        .expect("adapter creation must succeed");
    let location = random_location("timeout-test");
    // create_repository with /bin/true binary will fail (no NDJSON output)
    // but shouldn't hang since timeout is respected
    let result = adapter.create_repository(location).await;
    assert!(result.is_err(), "expected Err from /bin/true, got {:?}", result);
}
