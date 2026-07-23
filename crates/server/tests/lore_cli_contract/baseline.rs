//! Baseline and repository-create contract tests.

use std::process::Command;
use tempfile::TempDir;

use super::runner::LoreCliRunner;
use super::types::RepositoryCreateData;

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
        assert!(
            parsed.is_ok(),
            "Every stdout line should be valid JSON: {line}"
        );
    }

    assert!(
        !dump.events.is_empty(),
        "Should produce at least one NDJSON event"
    );

    let complete = dump.complete_event();
    assert!(complete.is_some(), "Must have a terminal 'complete' event");
    assert_eq!(complete.unwrap().status, 0);
}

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
    assert_eq!(complete.error.error_code, 0);
}
