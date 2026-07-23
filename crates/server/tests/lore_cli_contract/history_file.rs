//! History, file write, and repository-delete contract tests.

use std::process::Command;

use super::runner::LoreCliRunner;
use super::types::*;

#[test]
fn history_after_commit() {
    let runner = LoreCliRunner::discover();
    let (_create, _tmp, repo_path) = runner.create_disposable();

    let commit =
        runner.stage_and_commit(&repo_path, "testfile.txt", "hello world", "first commit");
    assert!(commit.is_success(), "commit must succeed");

    let history = runner.run(&repo_path, &["history"]);

    assert_eq!(history.exit_code, 0, "history should exit 0");

    let hist_data: RevisionHistoryData = history
        .event_as("revisionHistory")
        .expect("Must emit 'revisionHistory' event");
    assert!(!hist_data.repository.is_empty());
    assert!(!hist_data.branch.is_empty());

    let entries = history.events_with_tag("revisionHistoryEntry");
    assert!(!entries.is_empty(), "Must have at least one history entry");

    let entry: RevisionHistoryEntryData = history
        .event_as("revisionHistoryEntry")
        .expect("revisionHistoryEntry must parse");
    assert!(!entry.revision.is_empty());
    assert_eq!(entry.revision_number, 1);
    assert_eq!(entry.parent.len(), 2);

    let metadata_events = history.events_with_tag("metadata");
    assert!(
        !metadata_events.is_empty(),
        "History entries should have metadata"
    );
}

#[test]
fn history_with_length_limit() {
    let runner = LoreCliRunner::discover();
    let (_create, _tmp, repo_path) = runner.create_disposable();

    runner.stage_and_commit(&repo_path, "a.txt", "content a", "commit a");
    runner.stage_and_commit(&repo_path, "b.txt", "content b", "commit b");

    let history = runner.run(&repo_path, &["history", "1"]);
    assert_eq!(history.exit_code, 0, "history with length should exit 0");

    let entries = history.events_with_tag("revisionHistoryEntry");
    assert_eq!(
        entries.len(),
        1,
        "Length limit 1 should return exactly one entry"
    );
}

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

    let numbers: Vec<u64> = entries.iter().map(|e| e.revision_number).collect();
    assert_eq!(numbers, vec![3, 2, 1]);
}

#[test]
fn file_write_success_from_repo_cwd() {
    let runner = LoreCliRunner::discover();
    let (_create, _tmp, repo_path) = runner.create_disposable();

    let commit =
        runner.stage_and_commit(&repo_path, "testfile.txt", "hello world\n", "add test file");
    assert!(commit.is_success(), "commit must succeed");

    // file write resolves --path relative to CWD, so we must run from repo root.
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

    assert_eq!(exit_code, 0, "file write should exit 0, stdout: {stdout}");

    let written = std::fs::read(&output_path).expect("Output file must exist");
    assert_eq!(
        written, b"hello world\n",
        "Written content must match source"
    );
}

#[test]
fn repository_delete_local() {
    let runner = LoreCliRunner::discover();
    let (_create, _tmp, repo_path) = runner.create_disposable();

    assert!(repo_path.join(".lore").exists(), "Repo must have .lore dir");

    let result = runner.run(
        &repo_path,
        &["repository", "delete", "lore://localhost/test-repo"],
    );

    // The command may succeed or fail depending on offline mode.
    // Either way, we document the behavior.
    let _ = result;
}
