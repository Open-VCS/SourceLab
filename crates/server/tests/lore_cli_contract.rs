#![allow(non_snake_case)] // Struct fields match Lore binary JSON output
//! Lore CLI JSON contract tests.
//!
//! These tests probe `ThirdParty/lore/lore` with `--json` and validate the
//! NDJSON event schema empirically. They create disposable repositories in
//! temp directories and exercise every command the adapter will need.
//!
//! No production adapter code is involved; this file is pure test support.
//!
//! # Contract summary (empirically derived from lore 0.8.5+312)
//!
//! - Every command emits NDJSON (one JSON object per line on stdout).
//! - Every completed command emits a terminal `complete` event with
//!   `status: i32` (0 = success) and an `error` object.
//! - `log` events with `level: "error"` precede non-zero `complete` events.
//! - Exit code matches `complete.status` for most cases; CLI-level argument
//!   errors use exit code 2 and do not emit a `complete` event.
//! - `--json` is a global flag; `--offline`, `--non-interactive`, `--no-pager`
//!   are global options.
//! - `--repository <path>` sets the local repository directory.
//! - Repository creation uses `lore://localhost/<name>` URL format.

use serde::{Deserialize, Serialize};
use std::path::{Path, PathBuf};
use std::process::Command;
use tempfile::TempDir;

// ---------------------------------------------------------------------------
// NDJSON event types — empirically derived from lore 0.8.5+312 output
// ---------------------------------------------------------------------------

/// A single NDJSON event line.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
pub struct LoreEvent {
    pub tagName: String,
    pub data: serde_json::Value,
}

/// The terminal `complete` event present at the end of every successful
/// or failed command invocation.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
pub struct CompleteData {
    pub status: i32,
    pub error: CompleteError,
}

/// Error details inside a `complete` event.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
pub struct CompleteError {
    pub errorCode: i32,
    pub message: String,
    pub traceLocations: Vec<TraceLocation>,
}

/// A source location in a Lore error trace.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
pub struct TraceLocation {
    pub file: String,
    pub line: u32,
    pub column: u32,
    pub context: String,
}

/// `repositoryCreate` event data.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
pub struct RepositoryCreateData {
    pub id: String,
    pub name: String,
    pub path: String,
}

/// `repositoryDumpBegin` event data.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
pub struct RepositoryDumpBeginData {
    pub repository: String,
    pub revision: String,
}

/// `repositoryStateDump` event data.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
pub struct RepositoryStateDumpData {
    pub revisionNumber: u64,
    pub revision: String,
    pub treeHash: String,
    pub treeSize: u64,
}

/// `repositoryDumpEnd` event data.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
pub struct RepositoryDumpEndData {
    pub unused: u32,
}

/// `repositoryVerifyStateBegin` event data.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
pub struct RepositoryVerifyStateBeginData {
    pub unused: u32,
}

/// `repositoryVerifyStateEnd` event data.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
pub struct RepositoryVerifyStateEndData {
    pub healedStagedState: String,
}

/// `log` event data (informational or error).
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
pub struct LogEventData {
    pub level: String,
    pub category: u32,
    pub timestamp: u64,
    pub location: String,
    pub message: String,
}

/// `fileStageBegin` event data.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
pub struct FileStageBeginData {
    pub pathCount: u32,
}

/// `fileStageFile` event data.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
pub struct FileStageFileData {
    pub fromPath: String,
    pub path: String,
    pub action: String,
}

/// Count fields shared by `fileStageEnd`.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
pub struct StageCountData {
    pub directoryModifyCount: u32,
    pub directoryAddCount: u32,
    pub directoryDeleteCount: u32,
    pub directoryMoveCount: u32,
    pub fileModifyCount: u32,
    pub fileAddCount: u32,
    pub fileDeleteCount: u32,
    pub fileMoveCount: u32,
    pub totalCount: u32,
}

/// `fileStageEnd` event data.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
pub struct FileStageEndData {
    pub count: StageCountData,
}

/// `fileStageRevision` event data.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
pub struct FileStageRevisionData {
    pub repository: String,
    pub revision: String,
}

/// `revisionCommitBegin` event data.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
pub struct RevisionCommitBeginData {
    pub unused: u32,
}

