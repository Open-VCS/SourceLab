//! Lore process supervision integration tests.
//!
//! These tests exercise the real `loreserver` binary to verify spawn,
//! health, persistence, and shutdown behavior.

use std::time::Duration;

use sourcelab_server::lore::toml::{
    ensure_store_dirs, generate_loreserver_toml, write_loreserver_toml,
};
use sourcelab_server::lore::{LoreConfig, LoreConfigError, LoreProcessManager, LoreStatus};

/// Returns true if the loreserver binary is available for integration tests.
fn loreserver_available() -> bool {
    std::path::Path::new("ThirdParty/lore/loreserver").exists()
}

// ============================================================
// LoreConfig unit tests
// ============================================================

#[test]
fn config_defaults_are_safe() {
    let config = LoreConfig::default();
    assert!(!config.enabled);
    assert!(config.is_loopback());
    assert_eq!(config.lore_port, 41337);
    assert_eq!(config.health_port, 41339);
}

#[test]
fn config_from_env_overrides() {
    // SAFETY: these tests run single-threaded with no concurrent env access
    unsafe {
        std::env::set_var("SOURCELAB_LORE_ENABLED", "true");
        std::env::set_var("SOURCELAB_LORE_PORT", "50000");
        std::env::set_var("SOURCELAB_LORE_HEALTH_PORT", "50001");
        std::env::set_var("SOURCELAB_LORE_BIND_HOST", "127.0.0.1");
    }

    let config = LoreConfig::from_env();
    assert!(config.enabled);
    assert_eq!(config.lore_port, 50000);
    assert_eq!(config.health_port, 50001);

    // Clean up
    unsafe {
        std::env::remove_var("SOURCELAB_LORE_ENABLED");
        std::env::remove_var("SOURCELAB_LORE_PORT");
        std::env::remove_var("SOURCELAB_LORE_HEALTH_PORT");
        std::env::remove_var("SOURCELAB_LORE_BIND_HOST");
    }
}

#[test]
fn config_rejects_non_loopback_insecure_disabled() {
    let tmp = tempfile::tempdir().unwrap();
    let binary = tmp.path().join("loreserver");
    std::fs::write(&binary, "#!/bin/sh\n").unwrap();
    #[cfg(unix)]
    {
        use std::os::unix::fs::PermissionsExt;
        std::fs::set_permissions(&binary, std::fs::Permissions::from_mode(0o755)).unwrap();
    }
    let config = LoreConfig {
        enabled: true,
        server_binary: binary,
        data_root: tmp.path().join("data"),
        bind_host: "0.0.0.0".to_string(),
        insecure_development: false,
        ..Default::default()
    };
    let err = config.validate().unwrap_err();
    assert!(
        matches!(err, LoreConfigError::NonLoopbackWithoutInsecure { .. }),
        "expected NonLoopbackWithoutInsecure, got: {err}"
    );
}

#[test]
fn config_accepts_loopback() {
    let tmp = tempfile::tempdir().unwrap();
    let binary = tmp.path().join("loreserver");
    std::fs::write(&binary, "#!/bin/sh\n").unwrap();
    #[cfg(unix)]
    {
        use std::os::unix::fs::PermissionsExt;
        std::fs::set_permissions(&binary, std::fs::Permissions::from_mode(0o755)).unwrap();
    }
    let config = LoreConfig {
        enabled: true,
        server_binary: binary,
        data_root: tmp.path().join("data"),
        bind_host: "127.0.0.1".to_string(),
        insecure_development: false,
        ..Default::default()
    };
    assert!(config.validate().is_ok());
}

// ============================================================
// TOML generation tests
// ============================================================

#[test]
fn toml_generation_contains_all_sections() {
    let config = LoreConfig::default();
    let toml = generate_loreserver_toml(&config);
    assert!(toml.contains("[server]"));
    assert!(toml.contains("[server.quic]"));
    assert!(toml.contains("[server.grpc]"));
    assert!(toml.contains("[server.http]"));
    assert!(toml.contains("[immutable_store]"));
    assert!(toml.contains("[mutable_store]"));
    assert!(toml.contains("[lock_store]"));
}

#[test]
fn toml_pins_explicit_store_paths() {
    let tmp = tempfile::tempdir().unwrap();
    let config = LoreConfig {
        data_root: tmp.path().to_path_buf(),
        ..Default::default()
    };
    let toml = generate_loreserver_toml(&config);
    assert!(toml.contains(&config.immutable_store_path().display().to_string()));
    assert!(toml.contains(&config.mutable_store_path().display().to_string()));
    assert!(toml.contains(&config.lock_store_path().display().to_string()));
}

#[test]
fn toml_binds_health_to_loopback() {
    let config = LoreConfig::default();
    let toml = generate_loreserver_toml(&config);
    assert!(toml.contains("host = \"127.0.0.1\""));
    assert!(toml.contains(&format!("port = {}", config.health_port)));
}

#[test]
fn toml_writes_to_disk() {
    let tmp = tempfile::tempdir().unwrap();
    let config = LoreConfig {
        data_root: tmp.path().to_path_buf(),
        ..Default::default()
    };
    let path = write_loreserver_toml(&config).unwrap();
    assert!(path.exists());
    let content = std::fs::read_to_string(&path).unwrap();
    assert!(content.contains("[server]"));
}

#[test]
fn ensure_store_dirs_creates_directories() {
    let tmp = tempfile::tempdir().unwrap();
    let config = LoreConfig {
        data_root: tmp.path().to_path_buf(),
        ..Default::default()
    };
    ensure_store_dirs(&config).unwrap();
    assert!(config.immutable_store_path().is_dir());
    assert!(config.mutable_store_path().is_dir());
    assert!(config.lock_store_path().is_dir());
}

