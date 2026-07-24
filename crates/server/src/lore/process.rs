//! Lore server process manager.
//!
//! Spawns, monitors, and gracefully shuts down the `loreserver` child process
//! with health polling, bounded log capture, and readiness gating.

use std::collections::VecDeque;
use std::sync::Arc;

use nix::sys::signal::{self, Signal};
use nix::unistd::Pid;
use tokio::io::{AsyncBufReadExt, BufReader};
use tokio::process::Command;
use tokio::sync::{Mutex, oneshot};
use tracing::{error, info, warn};

use super::config::LoreConfig;
use super::toml::{ensure_store_dirs, write_loreserver_toml};

/// Status of the managed Lore server process.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum LoreStatus {
    /// Process not started.
    NotStarted,
    /// Process spawned, waiting for health check.
    Starting,
    /// Process is healthy and accepting connections.
    Ready,
    /// Process exited unexpectedly.
    Exited,
    /// Lore supervision is disabled.
    Disabled,
}

/// Shared state for the Lore process manager.
struct ManagerState {
    status: LoreStatus,
    logs: VecDeque<String>,
    pid: Option<u32>,
}

/// Manages a persistent `loreserver` child process.
///
/// Handles spawn, health polling, log capture, readiness gating, and
/// graceful shutdown. The process is owned by this manager — it is never
/// an independently deployed service.
pub struct LoreProcessManager {
    config: LoreConfig,
    state: Arc<Mutex<ManagerState>>,
    shutdown_tx: Option<oneshot::Sender<()>>,
}

impl LoreProcessManager {
    /// Creates a new manager with the given config. Does not start the process.
    pub fn new(config: LoreConfig) -> Self {
        Self {
            config,
            state: Arc::new(Mutex::new(ManagerState {
                status: LoreStatus::NotStarted,
                logs: VecDeque::new(),
                pid: None,
            })),
            shutdown_tx: None,
        }
    }

    /// Returns the current Lore server status.
    pub async fn status(&self) -> LoreStatus {
        self.state.lock().await.status.clone()
    }

    /// Returns the captured log lines (up to max_log_lines).
    pub async fn logs(&self) -> Vec<String> {
        self.state.lock().await.logs.iter().cloned().collect()
    }

    /// Returns the PID of the managed process, if known.
    pub async fn pid(&self) -> Option<u32> {
        self.state.lock().await.pid
    }

    /// Prepares the Lore data directories and writes the TOML config.
    ///
    /// Does not spawn the process — call [`start`] for that.
    pub fn prepare(&self) -> Result<(), LorePrepareError> {
        self.config
            .validate()
            .map_err(|e| LorePrepareError::Config(e.to_string()))?;
        ensure_store_dirs(&self.config).map_err(|e| LorePrepareError::Io(e.to_string()))?;
        write_loreserver_toml(&self.config).map_err(|e| LorePrepareError::Io(e.to_string()))?;
        info!(data_root = %self.config.data_root.display(), "lore data directories prepared");
        Ok(())
    }

