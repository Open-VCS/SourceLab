//! Integration tests for the Lore CLI adapter.
//!
//! Split by responsibility: creation, browse, lifecycle, adversarial.

mod adversarial;
mod browse;
mod creation;
mod lifecycle;

use sourcelab_domain::lore::RepositoryLocation;
use sourcelab_lore_integration::{LoreCliAdapter, LoreCliConfig};
use std::path::PathBuf;

pub(crate) async fn test_adapter_with_root(workspace_root: &std::path::Path) -> LoreCliAdapter {
    let mut config = LoreCliConfig::discover().expect("lore binary must exist");
    config.workspace_root = workspace_root.to_path_buf();
    // Use non-default ports to avoid conflicts with running server.
    config.server_port = 41437;
    // Disable sync in tests — no managed server is running.
    config.sync_freshness = None;
    LoreCliAdapter::new(config)
        .await
        .expect("adapter creation must succeed")
}

pub(crate) fn random_location(_name: &str) -> RepositoryLocation {
    let storage_id = sourcelab_domain::RepositoryStorageId::new();
    let repo_id = sourcelab_domain::RepositoryId::new();
    RepositoryLocation {
        repository_id: repo_id,
        storage_id,
        remote_name: format!("testuser/{}", _name),
        lore_repository_id: None,
    }
}

pub(crate) fn lore_cmd(repo_path: &std::path::Path, args: &[&str]) -> std::process::Output {
    let manifest_dir = PathBuf::from(env!("CARGO_MANIFEST_DIR"));
    let binary = manifest_dir
        .join("../../ThirdParty/lore/lore")
        .canonicalize()
        .expect("lore binary must exist");
    std::process::Command::new(binary)
        .arg("--json")
        .arg("--repository")
        .arg(repo_path)
        .arg("--offline")
        .arg("--non-interactive")
        .arg("--no-pager")
        .args(args)
        .current_dir(repo_path)
        .output()
        .expect("lore command must execute")
}

pub(crate) fn stage_and_commit(
    repo_path: &std::path::Path,
    filename: &str,
    content: &str,
    message: &str,
) {
    std::fs::write(repo_path.join(filename), content).expect("write test file");
    let stage = lore_cmd(repo_path, &["stage", "--scan", "."]);
    assert!(stage.status.success(), "stage must succeed");
    let commit = lore_cmd(repo_path, &["commit", message]);
    assert!(commit.status.success(), "commit must succeed");
}

pub(crate) fn location_path(
    workspace_root: &std::path::Path,
    location: &RepositoryLocation,
) -> PathBuf {
    workspace_root.join(location.storage_id.to_string())
}