// ============================================================
// LoreProcessManager unit tests
// ============================================================

#[tokio::test]
async fn disabled_manager_starts_immediately() {
    let config = LoreConfig::default(); // enabled = false
    let mut manager = LoreProcessManager::new(config);
    manager.start().await.unwrap();
    assert_eq!(manager.status().await, LoreStatus::Disabled);
}

#[tokio::test]
async fn shutdown_on_disabled_is_noop() {
    let config = LoreConfig::default();
    let mut manager = LoreProcessManager::new(config);
    manager.shutdown().await;
    assert_eq!(manager.status().await, LoreStatus::NotStarted);
}

#[tokio::test]
async fn prepare_creates_data_dirs_and_toml() {
    let tmp = tempfile::tempdir().unwrap();
    let config = LoreConfig {
        data_root: tmp.path().to_path_buf(),
        ..Default::default()
    };
    let manager = LoreProcessManager::new(config.clone());
    manager.prepare().unwrap();
    assert!(config.immutable_store_path().is_dir());
    assert!(config.mutable_store_path().is_dir());
    assert!(config.lock_store_path().is_dir());
    assert!(config.config_path().exists());
}

// ============================================================
// Real binary integration tests (require loreserver binary)
// ============================================================

#[tokio::test]
async fn real_binary_spawn_and_health() {
    if !loreserver_available() {
        eprintln!("skipping: loreserver binary not found");
        return;
    }

    let tmp = tempfile::tempdir().unwrap();
    let config = LoreConfig {
        enabled: true,
        server_binary: "ThirdParty/lore/loreserver".into(),
        data_root: tmp.path().join("lore-data"),
        lore_port: 41900,
        health_port: 41901,
        start_timeout: Duration::from_secs(15),
        shutdown_timeout: Duration::from_secs(5),
        ..Default::default()
    };

    let mut manager = LoreProcessManager::new(config.clone());
    manager.start().await.expect("loreserver should start");
    assert_eq!(manager.status().await, LoreStatus::Ready);

    // Verify health endpoint
    let health_url = config.health_url();
    let resp = reqwest::get(&health_url)
        .await
        .expect("health request should succeed");
    assert!(resp.status().is_success());

    // Verify persistent store dirs exist
    assert!(config.immutable_store_path().is_dir());
    assert!(config.mutable_store_path().is_dir());
    assert!(config.lock_store_path().is_dir());

    // Verify TOML was written
    assert!(config.config_path().exists());

    // Graceful shutdown
    manager.shutdown().await;
    assert_eq!(manager.status().await, LoreStatus::Exited);

    // Verify ports are freed
    tokio::time::sleep(Duration::from_millis(200)).await;
    let tcp_free = tokio::net::TcpListener::bind(format!("127.0.0.1:{}", config.lore_port))
        .await
        .is_ok();
    assert!(tcp_free, "TCP port should be freed after shutdown");
}

#[tokio::test]
async fn real_binary_unexpected_exit_detected() {
    if !loreserver_available() {
        eprintln!("skipping: loreserver binary not found");
        return;
    }

    let tmp = tempfile::tempdir().unwrap();
    let config = LoreConfig {
        enabled: true,
        server_binary: "ThirdParty/lore/loreserver".into(),
        data_root: tmp.path().join("lore-data"),
        lore_port: 41902,
        health_port: 41903,
        start_timeout: Duration::from_secs(15),
        shutdown_timeout: Duration::from_secs(5),
        ..Default::default()
    };

    let mut manager = LoreProcessManager::new(config);
    manager.start().await.expect("loreserver should start");
    assert_eq!(manager.status().await, LoreStatus::Ready);

    // Kill the process directly
    if let Some(pid) = manager.pid().await {
        unsafe {
            libc::kill(pid as i32, libc::SIGKILL);
        }
    }

    // Wait for exit detection
    for _ in 0..50 {
        tokio::time::sleep(Duration::from_millis(100)).await;
        if manager.status().await == LoreStatus::Exited {
            break;
        }
    }
    assert_eq!(manager.status().await, LoreStatus::Exited);
}

#[tokio::test]
async fn real_binary_missing_binary_fails() {
    let tmp = tempfile::tempdir().unwrap();
    let config = LoreConfig {
        enabled: true,
        server_binary: "/nonexistent/loreserver".into(),
        data_root: tmp.path().join("lore-data"),
        ..Default::default()
    };

    let mut manager = LoreProcessManager::new(config);
    let result = manager.start().await;
    assert!(result.is_err(), "should fail with missing binary");
}

#[tokio::test]
async fn real_binary_port_conflict() {
    if !loreserver_available() {
        eprintln!("skipping: loreserver binary not found");
        return;
    }

    // Occupy the port first
    let _listener = tokio::net::TcpListener::bind("127.0.0.1:41904")
        .await
        .unwrap();

    let tmp = tempfile::tempdir().unwrap();
    let config = LoreConfig {
        enabled: true,
        server_binary: "ThirdParty/lore/loreserver".into(),
        data_root: tmp.path().join("lore-data"),
        lore_port: 41904,
        health_port: 41905,
        start_timeout: Duration::from_secs(5),
        shutdown_timeout: Duration::from_secs(3),
        ..Default::default()
    };

    let mut manager = LoreProcessManager::new(config);
    let result = manager.start().await;
    // Should either fail to start or timeout on health
    assert!(result.is_err(), "should fail with occupied port");
}