    /// Starts the loreserver process and polls for health.
    ///
    /// Spawns with explicit `tokio::process::Command`, `kill_on_drop(true)`,
    /// bounded stdout/stderr capture, and a health polling loop.
    /// Returns an error if the start timeout is exceeded.
    pub async fn start(&mut self) -> Result<(), LoreStartError> {
        if !self.config.enabled {
            let mut state = self.state.lock().await;
            state.status = LoreStatus::Disabled;
            return Ok(());
        }

        self.prepare()
            .map_err(|e| LoreStartError::PrepareFailed(e.to_string()))?;

        let config_path = self.config.config_path();
        let binary = &self.config.server_binary;
        let max_log = self.config.max_log_lines;

        info!(binary = %binary.display(), "spawning loreserver");

        let mut child = Command::new(binary)
            .arg("--config")
            .arg(config_path.parent().unwrap_or(&self.config.data_root))
            .kill_on_drop(true)
            .stdout(std::process::Stdio::piped())
            .stderr(std::process::Stdio::piped())
            .spawn()
            .map_err(|e| LoreStartError::SpawnFailed(e.to_string()))?;

        let pid = child.id();
        {
            let mut state = self.state.lock().await;
            state.status = LoreStatus::Starting;
            state.pid = pid;
        }

        // Spawn log capture tasks
        let logs = self.state.clone();
        if let Some(stdout) = child.stdout.take() {
            let max = max_log;
            tokio::spawn(async move {
                let mut lines = BufReader::new(stdout).lines();
                while let Ok(Some(line)) = lines.next_line().await {
                    let mut state = logs.lock().await;
                    if state.logs.len() >= max {
                        state.logs.pop_front();
                    }
                    state.logs.push_back(line);
                }
            });
        }
        let logs = self.state.clone();
        if let Some(stderr) = child.stderr.take() {
            let max = max_log;
            tokio::spawn(async move {
                let mut lines = BufReader::new(stderr).lines();
                while let Ok(Some(line)) = lines.next_line().await {
                    let mut state = logs.lock().await;
                    if state.logs.len() >= max {
                        state.logs.pop_front();
                    }
                    state.logs.push_back(format!("[stderr] {line}"));
                }
            });
        }

        // Health polling loop with timeout
        let health_url = self.config.health_url();
        let start_timeout = self.config.start_timeout;
        let state = self.state.clone();

        let (shutdown_tx, mut shutdown_rx) = oneshot::channel();
        self.shutdown_tx = Some(shutdown_tx);

        // Spawn a monitor task that watches for child exit
        let monitor_state = state.clone();
        let mut monitor_child = child;
        let _monitor_exit_token = tokio::spawn(async move {
            let status = monitor_child.wait().await;
            let mut state = monitor_state.lock().await;
            state.status = LoreStatus::Exited;
            match status {
                Ok(exit) => error!(?exit, "loreserver process exited"),
                Err(e) => error!(error = %e, "failed to wait on loreserver"),
            }
        });

        // Health polling
        let poll_state = state.clone();
        tokio::spawn(async move {
            let start = tokio::time::Instant::now();
            loop {
                let result = tokio::time::timeout(
                    std::time::Duration::from_secs(2),
                    reqwest::get(&health_url),
                )
                .await;
                let healthy = match result {
                    Ok(Ok(resp)) => resp.status().is_success(),
                    _ => false,
                };
                if healthy {
                    let mut st = poll_state.lock().await;
                    if st.status == LoreStatus::Starting {
                        st.status = LoreStatus::Ready;
                        info!("loreserver is healthy and ready");
                    }
                    return;
                }
                if start.elapsed() > start_timeout {
                    let mut st = poll_state.lock().await;
                    st.status = LoreStatus::Exited;
                    error!("loreserver health check timed out after {start_timeout:?}");
                    return;
                }
                // Check if shutdown was requested during polling
                if shutdown_rx.try_recv().is_ok() {
                    return;
                }
                tokio::time::sleep(std::time::Duration::from_millis(200)).await;
            }
        });

        // Wait for the start timeout to resolve or for readiness
        let wait_start = tokio::time::Instant::now();
        loop {
            {
                let st = self.state.lock().await;
                if st.status == LoreStatus::Ready {
                    return Ok(());
                }
                if st.status == LoreStatus::Exited {
                    return Err(LoreStartError::HealthTimeout(
                        "process exited before becoming healthy".to_string(),
                    ));
                }
            }
            if wait_start.elapsed() > start_timeout {
                return Err(LoreStartError::HealthTimeout(format!(
                    "loreserver did not become healthy within {start_timeout:?}"
                )));
            }
            tokio::time::sleep(std::time::Duration::from_millis(50)).await;
        }
    }

    /// Gracefully shuts down the loreserver process.
    ///
    /// Sends SIGTERM, waits for the configured shutdown timeout,
    /// then force-kills if the process hasn't exited.
    pub async fn shutdown(&mut self) {
        if let Some(tx) = self.shutdown_tx.take() {
            let _ = tx.send(());
        }

        let mut state = self.state.lock().await;
        if state.status != LoreStatus::Ready && state.status != LoreStatus::Starting {
            return;
        }

        let pid = state.pid;
        let timeout = self.config.shutdown_timeout;

        // Send SIGTERM via safe nix API
        if let Some(pid) = pid {
            info!(pid, "sending SIGTERM to loreserver");
            let _ = signal::kill(Pid::from_raw(pid as i32), Signal::SIGTERM);
        }

        // Wait for process to exit or timeout
        let start = tokio::time::Instant::now();
        loop {
            if state.status == LoreStatus::Exited {
                info!("loreserver shut down gracefully");
                break;
            }
            if start.elapsed() > timeout {
                if let Some(pid) = pid {
                    warn!(pid, "force-killing loreserver after timeout");
                    let _ = signal::kill(Pid::from_raw(pid as i32), Signal::SIGKILL);
                }
                break;
            }
            drop(state);
            tokio::time::sleep(std::time::Duration::from_millis(50)).await;
            state = self.state.lock().await;
        }

        state.status = LoreStatus::Exited;
    }
}

/// Errors during Lore process preparation.
#[derive(Debug, thiserror::Error)]
pub enum LorePrepareError {
    #[error("config validation failed: {0}")]
    Config(String),
    #[error("IO error: {0}")]
    Io(String),
}

/// Errors during Lore process start.
#[derive(Debug, thiserror::Error)]
pub enum LoreStartError {
    #[error("preparation failed: {0}")]
    PrepareFailed(String),
    #[error("spawn failed: {0}")]
    SpawnFailed(String),
    #[error("health check timeout: {0}")]
    HealthTimeout(String),
}

#[cfg(test)]
mod tests {
    use super::*;

    #[tokio::test]
    async fn disabled_manager_starts_immediately() {
        let config = LoreConfig {
            enabled: false,
            ..Default::default()
        };
        let mut manager = LoreProcessManager::new(config);
        manager.start().await.unwrap();
        assert_eq!(manager.status().await, LoreStatus::Disabled);
    }

    #[tokio::test]
    async fn shutdown_on_disabled_is_noop() {
        let config = LoreConfig {
            enabled: false,
            ..Default::default()
        };
        let mut manager = LoreProcessManager::new(config);
        manager.shutdown().await;
        assert_eq!(manager.status().await, LoreStatus::NotStarted);
    }
}
