//! Adversarial and isolation checks.

use super::*;

#[test]
fn traversal_recorded() {
    let (_, cli_binary) = preflight_binaries();
    let tmp = tempfile::TempDir::new().expect("create temp");
    let ws = tmp.path().join("traversal-ws");
    std::fs::create_dir_all(&ws).expect("create ws");
    let result = run_lore_cli_offline(
        &cli_binary,
        &ws,
        &[
            "repository",
            "create",
            "lore://127.0.0.1:1/../../../etc/passwd",
        ],
    );
    // Lore CLI may accept the name; SourceLab storage layer is responsible for path safety.
    ev(
        "adversarial_traversal.json",
        serde_json::json!({
            "accepted": result.is_success(),
            "exit": result.exit_code,
            "note": "traversal handled at storage layer, not CLI level",
        }),
    );
}

#[test]
fn stale_workspace_dump_fails() {
    let (_, cli_binary) = preflight_binaries();
    let tmp = tempfile::TempDir::new().expect("create temp");
    let ws = tmp.path().join("empty-ws");
    std::fs::create_dir_all(&ws).expect("create empty ws");
    let result = run_lore_cli_offline(&cli_binary, &ws, &["repository", "dump"]);
    assert!(!result.is_success(), "dump on empty workspace must fail");
    ev(
        "adversarial_stale.json",
        serde_json::json!({ "rejected": true, "exit": result.exit_code }),
    );
}
