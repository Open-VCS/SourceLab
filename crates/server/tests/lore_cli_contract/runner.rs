#![allow(dead_code)] // Public API for adapter use; not all helpers exercised in every test
//! CLI runner and NDJSON parsing helpers.

use std::path::{Path, PathBuf};
use std::process::Command;
use tempfile::TempDir;

use super::types::*;

// ---------------------------------------------------------------------------
// Command result
// ---------------------------------------------------------------------------

/// Result of a single lore CLI invocation.
#[derive(Debug)]
pub struct LoreCommandResult {
    pub exit_code: i32,
    pub stdout: String,
    pub stderr: String,
    pub events: Vec<LoreEvent>,
}

impl LoreCommandResult {
    /// The first `complete` event — the command's own result.
    /// Some commands (commit, history) emit a second `complete` after
    /// a relay/auth attempt that may fail with "No auth endpoint".
    pub fn command_complete(&self) -> Option<CompleteData> {
        self.events
            .iter()
            .find(|e| e.tag_name == "complete")
            .and_then(|e| serde_json::from_value(e.data.clone()).ok())
    }

    /// The last `complete` event — includes post-command relay results.
    pub fn complete_event(&self) -> Option<CompleteData> {
        self.events
            .iter()
            .rev()
            .find(|e| e.tag_name == "complete")
            .and_then(|e| serde_json::from_value(e.data.clone()).ok())
    }

    /// Whether the command succeeded (exit 0 + first complete with status 0).
    pub fn is_success(&self) -> bool {
        self.exit_code == 0 && self.command_complete().is_some_and(|c| c.status == 0)
    }

    /// All events with the given tag name.
    pub fn events_with_tag(&self, tag: &str) -> Vec<&LoreEvent> {
        self.events.iter().filter(|e| e.tag_name == tag).collect()
    }

    /// First event with the given tag name, deserialized.
    pub fn event_as<T: serde::de::DeserializeOwned>(&self, tag: &str) -> Option<T> {
        self.events
            .iter()
            .find(|e| e.tag_name == tag)
            .and_then(|e| serde_json::from_value(e.data.clone()).ok())
    }

    /// All `log` events.
    pub fn log_events(&self) -> Vec<LogEventData> {
        self.events
            .iter()
            .filter(|e| e.tag_name == "log")
            .filter_map(|e| serde_json::from_value(e.data.clone()).ok())
            .collect()
    }

    /// Error-level log messages.
    pub fn error_logs(&self) -> Vec<String> {
        self.log_events()
            .into_iter()
            .filter(|l| l.level == "error")
            .map(|l| l.message)
            .collect()
    }
}

// ---------------------------------------------------------------------------
// CLI runner
// ---------------------------------------------------------------------------

/// Runs lore CLI commands against a disposable repository.
pub struct LoreCliRunner {
    pub binary: PathBuf,
}

impl LoreCliRunner {
    /// Locate the binary relative to the crate manifest.
    pub fn discover() -> Self {
        let manifest_dir = PathBuf::from(env!("CARGO_MANIFEST_DIR"));
        let binary = manifest_dir
            .join("../../ThirdParty/lore/lore")
            .canonicalize()
            .expect("lore binary must exist at ThirdParty/lore/lore");
        Self { binary }
    }

    /// Invoke the lore binary with `--json` and the given repository path.
    ///
    /// Args should NOT include `--json`, `--repository`, `--offline`,
    /// `--non-interactive`, or `--no-pager` — those are added automatically.
    pub fn run(&self, repo_path: &Path, args: &[&str]) -> LoreCommandResult {
        let output = Command::new(&self.binary)
            .arg("--json")
            .arg("--repository")
            .arg(repo_path)
            .arg("--offline")
            .arg("--non-interactive")
            .arg("--no-pager")
            .args(args)
            .current_dir(repo_path)
            .output()
            .expect("Failed to execute lore binary — is it executable?");

        let stdout = String::from_utf8_lossy(&output.stdout).to_string();
        let stderr = String::from_utf8_lossy(&output.stderr).to_string();
        let events: Vec<LoreEvent> = stdout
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

    /// Create a disposable Lore repository and return (result, temp_dir, repo_path).
    pub fn create_disposable(&self) -> (LoreCommandResult, TempDir, PathBuf) {
        let tmp = TempDir::new().expect("Failed to create temp dir");
        let repo_path = tmp.path().to_path_buf();
        let result = self.run(
            &repo_path,
            &["repository", "create", "lore://localhost/test-repo"],
        );
        assert!(
            result.is_success(),
            "Failed to create disposable repository: {:?}",
            result.events
        );
        (result, tmp, repo_path)
    }

    /// Stage a file (using --scan) and commit it, returning the commit result.
    pub fn stage_and_commit(
        &self,
        repo_path: &Path,
        file_name: &str,
        content: &str,
        message: &str,
    ) -> LoreCommandResult {
        let file_path = repo_path.join(file_name);
        std::fs::write(&file_path, content).expect("Failed to write test file");

        let stage_result = self.run(repo_path, &["stage", "--scan", "."]);
        assert!(
            stage_result.is_success(),
            "Failed to stage: {:?}",
            stage_result.events
        );

        self.run(repo_path, &["commit", message])
    }
}

// ---------------------------------------------------------------------------
// NDJSON helpers
// ---------------------------------------------------------------------------

/// Parse NDJSON lines into events, skipping empty lines and non-JSON.
pub fn parse_ndjson(input: &str) -> Vec<LoreEvent> {
    input
        .lines()
        .filter(|l| !l.trim().is_empty())
        .filter_map(|line| serde_json::from_str(line).ok())
        .collect()
}

/// Extract the last `complete` event from a slice of events.
pub fn find_complete(events: &[LoreEvent]) -> Option<CompleteData> {
    events
        .iter()
        .rev()
        .find(|e| e.tag_name == "complete")
        .and_then(|e| serde_json::from_value(e.data.clone()).ok())
}
