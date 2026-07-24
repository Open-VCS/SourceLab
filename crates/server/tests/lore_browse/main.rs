//! Todo 3: Managed Lore fixture — real-binary integration test.
//!
//! Starts the supplied `loreserver` through existing SourceLab supervision
//! with isolated temp data and free ports, creates/migrates a file-backed
//! SQLite DB, provisions a repository through `LoreProvisioningService`,
//! writes fixture files, and exercises stage, commit (local), and push
//! (remote) via the Lore CLI. Verifies dump and history for `README.md`,
//! `docs/hello.txt`, `image.bin`.
//!
//! Produces `.omo/evidence/task-3-sourcelab-dogfooding-mvp-fixture/` with
//! logs, events, paths (redacted), PIDs/ports, and cleanup receipt.

mod adversarial;
mod browse;
mod fixture;

use std::path::{Path, PathBuf};
use std::process::Command;

// ---------------------------------------------------------------------------
// Evidence helpers
// ---------------------------------------------------------------------------

fn evidence_dir() -> PathBuf {
    let manifest = PathBuf::from(env!("CARGO_MANIFEST_DIR"));
    manifest.join("../../.omo/evidence/task-3-sourcelab-dogfooding-mvp")
}

pub(crate) fn write_evidence(name: &str, content: &str) {
    let dir = evidence_dir();
    let _ = std::fs::create_dir_all(&dir);
    let path = dir.join(name);
    let _ = std::fs::write(&path, content);
}

pub(crate) fn ev(name: &str, val: serde_json::Value) {
    write_evidence(name, &val.to_string());
}

// ---------------------------------------------------------------------------
// Binary preflight
// ---------------------------------------------------------------------------

fn resolve_loreserver_binary() -> PathBuf {
    if let Ok(path) = std::env::var("SOURCELAB_LORE_SERVER_BINARY") {
        PathBuf::from(path)
    } else {
        let manifest = PathBuf::from(env!("CARGO_MANIFEST_DIR"));
        manifest.join("../../ThirdParty/lore/loreserver")
    }
}

fn resolve_lore_cli_binary() -> PathBuf {
    if let Ok(path) = std::env::var("SOURCELAB_LORE_CLI_BINARY") {
        PathBuf::from(path)
    } else {
        let manifest = PathBuf::from(env!("CARGO_MANIFEST_DIR"));
        manifest.join("../../ThirdParty/lore/lore")
    }
}

pub(crate) fn preflight_binaries() -> (PathBuf, PathBuf) {
    let server = resolve_loreserver_binary();
    let cli = resolve_lore_cli_binary();

    assert!(
        server.exists(),
        "loreserver not found at {}",
        server.display()
    );
    assert!(cli.exists(), "lore CLI not found at {}", cli.display());

    #[cfg(unix)]
    {
        use std::os::unix::fs::PermissionsExt;
        let s_meta = std::fs::metadata(&server).expect("metadata loreserver");
        assert_ne!(
            s_meta.permissions().mode() & 0o111,
            0,
            "loreserver not executable"
        );
        let c_meta = std::fs::metadata(&cli).expect("metadata lore");
        assert_ne!(
            c_meta.permissions().mode() & 0o111,
            0,
            "lore CLI not executable"
        );
    }

    (server, cli)
}

// ---------------------------------------------------------------------------
// Lore CLI command result — adapter contract: FIRST complete event
// ---------------------------------------------------------------------------

#[derive(Debug)]
pub(crate) struct LoreCommandResult {
    pub exit_code: i32,
    #[allow(dead_code)] // retained for debug evidence
    pub stdout: String,
    pub stderr: String,
    pub events: Vec<serde_json::Value>,
}

impl LoreCommandResult {
    /// Status of the FIRST `complete` event — the command's own result.
    ///
    /// Some commands (commit, push) emit a second `complete` after a
    /// relay/auth attempt that may fail. The first reflects the actual
    /// command outcome, matching the adapter's `command_complete()` contract.
    pub fn command_complete_status(&self) -> Option<i64> {
        self.events
            .iter()
            .find(|e| e["tagName"] == "complete")
            .and_then(|e| e["data"]["status"].as_i64())
    }

    /// Success = exit 0 AND first complete event has status 0.
    pub fn is_success(&self) -> bool {
        self.exit_code == 0 && self.command_complete_status().is_some_and(|s| s == 0)
    }

    /// First event with the given tag name, deserialized.
    pub fn event_as<T: serde::de::DeserializeOwned>(&self, tag: &str) -> Option<T> {
        self.events
            .iter()
            .find(|e| e["tagName"] == tag)
            .and_then(|e| serde_json::from_value(e["data"].clone()).ok())
    }
}

// ---------------------------------------------------------------------------
// Lore CLI runners
// ---------------------------------------------------------------------------

fn run_lore_cli_inner(
    cli_binary: &Path,
    repo_path: &Path,
    args: &[&str],
    offline: bool,
) -> LoreCommandResult {
    let mut cmd = Command::new(cli_binary);
    cmd.arg("--json").arg("--repository").arg(repo_path);
    if offline {
        cmd.arg("--offline");
    }
    cmd.arg("--non-interactive")
        .arg("--no-pager")
        .args(args)
        .current_dir(repo_path);

    let output = cmd.output().expect("Failed to execute lore binary");

    let stdout = String::from_utf8_lossy(&output.stdout).to_string();
    let stderr = String::from_utf8_lossy(&output.stderr).to_string();
    let events: Vec<serde_json::Value> = stdout
        .lines()
        .filter(|l| !l.trim().is_empty())
        .filter_map(|line| serde_json::from_str(line).ok())
        .collect();

    LoreCommandResult {
        exit_code: output.status.code().unwrap_or(-1),
        stdout,
        stderr,
        events,
    }
}

/// Lore CLI in offline mode — for local read-only operations (dump, history).
pub(crate) fn run_lore_cli_offline(
    cli_binary: &Path,
    repo_path: &Path,
    args: &[&str],
) -> LoreCommandResult {
    run_lore_cli_inner(cli_binary, repo_path, args, true)
}

/// Lore CLI in online mode — for push (must reach the managed loreserver).
pub(crate) fn run_lore_cli_online(
    cli_binary: &Path,
    repo_path: &Path,
    args: &[&str],
) -> LoreCommandResult {
    run_lore_cli_inner(cli_binary, repo_path, args, false)
}

// ---------------------------------------------------------------------------
// Free port discovery
// ---------------------------------------------------------------------------

pub(crate) fn free_port() -> u16 {
    let listener = std::net::TcpListener::bind("127.0.0.1:0").expect("bind to :0 for free port");
    listener.local_addr().unwrap().port()
}
