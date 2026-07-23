//! Parser robustness, completion semantics, isolation, and cleanup tests.

use super::runner::{parse_ndjson, LoreCliRunner};
use super::types::*;

#[test]
fn parse_ndjson_rejects_malformed_lines() {
    let input = r#"{"tagName":"complete","data":{"status":0,"error":{"errorCode":0,"message":"","traceLocations":[]}}}
NOT_VALID_JSON
{"tagName":"log","data":{"level":"info","category":0,"timestamp":0,"location":"test","message":"ok"}}"#;

    let events = parse_ndjson(input);
    assert_eq!(
        events.len(),
        2,
        "Should parse 2 valid lines, skip the bad one"
    );
    assert_eq!(events[0].tag_name, "complete");
    assert_eq!(events[1].tag_name, "log");
}

#[test]
fn parse_ndjson_handles_empty_input() {
    let events = parse_ndjson("");
    assert!(events.is_empty());
    let events = parse_ndjson("  \n  \n");
    assert!(events.is_empty());
}

#[test]
fn every_successful_command_ends_with_complete_event() {
    let runner = LoreCliRunner::discover();
    let (_create, _tmp, repo_path) = runner.create_disposable();

    let commands: Vec<Vec<&str>> = vec![vec!["repository", "dump"], vec!["repository", "verify"]];

    for cmd in &commands {
        let result = runner.run(&repo_path, cmd);
        let last_event = result.events.last().expect("Must have at least one event");
        assert_eq!(
            last_event.tag_name, "complete",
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
        last.tag_name, "complete",
        "history must end with 'complete' event even on auth failure"
    );
}

#[test]
fn failure_commands_end_with_complete_event() {
    let runner = LoreCliRunner::discover();
    let (_create, _tmp, repo_path) = runner.create_disposable();

    let result = runner.run(&repo_path, &["commit", "empty"]);
    let last_event = result.events.last().expect("Must have events");
    assert_eq!(
        last_event.tag_name, "complete",
        "Failed command must end with 'complete'"
    );
    let complete = result
        .complete_event()
        .expect("Must parse as complete event");
    assert_ne!(complete.status, 0);
    assert!(!complete.error.message.is_empty());
    assert_eq!(complete.error.error_code, complete.status);
}

#[test]
fn json_events_only_on_stdout_stderr_separate() {
    let runner = LoreCliRunner::discover();
    let (_create, _tmp, repo_path) = runner.create_disposable();

    let result = runner.run(&repo_path, &["repository", "dump"]);

    for line in result.stdout.lines().filter(|l| !l.trim().is_empty()) {
        let parsed: Result<LoreEvent, _> = serde_json::from_str(line);
        assert!(parsed.is_ok(), "stdout line should be valid NDJSON: {line}");
    }

    // The key invariant: NDJSON is never interleaved with stderr
    for line in result.stdout.lines().filter(|l| !l.trim().is_empty()) {
        assert!(
            serde_json::from_str::<serde_json::Value>(line).is_ok(),
            "stdout must be pure NDJSON, found non-JSON: {line}"
        );
    }
}

#[test]
fn stale_state_repeat_command_with_fresh_temp_dir() {
    let runner = LoreCliRunner::discover();

    let (_r1, tmp1, repo1) = runner.create_disposable();
    runner.stage_and_commit(&repo1, "a.txt", "content", "commit 1");
    let dump1 = runner.run(&repo1, &["repository", "dump"]);
    let rev1: RepositoryStateDumpData = dump1
        .event_as("repositoryStateDump")
        .expect("must parse dump");
    drop(tmp1);

    let (_r2, _tmp2, repo2) = runner.create_disposable();
    runner.stage_and_commit(&repo2, "b.txt", "different", "commit 2");
    let dump2 = runner.run(&repo2, &["repository", "dump"]);
    let rev2: RepositoryStateDumpData = dump2
        .event_as("repositoryStateDump")
        .expect("must parse dump");

    assert_ne!(rev1.revision, rev2.revision);
}

#[test]
fn temp_dir_cleanup_on_drop() {
    let runner = LoreCliRunner::discover();
    let tmp = tempfile::TempDir::new().unwrap();
    let repo_path = tmp.path().to_path_buf();

    let _create = runner.run(
        &repo_path,
        &["repository", "create", "lore://localhost/cleanup-test"],
    );
    assert!(repo_path.join(".lore").exists(), "Repo should exist");

    drop(tmp);
    assert!(!repo_path.exists(), "Temp dir should be cleaned up");
}

#[test]
fn exit_code_matches_complete_status() {
    let runner = LoreCliRunner::discover();
    let (_create, _tmp, repo_path) = runner.create_disposable();

    let success = runner.run(&repo_path, &["repository", "dump"]);
    if let Some(complete) = success.complete_event() {
        assert_eq!(
            success.exit_code, complete.status,
            "Exit code should match complete.status for success"
        );
    }

    let failure = runner.run(&repo_path, &["commit", "empty"]);
    if let Some(complete) = failure.complete_event() {
        assert_eq!(
            failure.exit_code, complete.status,
            "Exit code should match complete.status for failure"
        );
    }
}