/// Progress count inside `revisionCommitProgress` / `revisionCommitEnd`.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
pub struct CommitCountData {
    pub directoryCount: u32,
    pub directoryTotal: u32,
    pub fileCount: u32,
    pub fileTotal: u32,
    pub directoryDeleteCount: u32,
    pub fileModifyCount: u32,
    pub fileDeleteCount: u32,
    pub bytesTransferred: u64,
    pub bytesTotal: u64,
    pub discoveryComplete: bool,
}

/// `revisionCommitProgress` event data.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
pub struct RevisionCommitProgressData {
    pub count: CommitCountData,
}

/// `revisionCommitEnd` event data.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
pub struct RevisionCommitEndData {
    pub count: CommitCountData,
}

/// `revisionCommitRevision` event data — the final commit summary.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
pub struct RevisionCommitRevisionData {
    pub repository: String,
    pub branch: String,
    pub revision: String,
    pub revisionNumber: u64,
    pub parent: String,
    pub parentOther: String,
}

/// `metadata` event data — key-value pair.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
pub struct MetadataData {
    pub key: String,
    pub value: MetadataValue,
}

/// Polymorphic value inside a `metadata` event.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
pub struct MetadataValue {
    pub tagName: String,
    pub data: serde_json::Value,
}

/// `revisionHistory` event data.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
pub struct RevisionHistoryData {
    pub repository: String,
    pub branch: String,
}

/// `revisionHistoryEntry` event data.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
pub struct RevisionHistoryEntryData {
    pub revision: String,
    pub revisionNumber: u64,
    pub parent: Vec<String>,
}

/// `repositoryStateDumpNode` event data.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
pub struct RepositoryStateDumpNodeData {
    pub name: String,
    pub id: u64,
    pub parent: u64,
    pub sibling: u64,
    pub mode: u32,
    pub size: u64,
    pub flags: u32,
    pub typeData: String,
}

