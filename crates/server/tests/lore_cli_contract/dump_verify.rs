//! Repository dump and verify contract tests.

use super::runner::LoreCliRunner;
use super::types::*;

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
    assert!(!state_dumps.is_empty(), "Must emit 'repositoryStateDump'");

    let state_data: RepositoryStateDumpData = dump
        .event_as("repositoryStateDump")
        .expect("repositoryStateDump must parse");

    // Empty repo should have revision_number 0 and tree_size 0
    assert_eq!(state_data.revision_number, 0);
    assert_eq!(state_data.tree_size, 0);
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

    let commit =
        runner.stage_and_commit(&repo_path, "testfile.txt", "hello world", "initial commit");
    assert!(commit.is_success(), "commit must succeed");

    let dump = runner.run(&repo_path, &["repository", "dump"]);
    assert!(dump.is_success(), "dump after commit must succeed");

    let state_data: RepositoryStateDumpData = dump
        .event_as("repositoryStateDump")
        .expect("repositoryStateDump must parse");

    assert_eq!(state_data.revision_number, 1);
    assert!(
        state_data.tree_size > 0,
        "tree_size should be non-zero after commit"
    );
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

#[test]
fn repository_dump_with_revision_flag() {
    let runner = LoreCliRunner::discover();
    let (_create, _tmp, repo_path) = runner.create_disposable();

    let commit = runner.stage_and_commit(&repo_path, "testfile.txt", "content", "test commit");
    assert!(commit.is_success());

    let rev_data: RevisionCommitRevisionData = commit
        .event_as("revisionCommitRevision")
        .expect("Must have revisionCommitRevision");

    let dump = runner.run(
        &repo_path,
        &["repository", "dump", "--revision", &rev_data.revision],
    );
    assert_eq!(dump.exit_code, 0, "dump with --revision should exit 0");

    let state: RepositoryStateDumpData = dump
        .event_as("repositoryStateDump")
        .expect("Must have repositoryStateDump");
    assert_eq!(state.revision, rev_data.revision);
}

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
    assert!(!end_data.healed_staged_state.is_empty());
}
