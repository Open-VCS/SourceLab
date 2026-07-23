//! Lore CLI runner using `tokio::process::Command`.

use std::path::Path;
use std::process::Stdio;
use std::time::Duration;

use tokio::io::AsyncReadExt;
use tokio::process::Command;
use tokio::time::timeout;

use crate::config::LoreCliConfig;

/// Result of a single lore CLI invocation.
#[derive(Debug)]
pub struct CliOutput {
    /// The process exit code, or -1 if unavailable.
    pub exit_code: i32,
    /// Captured stdout (NDJSON lines).
    pub stdout: String,
    /// Captured stderr.
    pub stderr: String,
}

/// Runs lore CLI commands using explicit argv via `tokio::process::Command`.
///
/// All invocations use `--json --offline --non-interactive --no-pager` as
/// global flags. The runner enforces `kill_on_drop` and bounded timeouts.
pub struct CliRunner {
    config: LoreCliConfig,
}

impl CliRunner {
    /// Creates a new runner with the given configuration.
    #[must_use]
    pub fn new(config: LoreCliConfig) -> Self {
        Self { config }
    }

    /// Returns a reference to the runner's configuration.
    #[must_use]
    pub fn config(&self) -> &LoreCliConfig {
        &self.config
    }

    /// Invokes the lore binary with the given repository path and arguments.
    ///
    /// The `repo_path` must be a directory containing a `.lore` directory (for
    /// most commands) or an empty directory (for `repository create`). The
    /// runner sets `current_dir` to `repo_path` for CWD-sensitive commands.
    ///
    /// # Errors
    ///
    /// Returns `Err` if the process cannot be spawned, times out, or if
    /// stdout/stderr exceeds the configured size limit.
    pub async fn run(
        &self,
        repo_path: &Path,
        args: &[&str],
        operation_timeout: Duration,
    ) -> Result<CliOutput, CliError> {
        let output = timeout(operation_timeout, self.spawn_and_capture(repo_path, args))
            .await
            .map_err(|_| CliError::Timeout(operation_timeout))??;

        Ok(output)
    }

    /// Invokes the lore binary without `--repository`, using only CWD.
    ///
    /// This is needed for `file write` which resolves `--path` relative to CWD
    /// rather than using `--repository`.
    ///
    /// # Errors
    ///
    /// Returns `Err` if the process cannot be spawned, times out, or if
    /// stdout/stderr exceeds the configured size limit.
    pub async fn run_cwd_only(
        &self,
        cwd: &Path,
        args: &[&str],
        operation_timeout: Duration,
    ) -> Result<CliOutput, CliError> {
        let output = timeout(operation_timeout, self.spawn_cwd_only(cwd, args))
            .await
            .map_err(|_| CliError::Timeout(operation_timeout))??;

        Ok(output)
    }

    /// Spawns the process with only CWD (no --repository).
    async fn spawn_cwd_only(&self, cwd: &Path, args: &[&str]) -> Result<CliOutput, CliError> {
        let mut child = Command::new(&self.config.binary_path)
            .arg("--json")
            .arg("--offline")
            .arg("--non-interactive")
            .arg("--no-pager")
            .args(args)
            .current_dir(cwd)
            .stdout(Stdio::piped())
            .stderr(Stdio::piped())
            .kill_on_drop(true)
            .spawn()
            .map_err(CliError::Spawn)?;

        let mut stdout = String::new();
        let mut stderr = String::new();

        if let Some(ref mut out) = child.stdout {
            let bytes = read_bounded(out, self.config.max_output_bytes).await?;
            stdout = String::from_utf8_lossy(&bytes).to_string();
        }

        if let Some(ref mut err) = child.stderr {
            let bytes = read_bounded(err, self.config.max_output_bytes).await?;
            stderr = String::from_utf8_lossy(&bytes).to_string();
        }

        let status = child
            .wait()
            .await
            .map_err(|e| CliError::Wait(e.to_string()))?;

        let exit_code = status.code().unwrap_or(-1);

        Ok(CliOutput {
            exit_code,
            stdout,
            stderr,
        })
    }
    /// Spawns the process and captures output.
    async fn spawn_and_capture(
        &self,
        repo_path: &Path,
        args: &[&str],
    ) -> Result<CliOutput, CliError> {
        let mut child = Command::new(&self.config.binary_path)
            .arg("--json")
            .arg("--repository")
            .arg(repo_path)
            .arg("--offline")
            .arg("--non-interactive")
            .arg("--no-pager")
            .args(args)
            .current_dir(repo_path)
            .stdout(Stdio::piped())
            .stderr(Stdio::piped())
            .kill_on_drop(true)
            .spawn()
            .map_err(CliError::Spawn)?;

        let mut stdout = String::new();
        let mut stderr = String::new();

        if let Some(ref mut out) = child.stdout {
            let bytes = read_bounded(out, self.config.max_output_bytes).await?;
            stdout = String::from_utf8_lossy(&bytes).to_string();
        }

        if let Some(ref mut err) = child.stderr {
            let bytes = read_bounded(err, self.config.max_output_bytes).await?;
            stderr = String::from_utf8_lossy(&bytes).to_string();
        }

        let status = child
            .wait()
            .await
            .map_err(|e| CliError::Wait(e.to_string()))?;

        let exit_code = status.code().unwrap_or(-1);

        Ok(CliOutput {
            exit_code,
            stdout,
            stderr,
        })
    }
}

/// Reads from an async reader up to `max_bytes`, returning what was read.
/// Returns `Err(OutputTooLarge)` if the stream contains more data.
async fn read_bounded(
    reader: &mut (impl tokio::io::AsyncRead + Unpin),
    max_bytes: usize,
) -> Result<Vec<u8>, CliError> {
    let mut buf = Vec::with_capacity(min(max_bytes, 64 * 1024));
    let mut temp = [0u8; 8192];
    let mut total = 0usize;
    loop {
        let n = reader
            .read(&mut temp)
            .await
            .map_err(|e| CliError::ReadOutput(e.to_string()))?;
        if n == 0 {
            break;
        }
        let remaining = max_bytes.saturating_sub(total);
        let take = n.min(remaining);
        buf.extend_from_slice(&temp[..take]);
        total += take;
        if total >= max_bytes {
            // Drain remaining data to detect true overflow vs exact-fit.
            let mut overflow = 0u64;
            let mut drain = [0u8; 8192];
            loop {
                match reader.read(&mut drain).await {
                    Ok(0) | Err(_) => break,
                    Ok(n) => overflow += n as u64,
                }
            }
            if overflow > 0 {
                return Err(CliError::OutputTooLarge(max_bytes));
            }
            break;
        }
    }
    Ok(buf)
}

/// Errors from CLI invocation.
#[derive(Debug, thiserror::Error)]
pub enum CliError {
    #[error("failed to spawn lore binary: {0}")]
    Spawn(std::io::Error),
    #[error("lore operation timed out after {0:?}")]
    Timeout(Duration),
    #[error("failed to read process output: {0}")]
    ReadOutput(String),
    #[error("failed to wait for process: {0}")]
    Wait(String),
    #[error("process output exceeded {0} byte limit")]
    OutputTooLarge(usize),
}

fn min(a: usize, b: usize) -> usize {
    if a < b { a } else { b }
}