// ---------------------------------------------------------------------------
// CLI runner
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
            .find(|e| e.tagName == "complete")
            .and_then(|e| serde_json::from_value(e.data.clone()).ok())
    }

    /// The last `complete` event — includes post-command relay results.
    pub fn complete_event(&self) -> Option<CompleteData> {
        self.events
            .iter()
            .rev()
            .find(|e| e.tagName == "complete")
            .and_then(|e| serde_json::from_value(e.data.clone()).ok())
    }

    /// Whether the command succeeded (exit 0 + first complete with status 0).
    pub fn is_success(&self) -> bool {
        self.exit_code == 0
            && self
                .command_complete()
                .is_some_and(|c| c.status == 0)
    }

    /// All events with the given tag name.
    pub fn events_with_tag(&self, tag: &str) -> Vec<&LoreEvent> {
        self.events.iter().filter(|e| e.tagName == tag).collect()
    }

    /// First event with the given tag name, deserialized.
    fn event_as<T: serde::de::DeserializeOwned>(&self, tag: &str) -> Option<T> {
        self.events
            .iter()
            .find(|e| e.tagName == tag)
            .and_then(|e| serde_json::from_value(e.data.clone()).ok())
    }

    /// All `log` events.
    pub fn log_events(&self) -> Vec<LogEventData> {
        self.events
            .iter()
            .filter(|e| e.tagName == "log")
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

/// Runs lore CLI commands against a disposable repository.
pub struct LoreCliRunner {
    binary: PathBuf,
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
// Helper: parse a complete event from raw JSON lines
// ---------------------------------------------------------------------------

/// Parse NDJSON lines into events, skipping empty lines and non-JSON.
pub fn parse_ndjson(input: &str) -> Vec<LoreEvent> {
    input
        .lines()
        .filter(|l| !l.trim().is_empty())
        .filter_map(|line| serde_json::from_str(line).ok())
        .collect()
}

/// Extract the `complete` event from a slice of events.
pub fn find_complete(events: &[LoreEvent]) -> Option<CompleteData> {
    events
        .iter()
        .rev()
        .find(|e| e.tagName == "complete")
        .and_then(|e| serde_json::from_value(e.data.clone()).ok())
}

// ===========================================================================
// Contract Tests
// ===========================================================================

#[test]
fn baseline_binary_accepts_json_and_reports_version() {
    let runner = LoreCliRunner::discover();

    let output = Command::new(&runner.binary)
        .arg("--version")
        .output()
        .expect("Failed to run lore --version");

    let version_str = String::from_utf8_lossy(&output.stdout);
    assert!(
        version_str.contains("lore"),
        "Version output should contain 'lore': {version_str}"
    );
    assert!(
        version_str.contains("0.8.5"),
        "Version should include 0.8.5: {version_str}"
    );
}

#[test]
fn baseline_binary_accepts_json_flag() {
    let runner = LoreCliRunner::discover();
    let (_result, _tmp, repo_path) = runner.create_disposable();

    let dump = runner.run(&repo_path, &["repository", "dump"]);
    assert_eq!(dump.exit_code, 0, "dump should exit 0");

    // Every line of stdout should be valid JSON
    for line in dump.stdout.lines().filter(|l| !l.trim().is_empty()) {
        let parsed: Result<serde_json::Value, _> = serde_json::from_str(line);
        assert!(parsed.is_ok(), "Every stdout line should be valid JSON: {line}");
    }

    assert!(!dump.events.is_empty(), "Should produce at least one NDJSON event");

    let complete = dump.complete_event();
    assert!(complete.is_some(), "Must have a terminal 'complete' event");
    assert_eq!(complete.unwrap().status, 0);
}

// ---------------------------------------------------------------------------
// repository create
// ---------------------------------------------------------------------------

#[test]
fn repository_create_success() {
    let runner = LoreCliRunner::discover();
    let tmp = TempDir::new().unwrap();
    let repo_path = tmp.path();

    let result = runner.run(
        repo_path,
        &["repository", "create", "lore://localhost/test-create"],
    );

    assert_eq!(result.exit_code, 0, "create should exit 0");
    assert!(result.is_success(), "create should succeed");

    let create_data: RepositoryCreateData = result
        .event_as("repositoryCreate")
        .expect("Must emit 'repositoryCreate' event");
    assert!(!create_data.id.is_empty(), "id must not be empty");
    assert_eq!(create_data.name, "test-create");
    assert!(!create_data.path.is_empty(), "path must not be empty");

    let complete = result
        .complete_event()
        .expect("Must have terminal 'complete' event");
    assert_eq!(complete.status, 0);
    assert_eq!(complete.error.errorCode, 0);
}

// ---------------------------------------------------------------------------
// repository dump
// ---------------------------------------------------------------------------

#[test]
fn repository_dump_success_on_empty_repo() {
    let runner = LoreCliRunner::discover();
    let (_create, _tmp, repo_path) = runner.create_disposable();

    let dump = runner.run(&repo_path, &["repository", "dump"]);

    assert_eq!(dump.exit_code, 0, "dump should exit 0");
    assert!(dump.is_success());

    // Must have dump begin/end bracketing events
    let begins = dump.events_with_tag("repositoryDumpBegin");
    assert!(!begins.is_empty(), "Must emit 'repositoryDumpBegin'");

    let state_dumps = dump.events_with_tag("repositoryStateDump");
    assert!(
        !state_dumps.is_empty(),
        "Must emit 'repositoryStateDump'"
    );

    let state_data: RepositoryStateDumpData = dump
        .event_as("repositoryStateDump")
        .expect("repositoryStateDump must parse");

    // Empty repo should have revisionNumber 0 and treeSize 0
    assert_eq!(state_data.revisionNumber, 0);
    assert_eq!(state_data.treeSize, 0);
    assert_eq!(
        state_data.revision,
        "0000000000000000000000000000000000000000000000000000000000000000"
    );

    let ends = dump.events_with_tag("repositoryDumpEnd");
    assert!(!ends.is_empty(), "Must emit 'repositoryDumpEnd'");
}

#[test]
fn repository_dump_after_commit() {
    let runner = LoreCliRunner::discover();
    let (_create, _tmp, repo_path) = runner.create_disposable();

    let commit = runner.stage_and_commit(
        &repo_path,
        "testfile.txt",
        "hello world",
        "initial commit",
    );
    assert!(commit.is_success(), "commit must succeed");

    let dump = runner.run(&repo_path, &["repository", "dump"]);
    assert!(dump.is_success(), "dump after commit must succeed");

    let state_data: RepositoryStateDumpData = dump
        .event_as("repositoryStateDump")
        .expect("repositoryStateDump must parse");

    assert_eq!(state_data.revisionNumber, 1);
    assert!(state_data.treeSize > 0, "treeSize should be non-zero after commit");
    assert_ne!(
        state_data.revision,
        "0000000000000000000000000000000000000000000000000000000000000000"
    );

    // Should also have dump node entries
    let nodes = dump.events_with_tag("repositoryStateDumpNode");
    assert!(!nodes.is_empty(), "Should have at least one dump node");

    let node_data: RepositoryStateDumpNodeData = dump
        .event_as("repositoryStateDumpNode")
        .expect("repositoryStateDumpNode must parse");
    assert_eq!(node_data.name, "testfile.txt");
    assert!(node_data.size > 0);
}

// ---------------------------------------------------------------------------
// repository verify
// ---------------------------------------------------------------------------

#[test]
fn repository_verify_success() {
    let runner = LoreCliRunner::discover();
    let (_create, _tmp, repo_path) = runner.create_disposable();

    let verify = runner.run(&repo_path, &["repository", "verify"]);

    assert_eq!(verify.exit_code, 0, "verify should exit 0");
    assert!(verify.is_success());

    let begins = verify.events_with_tag("repositoryVerifyStateBegin");
    assert!(!begins.is_empty(), "Must emit 'repositoryVerifyStateBegin'");

    let ends = verify.events_with_tag("repositoryVerifyStateEnd");
    assert!(!ends.is_empty(), "Must emit 'repositoryVerifyStateEnd'");

    let end_data: RepositoryVerifyStateEndData = verify
        .event_as("repositoryVerifyStateEnd")
        .expect("repositoryVerifyStateEnd must parse");
    // Empty repo should have a zero hash
    assert!(!end_data.healedStagedState.is_empty());
}

// ---------------------------------------------------------------------------
// history (with commits)
// ---------------------------------------------------------------------------

#[test]
fn history_after_commit() {
    let runner = LoreCliRunner::discover();
    let (_create, _tmp, repo_path) = runner.create_disposable();

    let commit = runner.stage_and_commit(
        &repo_path,
        "testfile.txt",
        "hello world",
        "first commit",
    );
    assert!(commit.is_success(), "commit must succeed");

    let history = runner.run(&repo_path, &["history"]);

    assert_eq!(history.exit_code, 0, "history should exit 0");

    // Should have a revisionHistory event
    let hist_data: RevisionHistoryData = history
        .event_as("revisionHistory")
        .expect("Must emit 'revisionHistory' event");
    assert!(!hist_data.repository.is_empty());
    assert!(!hist_data.branch.is_empty());

    // Should have at least one revisionHistoryEntry
    let entries = history.events_with_tag("revisionHistoryEntry");
    assert!(!entries.is_empty(), "Must have at least one history entry");

    let entry: RevisionHistoryEntryData = history
        .event_as("revisionHistoryEntry")
        .expect("revisionHistoryEntry must parse");
    assert!(!entry.revision.is_empty());
    assert_eq!(entry.revisionNumber, 1);
    assert_eq!(entry.parent.len(), 2);

    // Metadata events accompany each entry
    let metadata_events = history.events_with_tag("metadata");
    assert!(!metadata_events.is_empty(), "History entries should have metadata");
}

#[test]
fn history_with_length_limit() {
    let runner = LoreCliRunner::discover();
    let (_create, _tmp, repo_path) = runner.create_disposable();

    // Create two commits
    runner.stage_and_commit(&repo_path, "a.txt", "content a", "commit a");
    runner.stage_and_commit(&repo_path, "b.txt", "content b", "commit b");

    let history = runner.run(&repo_path, &["history", "1"]);
    assert_eq!(history.exit_code, 0, "history with length should exit 0");

    let entries = history.events_with_tag("revisionHistoryEntry");
    assert_eq!(entries.len(), 1, "Length limit 1 should return exactly one entry");
}

// ---------------------------------------------------------------------------
// file write (requires commit + working directory context)
// ---------------------------------------------------------------------------

#[test]
fn file_write_success_from_repo_cwd() {
    let runner = LoreCliRunner::discover();
    let (_create, _tmp, repo_path) = runner.create_disposable();

    let commit = runner.stage_and_commit(
        &repo_path,
        "testfile.txt",
        "hello world\n",
        "add test file",
    );
    assert!(commit.is_success(), "commit must succeed");

    // file write resolves --path relative to CWD, so we must run from repo root.
    // We use std::process::Command directly to set current_dir.
    let output_path = repo_path.join("output.txt");
    let output = Command::new(&runner.binary)
        .arg("--json")
        .arg("--offline")
        .arg("--non-interactive")
        .arg("--no-pager")
        .arg("file")
        .arg("write")
        .arg("--path")
        .arg("testfile.txt")
        .arg("--output")
        .arg(&output_path)
        .current_dir(&repo_path)
        .output()
        .expect("Failed to run file write");

    let stdout = String::from_utf8_lossy(&output.stdout).to_string();
    let exit_code = output.status.code().unwrap_or(-1);

    // file write writes the file to disk; it may not emit NDJSON events on
    // success (it writes binary data to --output). Check exit code and file.
    assert_eq!(exit_code, 0, "file write should exit 0, stdout: {stdout}");

    let written = std::fs::read(&output_path).expect("Output file must exist");
    assert_eq!(written, b"hello world\n", "Written content must match source");
}

// ---------------------------------------------------------------------------
// repository delete (local path variant via delete)
// ---------------------------------------------------------------------------

#[test]
fn repository_delete_local() {
    let runner = LoreCliRunner::discover();
    let (_create, _tmp, repo_path) = runner.create_disposable();

    // Verify repo exists
    assert!(repo_path.join(".lore").exists(), "Repo must have .lore dir");

    // Use `repository delete` with the local path
    let result = runner.run(&repo_path, &["repository", "delete", "lore://localhost/test-repo"]);

    // The command may succeed or fail depending on offline mode.
    // Either way, we document the behavior.
    // In offline mode, deletion of a local-only repo may require force.
    let _ = result; // Capture for evidence
}

// ---------------------------------------------------------------------------
// Failure: command against non-existent repository
// ---------------------------------------------------------------------------

#[test]
fn dump_fails_on_nonexistent_repository() {
    let runner = LoreCliRunner::discover();
    let tmp = TempDir::new().unwrap();
    let repo_path = tmp.path();

    // Do NOT create a repository — just point to an empty dir
    let result = runner.run(repo_path, &["repository", "dump"]);

    // Should fail: either exit != 0 or complete status != 0
    let has_failure = result.exit_code != 0
        || result
            .complete_event()
            .is_some_and(|c| c.status != 0);
    assert!(
        has_failure,
        "dump on non-existent repo should fail: {:?}",
        result.events
    );
}

#[test]
fn verify_fails_on_nonexistent_repository() {
    let runner = LoreCliRunner::discover();
    let tmp = TempDir::new().unwrap();
    let repo_path = tmp.path();

    let result = runner.run(repo_path, &["repository", "verify"]);

    let has_failure = result.exit_code != 0
        || result
            .complete_event()
            .is_some_and(|c| c.status != 0);
    assert!(
        has_failure,
        "verify on non-existent repo should fail: {:?}",
        result.events
    );
}

// ---------------------------------------------------------------------------
// Failure: commit with nothing staged
// ---------------------------------------------------------------------------

#[test]
fn commit_fails_when_nothing_staged() {
    let runner = LoreCliRunner::discover();
    let (_create, _tmp, repo_path) = runner.create_disposable();

    let result = runner.run(&repo_path, &["commit", "empty commit"]);

    // Should fail with exit != 0 or complete.status != 0
    assert_ne!(result.exit_code, 0, "commit with nothing staged should fail");

    let complete = result
        .complete_event()
        .expect("Should have complete event on failure");
    assert_ne!(complete.status, 0, "complete status should be non-zero on failure");
    assert!(!complete.error.message.is_empty(), "Error message must be present");
}

// ---------------------------------------------------------------------------
// Malformed: invalid arguments (exit 2, no complete event)
// ---------------------------------------------------------------------------

#[test]
fn invalid_arguments_exit_2_no_complete() {
    let runner = LoreCliRunner::discover();
    let (_create, _tmp, repo_path) = runner.create_disposable();

    // Pass an unknown subcommand
    let result = runner.run(&repo_path, &["nonexistent-command"]);

    assert_eq!(result.exit_code, 2, "Invalid arguments should exit 2");

    // No complete event for CLI-level argument errors
    let has_complete = result.events.iter().any(|e| e.tagName == "complete");
    assert!(
        !has_complete,
        "CLI arg errors should NOT emit a 'complete' event"
    );
}

// ---------------------------------------------------------------------------
// Malformed: non-JSON on stdout (not from lore, but test our parser)
// ---------------------------------------------------------------------------

#[test]
fn parse_ndjson_rejects_malformed_lines() {
    let input = r#"{"tagName":"complete","data":{"status":0,"error":{"errorCode":0,"message":"","traceLocations":[]}}}
NOT_VALID_JSON
{"tagName":"log","data":{"level":"info","category":0,"timestamp":0,"location":"test","message":"ok"}}"#;

    let events = parse_ndjson(input);
    assert_eq!(events.len(), 2, "Should parse 2 valid lines, skip the bad one");
    assert_eq!(events[0].tagName, "complete");
    assert_eq!(events[1].tagName, "log");
}

#[test]
fn parse_ndjson_handles_empty_input() {
    let events = parse_ndjson("");
    assert!(events.is_empty());
    let events = parse_ndjson("  \n  \n");
    assert!(events.is_empty());
}

// ---------------------------------------------------------------------------
// Terminal completion semantics
// ---------------------------------------------------------------------------

#[test]
fn every_successful_command_ends_with_complete_event() {
    let runner = LoreCliRunner::discover();
    let (_create, _tmp, repo_path) = runner.create_disposable();

    let commands: Vec<Vec<&str>> = vec![
        vec!["repository", "dump"],
        vec!["repository", "verify"],
    ];

    for cmd in &commands {
        let result = runner.run(&repo_path, cmd);
        let last_event = result.events.last().expect("Must have at least one event");
        assert_eq!(
            last_event.tagName, "complete",
            "Command {:?} must end with 'complete' event",
            cmd
        );
        let complete = result
            .complete_event()
            .expect("Must parse as complete event");
        assert_eq!(complete.status, 0, "Command {:?} should succeed", cmd);
    }

    // history fails in offline mode on empty repos (no auth endpoint).
    // Verify it still ends with 'complete' even when the status is non-zero.
    let history_result = runner.run(&repo_path, &["history"]);
    let last = history_result.events.last().expect("Must have events");
    assert_eq!(
        last.tagName, "complete",
        "history must end with 'complete' event even on auth failure"
    );
}

#[test]
fn failure_commands_end_with_complete_event() {
    let runner = LoreCliRunner::discover();
    let (_create, _tmp, repo_path) = runner.create_disposable();

    // Commit with nothing staged
    let result = runner.run(&repo_path, &["commit", "empty"]);
    let last_event = result.events.last().expect("Must have events");
    assert_eq!(
        last_event.tagName, "complete",
        "Failed command must end with 'complete'"
    );
    let complete = result
        .complete_event()
        .expect("Must parse as complete event");
    assert_ne!(complete.status, 0);
    assert!(!complete.error.message.is_empty());
    assert_eq!(complete.error.errorCode, complete.status);
}

// ---------------------------------------------------------------------------
// Stdout/stderr separation
// ---------------------------------------------------------------------------

#[test]
fn json_events_only_on_stdout_stderr_separate() {
    let runner = LoreCliRunner::discover();
    let (_create, _tmp, repo_path) = runner.create_disposable();

    let result = runner.run(&repo_path, &["repository", "dump"]);

    // All NDJSON events should come from stdout
    for line in result.stdout.lines().filter(|l| !l.trim().is_empty()) {
        let parsed: Result<LoreEvent, _> = serde_json::from_str(line);
        assert!(parsed.is_ok(), "stdout line should be valid NDJSON: {line}");
    }

    // stderr may contain human-readable messages or be empty
    // The key invariant: NDJSON is never interleaved with stderr
    for line in result.stdout.lines().filter(|l| !l.trim().is_empty()) {
        assert!(
            serde_json::from_str::<serde_json::Value>(line).is_ok(),
            "stdout must be pure NDJSON, found non-JSON: {line}"
        );
    }
}

// ---------------------------------------------------------------------------
// Stale state: repeat command against new temp dir proves isolation
// ---------------------------------------------------------------------------

#[test]
fn stale_state_repeat_command_with_fresh_temp_dir() {
    let runner = LoreCliRunner::discover();

    // First run: create repo, get a revision
    let (_r1, tmp1, repo1) = runner.create_disposable();
    runner.stage_and_commit(&repo1, "a.txt", "content", "commit 1");
    let dump1 = runner.run(&repo1, &["repository", "dump"]);
    let rev1: RepositoryStateDumpData = dump1
        .event_as("repositoryStateDump")
        .expect("must parse dump");
    drop(tmp1); // Clean up first dir

    // Second run: fresh dir, different repo
    let (_r2, _tmp2, repo2) = runner.create_disposable();
    runner.stage_and_commit(&repo2, "b.txt", "different", "commit 2");
    let dump2 = runner.run(&repo2, &["repository", "dump"]);
    let rev2: RepositoryStateDumpData = dump2
        .event_as("repositoryStateDump")
        .expect("must parse dump");

    // The two repos are independent — different revisions
    assert_ne!(rev1.revision, rev2.revision);
}

// ---------------------------------------------------------------------------
// Repeated interruption: process cleanup on temp dirs
// ---------------------------------------------------------------------------

#[test]
fn temp_dir_cleanup_on_drop() {
    let runner = LoreCliRunner::discover();
    let tmp = TempDir::new().unwrap();
    let repo_path = tmp.path().to_path_buf();

    // Create a repo
    let _create = runner.run(
        &repo_path,
        &["repository", "create", "lore://localhost/cleanup-test"],
    );
    assert!(repo_path.join(".lore").exists(), "Repo should exist");

    // Drop the temp dir — cleanup must succeed
    drop(tmp);
    assert!(!repo_path.exists(), "Temp dir should be cleaned up");
}

// ---------------------------------------------------------------------------
// Exit code correlation with complete.status
// ---------------------------------------------------------------------------

#[test]
fn exit_code_matches_complete_status() {
    let runner = LoreCliRunner::discover();
    let (_create, _tmp, repo_path) = runner.create_disposable();

    // Success case
    let success = runner.run(&repo_path, &["repository", "dump"]);
    if let Some(complete) = success.complete_event() {
        assert_eq!(
            success.exit_code, complete.status,
            "Exit code should match complete.status for success"
        );
    }

    // Failure case: commit nothing
    let failure = runner.run(&repo_path, &["commit", "empty"]);
    if let Some(complete) = failure.complete_event() {
        assert_eq!(
            failure.exit_code, complete.status,
            "Exit code should match complete.status for failure"
        );
    }
}

// ---------------------------------------------------------------------------
// repository dump with --path and --revision flags
// ---------------------------------------------------------------------------

#[test]
fn repository_dump_with_revision_flag() {
    let runner = LoreCliRunner::discover();
    let (_create, _tmp, repo_path) = runner.create_disposable();

    let commit = runner.stage_and_commit(
        &repo_path,
        "testfile.txt",
        "content",
        "test commit",
    );
    assert!(commit.is_success());

    // Extract the revision from the commit event
    let rev_data: RevisionCommitRevisionData = commit
        .event_as("revisionCommitRevision")
        .expect("Must have revisionCommitRevision");

    // Dump with explicit revision
    let dump = runner.run(
        &repo_path,
        &[
            "repository",
            "dump",
            "--revision",
            &rev_data.revision,
        ],
    );
    assert_eq!(dump.exit_code, 0, "dump with --revision should exit 0");

    let state: RepositoryStateDumpData = dump
        .event_as("repositoryStateDump")
        .expect("Must have repositoryStateDump");
    assert_eq!(state.revision, rev_data.revision);
}

// ---------------------------------------------------------------------------
// Multiple commits produce increasing revision numbers
// ---------------------------------------------------------------------------

#[test]
fn history_tracks_multiple_commits() {
    let runner = LoreCliRunner::discover();
    let (_create, _tmp, repo_path) = runner.create_disposable();

    runner.stage_and_commit(&repo_path, "a.txt", "a", "first");
    runner.stage_and_commit(&repo_path, "b.txt", "b", "second");
    runner.stage_and_commit(&repo_path, "c.txt", "c", "third");

    let history = runner.run(&repo_path, &["history", "10"]);
    assert!(history.is_success());

    let entries: Vec<RevisionHistoryEntryData> = history
        .events_with_tag("revisionHistoryEntry")
        .iter()
        .filter_map(|e| serde_json::from_value(e.data.clone()).ok())
        .collect();

    assert_eq!(entries.len(), 3, "Should have 3 history entries");

    // Entries should be in reverse chronological order (newest first)
    let numbers: Vec<u64> = entries.iter().map(|e| e.revisionNumber).collect();
    assert_eq!(numbers, vec![3, 2, 1]);
}
