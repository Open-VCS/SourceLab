//! Real binary integration tests for Lore process supervision.
//!
//! These tests exercise the actual `loreserver` binary to verify
//! spawn, health, persistence, and shutdown behavior.

use std::time::Duration;

use nix::sys::signal::{self, Signal};
use nix::unistd::Pid;
use sourcelab_server::lore::{LoreConfig, LoreProcessManager, LoreStatus};

use super::loreserver_available;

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

    // Verify UDP port (QUIC) is bound — attempt bind should fail with AddrInUse
    let udp_bound = tokio::net::UdpSocket::bind(format!("127.0.0.1:{}", config.lore_port))
        .await;
    assert!(
        udp_bound.is_err(),
        "UDP port {} should be bound by loreserver",
        config.lore_port
    );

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

    // Kill the process directly using safe nix API
    if let Some(pid) = manager.pid().await {
        let _ = signal::kill(Pid::from_raw(pid as i32), Signal::SIGKILL);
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
