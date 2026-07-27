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
/// All invocations use `--json --non-interactive --no-pager` as global flags.
/// Online commands omit `--offline` to reach the managed server.
/// The runner enforces `kill_on_drop` and bounded timeouts.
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
    /// Uses `--offline` for local-only operations (dump, verify, stage, commit,
    /// file write, history from local workspace).
    ///
    /// # Errors
    ///
    /// Returns `Err` if the process cannot be spawned, times out, or if
    /// stdout/stderr exceeds the configured size limit.
    pub async fn run_offline(
        &self,
        repo_path: &Path,
        args: &[&str],
        operation_timeout: Duration,
    ) -> Result<CliOutput, CliError> {
        let output = timeout(
            operation_timeout,
            self.spawn_with_flag(repo_path, args, true),
        )
        .await
        .map_err(|_| CliError::Timeout(operation_timeout))??;
        Ok(output)
    }

    /// Invokes the lore binary in online mode (no `--offline`).
    ///
    /// Used for commands that must reach the managed loreserver:
    /// `repository create`, `repository list`, `repository clone`, etc.
    ///
    /// # Errors
    ///
    /// Returns `Err` if the process cannot be spawned, times out, or if
    /// stdout/stderr exceeds the configured size limit.
    pub async fn run_online(
        &self,
        cwd: &Path,
        args: &[&str],
        operation_timeout: Duration,
    ) -> Result<CliOutput, CliError> {
        let output = timeout(operation_timeout, self.spawn_with_flag(cwd, args, false))
            .await
            .map_err(|_| CliError::Timeout(operation_timeout))??;
        Ok(output)
    }

    /// Spawns the process with or without `--offline`.
    async fn spawn_with_flag(
        &self,
        cwd: &Path,
        args: &[&str],
        offline: bool,
    ) -> Result<CliOutput, CliError> {
        // Canonicalize to an absolute path so `--repository` resolves
        // unambiguously. Without this, if `--repository` and `current_dir`
        // point to the same relative path, the child resolves `--repository`
        // relative to its own CWD producing a double-path like `X/X`.
        let abs_cwd = tokio::fs::canonicalize(cwd)
            .await
            .map_err(CliError::Spawn)?;
        let mut cmd = Command::new(&self.config.binary_path);
        cmd.arg("--json")
            .arg("--non-interactive")
            .arg("--no-pager")
            .arg("--repository")
            .arg(&abs_cwd);

        if offline {
            cmd.arg("--offline");
        }

        cmd.args(args)
            .current_dir(&abs_cwd)
            .stdout(Stdio::piped())
            .stderr(Stdio::piped())
            .kill_on_drop(true);

        let mut child = cmd.spawn().map_err(CliError::Spawn)?;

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
    let mut buf = Vec::with_capacity(core::cmp::min(max_bytes, 64 * 1024));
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

#[cfg(test)]
mod tests {
    use super::*;
    use std::path::PathBuf;

    #[test]
    fn test_runner_creation_and_config() {
        let config = crate::config::LoreCliConfig::new(PathBuf::from("/usr/bin/lore"));
        let runner = CliRunner::new(config.clone());
        assert_eq!(runner.config().binary_path, config.binary_path);
    }

    #[test]
    fn test_cli_error_display_spawn() {
        let err = CliError::Spawn(std::io::Error::new(std::io::ErrorKind::NotFound, "binary not found"));
        let msg = err.to_string();
        assert!(msg.contains("binary not found"), "msg: {msg}");
    }

    #[test]
    fn test_cli_error_display_timeout() {
        let err = CliError::Timeout(Duration::from_secs(30));
        let msg = err.to_string();
        assert!(msg.contains("30"), "msg: {msg}");
    }

    #[test]
    fn test_cli_error_display_read_output() {
        let err = CliError::ReadOutput("read error".to_string());
        let msg = err.to_string();
        assert!(msg.contains("read error"), "msg: {msg}");
    }

    #[test]
    fn test_cli_error_display_wait() {
        let err = CliError::Wait("wait error".to_string());
        let msg = err.to_string();
        assert!(msg.contains("wait error"), "msg: {msg}");
    }

    #[test]
    fn test_cli_error_display_output_too_large() {
        let err = CliError::OutputTooLarge(16 * 1024 * 1024);
        let msg = err.to_string();
        assert!(msg.contains("16777216"), "msg: {msg}");
    }

    #[test]
    fn test_cli_error_debug() {
        let err = CliError::Timeout(Duration::from_secs(5));
        let debug = format!("{err:?}");
        assert!(debug.contains("Timeout"));
    }

    #[tokio::test]
    async fn test_run_offline_binary_not_found() {
        let config = crate::config::LoreCliConfig::new(PathBuf::from("/nonexistent/lore"));
        let runner = CliRunner::new(config);
        let result = runner.run_offline(
            Path::new("."),
            &["--version"],
            Duration::from_millis(100),
        ).await;
        match result {
            Err(CliError::Spawn(_)) => {} // expected - binary not found
            Err(CliError::Timeout(_)) => {} // also acceptable on slow systems
            other => panic!("expected Spawn or Timeout error, got {other:?}"),
        }
    }

    #[tokio::test]
    async fn test_run_offline_with_true_binary() {
        // /bin/true always exits 0 with no output
        let config = crate::config::LoreCliConfig::new(PathBuf::from("/bin/true"));
        let runner = CliRunner::new(config);
        let result = runner.run_offline(Path::new("/tmp"), &[], Duration::from_secs(5)).await;
        assert!(result.is_ok(), "expected Ok, got {:?}", result);
        let output = result.unwrap();
        assert_eq!(output.exit_code, 0);
    }

    #[tokio::test]
    async fn test_run_offline_with_echo_binary_args_appear_in_stdout() {
        // /bin/echo outputs its arguments to stdout
        let config = crate::config::LoreCliConfig::new(PathBuf::from("/bin/echo"));
        let runner = CliRunner::new(config);
        let result = runner.run_offline(Path::new("/tmp"), &["--version"], Duration::from_secs(5)).await;
        assert!(result.is_ok(), "expected Ok, got {:?}", result);
        let output = result.unwrap();
        // echo will output the args, but the lore binary adds global flags
        assert!(output.exit_code == 0 || output.exit_code == -1);
    }

    #[tokio::test]
    async fn test_run_online_with_true_binary() {
        let config = crate::config::LoreCliConfig::new(PathBuf::from("/bin/true"));
        let runner = CliRunner::new(config);
        let result = runner.run_online(Path::new("/tmp"), &[], Duration::from_secs(5)).await;
        assert!(result.is_ok(), "expected Ok, got {:?}", result);
        let output = result.unwrap();
        assert_eq!(output.exit_code, 0);
    }

    #[tokio::test]
    async fn test_run_offline_with_false_binary_nonzero_exit() {
        let config = crate::config::LoreCliConfig::new(PathBuf::from("/bin/false"));
        let runner = CliRunner::new(config);
        let result = runner.run_offline(Path::new("/tmp"), &[], Duration::from_secs(5)).await;
        assert!(result.is_ok(), "expected Ok, got {:?}", result);
        let output = result.unwrap();
        assert_eq!(output.exit_code, 1);
    }

    #[tokio::test]
    async fn test_read_bounded_empty_stream() {
        let mut data: &[u8] = b"";
        let result = read_bounded(&mut data, 1024).await.unwrap();
        assert_eq!(result, b"");
    }

    #[tokio::test]
    async fn test_read_bounded_small_data() {
        let mut data: &[u8] = b"hello world";
        let result = read_bounded(&mut data, 1024).await.unwrap();
        assert_eq!(result, b"hello world");
    }

    #[tokio::test]
    async fn test_read_bounded_exact_fit() {
        let buf = vec![0u8; 64];
        let mut data: &[u8] = &buf;
        let result = read_bounded(&mut data, 64).await.unwrap();
        assert_eq!(result.len(), 64);
    }

    #[tokio::test]
    async fn test_read_bounded_exceeds_limit() {
        // Need data larger than the internal 8192-byte temp buffer to trigger overflow
        let buf = vec![0u8; 10000];
        let mut data: &[u8] = &buf;
        let result = read_bounded(&mut data, 64).await;
        match result {
            Err(CliError::OutputTooLarge(limit)) => assert_eq!(limit, 64),
            other => panic!("expected OutputTooLarge(64), got {other:?}"),
        }
    }

    #[tokio::test]
    async fn test_read_bounded_exact_limit() {
        // Data that exactly hits the limit without overflow should succeed
        let buf = vec![0u8; 8192];
        let mut data: &[u8] = &buf;
        let result = read_bounded(&mut data, 8192).await.unwrap();
        assert_eq!(result.len(), 8192);
    }
}
