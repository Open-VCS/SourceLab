//! Deterministic tests using the mock Lore binary.
//!
//! These tests exercise the adapter boundary with a controlled mock binary,
//! covering error paths that cannot be reliably triggered with the real binary.
//!
//! Environment manipulation is `unsafe` in Rust 2024 edition. These tests run
//! single-threaded via `--test-threads=1`, so env access is safe within each test.

use std::path::PathBuf;
use std::process::Command;

use sourcelab_domain::lore::{LoreIntegrationError, LoreRepositoryService, RepositoryLocation};
use sourcelab_lore_integration::{LoreCliAdapter, LoreCliConfig};
use tempfile::TempDir;

fn mock_binary() -> PathBuf {
    let workspace = PathBuf::from(env!("CARGO_MANIFEST_DIR")).join("../..");
    workspace
        .join("target/debug/mock-lore")
        .canonicalize()
        .expect("mock-lore must be built: cargo build -p mock-lore")
}

fn mock_config(mock: &std::path::Path, tmp: &std::path::Path) -> LoreCliConfig {
    LoreCliConfig {
        binary_path: mock.to_path_buf(),
        storage_root: tmp.to_path_buf(),
        ..LoreCliConfig::new(mock.to_path_buf())
    }
}

fn random_location() -> RepositoryLocation {
    RepositoryLocation {
        repository_id: sourcelab_domain::RepositoryId::new(),
        storage_id: sourcelab_domain::RepositoryStorageId::new(),
    }
}

fn ensure_mock_built() {
    let _ = Command::new("cargo")
        .args(["build", "-p", "mock-lore"])
        .current_dir(env!("CARGO_MANIFEST_DIR"))
        .output();
}

// SAFETY: all tests run single-threaded via --test-threads=1
unsafe fn set_mode(mode: &str) {
    unsafe {
        std::env::set_var("MOCK_LORE_MODE", mode);
    }
}
unsafe fn clear_mode() {
    unsafe {
        std::env::remove_var("MOCK_LORE_MODE");
    }
}

// --- Test 1: Non-existent binary -> IncompatibleVersion ---

#[tokio::test]
async fn non_existent_binary_returns_incompatible() {
    let tmp = TempDir::new().unwrap();
    let config = LoreCliConfig {
        binary_path: tmp.path().join("no-such-binary"),
        storage_root: tmp.path().to_path_buf(),
        ..LoreCliConfig::new(tmp.path().join("no-such-binary"))
    };
    let result = LoreCliAdapter::new(config).await;
    assert!(result.is_err());
    assert!(matches!(
        result.err(),
        Some(LoreIntegrationError::IncompatibleVersion)
    ));
}

// --- Test 2: Incompatible version -> IncompatibleVersion ---

#[tokio::test]
async fn incompatible_version_returns_error() {
    ensure_mock_built();
    let tmp = TempDir::new().unwrap();
    let mock = mock_binary();
    let config = LoreCliConfig {
        binary_path: mock.clone(),
        storage_root: tmp.path().to_path_buf(),
        minimum_version: "0.9.0".to_string(),
        ..LoreCliConfig::new(mock)
    };
    unsafe {
        set_mode("incompatible-version");
        std::env::set_var("MOCK_LORE_VERSION", "lore 0.7.0");
    }
    let result = LoreCliAdapter::new(config).await;
    assert!(matches!(
        result.err(),
        Some(LoreIntegrationError::IncompatibleVersion)
    ));
    unsafe {
        clear_mode();
        std::env::remove_var("MOCK_LORE_VERSION");
    }
}

// --- Test 3: Malformed NDJSON -> skipped, complete found -> Ok ---

#[tokio::test]
async fn malformed_ndjson_lines_skipped() {
    ensure_mock_built();
    let tmp = TempDir::new().unwrap();
    let mock = mock_binary();
    unsafe {
        set_mode("malformed-ndjson");
    }
    let config = mock_config(&mock, tmp.path());
    let adapter = LoreCliAdapter::new(config).await.unwrap();
    let result = adapter.create_repository(random_location()).await;
    assert!(result.is_ok(), "malformed lines skipped, complete found");
    unsafe {
        clear_mode();
    }
}

// --- Test 4: No complete event -> Internal ---

#[tokio::test]
async fn no_complete_event_returns_internal() {
    ensure_mock_built();
    let tmp = TempDir::new().unwrap();
    let mock = mock_binary();
    unsafe {
        set_mode("no-complete");
    }
    let config = mock_config(&mock, tmp.path());
    let adapter = LoreCliAdapter::new(config).await.unwrap();
    let result = adapter.create_repository(random_location()).await;
    assert!(matches!(result.err(), Some(LoreIntegrationError::Internal)));
    unsafe {
        clear_mode();
    }
}

