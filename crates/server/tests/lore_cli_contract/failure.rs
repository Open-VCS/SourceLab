//! Failure and invalid-input contract tests.

use tempfile::TempDir;

use super::runner::LoreCliRunner;

#[test]
fn dump_fails_on_nonexistent_repository() {
    let runner = LoreCliRunner::discover();
    let tmp = TempDir::new().unwrap();
    let repo_path = tmp.path();

    let result = runner.run(repo_path, &["repository", "dump"]);

    let has_failure =
        result.exit_code != 0 || result.complete_event().is_some_and(|c| c.status != 0);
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

    let has_failure =
        result.exit_code != 0 || result.complete_event().is_some_and(|c| c.status != 0);
    assert!(
        has_failure,
        "verify on non-existent repo should fail: {:?}",
        result.events
    );
}

#[test]
fn commit_fails_when_nothing_staged() {
    let runner = LoreCliRunner::discover();
    let (_create, _tmp, repo_path) = runner.create_disposable();

    let result = runner.run(&repo_path, &["commit", "empty commit"]);

    assert_ne!(
        result.exit_code, 0,
        "commit with nothing staged should fail"
    );

    let complete = result
        .complete_event()
        .expect("Should have complete event on failure");
    assert_ne!(
        complete.status, 0,
        "complete status should be non-zero on failure"
    );
    assert!(
        !complete.error.message.is_empty(),
        "Error message must be present"
    );
}

#[test]
fn invalid_arguments_exit_2_no_complete() {
    let runner = LoreCliRunner::discover();
    let (_create, _tmp, repo_path) = runner.create_disposable();

    let result = runner.run(&repo_path, &["nonexistent-command"]);

    assert_eq!(result.exit_code, 2, "Invalid arguments should exit 2");

    let has_complete = result.events.iter().any(|e| e.tag_name == "complete");
    assert!(
        !has_complete,
        "CLI arg errors should NOT emit a 'complete' event"
    );
}