// --- Test 5a: Oversized stdout -> ResourceLimitExceeded ---

#[tokio::test]
async fn oversized_stdout_returns_resource_limit() {
    ensure_mock_built();
    let tmp = TempDir::new().unwrap();
    let mock = mock_binary();
    unsafe {
        set_mode("large-stdout");
        std::env::set_var("MOCK_LORE_SIZE", "65536");
    }
    let mut config = mock_config(&mock, tmp.path());
    config.max_output_bytes = 4096;
    let adapter = LoreCliAdapter::new(config).await.unwrap();
    let result = adapter.create_repository(random_location()).await;
    assert!(matches!(
        result.err(),
        Some(LoreIntegrationError::ResourceLimitExceeded)
    ));
    unsafe {
        clear_mode();
        std::env::remove_var("MOCK_LORE_SIZE");
    }
}

// --- Test 5b: Oversized stderr -> ResourceLimitExceeded ---

#[tokio::test]
async fn oversized_stderr_returns_resource_limit() {
    ensure_mock_built();
    let tmp = TempDir::new().unwrap();
    let mock = mock_binary();
    unsafe {
        set_mode("large-stderr");
        std::env::set_var("MOCK_LORE_SIZE", "65536");
    }
    let mut config = mock_config(&mock, tmp.path());
    config.max_output_bytes = 4096;
    let adapter = LoreCliAdapter::new(config).await.unwrap();
    let result = adapter.create_repository(random_location()).await;
    assert!(matches!(
        result.err(),
        Some(LoreIntegrationError::ResourceLimitExceeded)
    ));
    unsafe {
        clear_mode();
        std::env::remove_var("MOCK_LORE_SIZE");
    }
}

// --- Test 6: Timeout kills child -> RepositoryBusy, no orphan ---

#[tokio::test]
async fn timeout_kills_child_returns_busy() {
    ensure_mock_built();
    let tmp = TempDir::new().unwrap();
    let mock = mock_binary();
    unsafe {
        set_mode("sleep");
        std::env::set_var("MOCK_LORE_SLEEP_SECS", "300");
    }
    let mut config = mock_config(&mock, tmp.path());
    config.operation_timeout = std::time::Duration::from_millis(200);
    let adapter = LoreCliAdapter::new(config).await.unwrap();
    let result = adapter.create_repository(random_location()).await;
    assert!(matches!(
        result.err(),
        Some(LoreIntegrationError::RepositoryBusy)
    ));
    // Verify no actively running orphan (zombies are expected after kill_on_drop)
    std::thread::sleep(std::time::Duration::from_millis(300));
    let output = Command::new("ps")
        .args(["-eo", "stat,args"])
        .output()
        .unwrap();
    let stdout = String::from_utf8_lossy(&output.stdout);
    let running: Vec<&str> = stdout
        .lines()
        .filter(|l| l.contains("mock-lore") && !l.starts_with('Z'))
        .collect();
    assert!(
        running.is_empty(),
        "no actively running mock-lore should remain, found: {running:?}"
    );
    unsafe {
        clear_mode();
        std::env::remove_var("MOCK_LORE_SLEEP_SECS");
    }
}

// --- Baseline: Mock success ---

#[tokio::test]
async fn mock_success_produces_valid_result() {
    ensure_mock_built();
    let tmp = TempDir::new().unwrap();
    let mock = mock_binary();
    unsafe {
        set_mode("success");
    }
    let config = mock_config(&mock, tmp.path());
    let adapter = LoreCliAdapter::new(config).await.unwrap();
    let result = adapter.create_repository(random_location()).await;
    assert!(result.is_ok());
    unsafe {
        clear_mode();
    }
}

// --- Baseline: Fail-complete -> InvalidRepositoryPath (map_status(1)) ---

#[tokio::test]
async fn fail_complete_returns_invalid_path() {
    ensure_mock_built();
    let tmp = TempDir::new().unwrap();
    let mock = mock_binary();
    unsafe {
        set_mode("fail-complete");
    }
    let config = mock_config(&mock, tmp.path());
    let adapter = LoreCliAdapter::new(config).await.unwrap();
    let result = adapter.create_repository(random_location()).await;
    // complete.status=1 -> map_status(1) -> InvalidRepositoryPath
    assert!(matches!(
        result.err(),
        Some(LoreIntegrationError::InvalidRepositoryPath)
    ));
    unsafe {
        clear_mode();
    }
}
