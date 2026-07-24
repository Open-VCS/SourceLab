//! Main fixture: SourceLab provisioning + Lore stage, commit, push, dump, history.

use std::sync::Arc;
use std::time::Duration;

use super::*;
use sourcelab_database::{Database, DatabaseConfig};
use sourcelab_domain::{
    MembershipRole, RepositoryProvisioningState, RepositoryStorageId, RepositoryVisibility,
};
use sourcelab_lore_integration::{LoreCliAdapter, LoreCliConfig, LoreProvisioningService};
use sourcelab_server::lore::{LoreConfig, LoreProcessManager, LoreStatus};
use tempfile::TempDir;

#[derive(serde::Deserialize)]
struct StateDumpData {
    #[serde(rename = "revisionNumber")]
    revision_number: u64,
}

#[tokio::test]
async fn todo3_managed_lore_fixture() {
    // Given: preflight binaries, temp dirs, random ports
    let (server_binary, cli_binary) = preflight_binaries();
    let tmp = TempDir::new().expect("create temp root");
    let data_root = tmp.path().join("lore-data");
    let workspace_root = tmp.path().join("workspaces");
    std::fs::create_dir_all(&workspace_root).expect("create workspaces");
    let (lore_port, health_port) = (free_port(), free_port());
    ev(
        "setup.json",
        serde_json::json!({ "lore_port": lore_port, "health_port": health_port }),
    );

    // When: start loreserver
    let mut manager = LoreProcessManager::new(LoreConfig {
        enabled: true,
        server_binary,
        cli_binary: cli_binary.clone(),
        data_root,
        lore_port,
        health_port,
        start_timeout: Duration::from_secs(30),
        shutdown_timeout: Duration::from_secs(5),
        ..Default::default()
    });
    manager.start().await.expect("loreserver start");
    assert_eq!(manager.status().await, LoreStatus::Ready);
    let lore_pid = manager.pid().await;
    ev(
        "loreserver_start.json",
        serde_json::json!({ "status": "Ready", "pid": lore_pid }),
    );

    // When: create/migrate file-backed SQLite DB
    let db_path = tmp.path().join("test.db");
    let database = Database::new(DatabaseConfig {
        url: format!("sqlite:{}?mode=rwc", db_path.display()),
        max_connections: 5,
        min_connections: 1,
        ..Default::default()
    })
    .await
    .expect("create database");
    database.apply_sqlite_pragmas().await.expect("pragmas");
    sourcelab_migration::run_migrations(database.connection())
        .await
        .expect("migrate");

    // When: create the Lore CLI adapter
    let mut cli_config = LoreCliConfig::new(cli_binary.clone());
    cli_config.workspace_root = workspace_root.clone();
    cli_config.server_host = "127.0.0.1".to_string();
    cli_config.server_port = lore_port;
    let adapter = Arc::new(LoreCliAdapter::new(cli_config).await.expect("adapter"));

    // When: create normal SourceLab state
    use sourcelab_database::{
        MembershipRepository, OrganisationRepository, ProjectRepository, RepositoryRepository,
        UserRepository,
    };
    let (storage_id, repository_id) = {
        let conn = database.connection();
        let user = UserRepository::new(conn)
            .create("testuser", "test@example.com", "hashed")
            .await
            .expect("user");
        let org = OrganisationRepository::new(conn)
            .create("test-org", "Test Org")
            .await
            .expect("org");
        MembershipRepository::new(conn)
            .create(org.id, user.id, MembershipRole::Owner)
            .await
            .expect("membership");
        let project = ProjectRepository::new(conn)
            .create(org.id, "test-project", "Test Project")
            .await
            .expect("project");
        let sid = RepositoryStorageId::new();
        let repo = RepositoryRepository::new(conn)
            .create(project.id, sid, "testuser", "test-repo", RepositoryVisibility::Private)
            .await
            .expect("repository");
        (sid, repo.id)
    };

    // When: provision repository
    let provisioning = LoreProvisioningService::new(Arc::new(database));
    let provisioned = provisioning
        .provision(repository_id, storage_id, adapter.as_ref())
        .await
        .expect("provision");
    assert_eq!(
        provisioned.provisioning_state,
        RepositoryProvisioningState::Active
    );
    assert!(
        provisioned.lore_repository_id.is_some(),
        "must have Lore ID"
    );
    let workspace = workspace_root.join(storage_id.as_uuid().to_string());
    assert!(workspace.exists(), "workspace at {}", workspace.display());
    ev(
        "provisioning.json",
        serde_json::json!({ "state": "Active", "workspace": workspace }),
    );

    // When: write fixture files
    std::fs::write(workspace.join("README.md"), "# Dogfooding MVP\n\nTest repository for the managed Lore journey.\n").expect("write README");
    std::fs::create_dir_all(workspace.join("docs")).expect("create docs");
    std::fs::write(workspace.join("docs/hello.txt"), "hello from Lore\n").expect("write hello");
    std::fs::write(
        workspace.join("image.bin"),
        (0u8..=255u8).cycle().take(256).collect::<Vec<_>>(),
    )
    .expect("write image");

    // When: stage (offline)
    let stage = run_lore_cli_offline(&cli_binary, &workspace, &["stage", "--scan", "."]);
    ev(
        "stage.json",
        serde_json::json!({ "exit": stage.exit_code, "events": stage.events.len() }),
    );
    assert!(stage.is_success(), "stage: {:?}", stage.events);

    // When: commit (offline) — first complete event = success
    let commit = run_lore_cli_offline(
        &cli_binary,
        &workspace,
        &[
            "commit",
            "Todo 3 fixture: README.md, docs/hello.txt, image.bin",
        ],
    );
    ev(
        "commit.json",
        serde_json::json!({
            "exit": commit.exit_code, "events": commit.events.len(),
            "first_complete": commit.command_complete_status(),
        }),
    );
    assert!(commit.is_success(), "commit: {:?}", commit.events);

    // When: push (online) — own successful complete event
    let push = run_lore_cli_online(&cli_binary, &workspace, &["push"]);
    ev(
        "push.json",
        serde_json::json!({
            "exit": push.exit_code, "events": push.events.len(),
            "first_complete": push.command_complete_status(),
        }),
    );
    if !push.is_success() {
        ev(
            "push_blocked.json",
            serde_json::json!({
                "status": "BLOCKED", "exit": push.exit_code, "stderr": push.stderr,
            }),
        );
    }
    assert!(push.is_success(), "push: {:?}", push.events);

    // Then: dump (offline) — verify tree content
    let dump = run_lore_cli_offline(&cli_binary, &workspace, &["repository", "dump"]);
    ev(
        "dump.json",
        serde_json::json!({ "exit": dump.exit_code, "events": dump.events.len() }),
    );
    assert!(dump.is_success(), "dump: {:?}", dump.events);

    let state_dump: StateDumpData = dump
        .event_as("repositoryStateDump")
        .expect("repositoryStateDump");
    assert!(
        state_dump.revision_number >= 1,
        "revision >= 1, got {}",
        state_dump.revision_number
    );
    let node_names: Vec<String> = dump
        .events
        .iter()
        .filter(|e| e["tagName"] == "repositoryStateDumpNode")
        .filter_map(|n| n["data"]["name"].as_str().map(String::from))
        .collect();
    assert!(
        node_names.contains(&"README.md".to_string()),
        "nodes: {:?}",
        node_names
    );
    let has_docs = node_names.iter().any(|n| n == "docs" || n == "docs/");
    assert!(has_docs, "nodes must include docs: {:?}", node_names);
    assert!(
        node_names.contains(&"image.bin".to_string()),
        "nodes: {:?}",
        node_names
    );

    // Then: history (offline) — verify committed revision
    let history = run_lore_cli_offline(&cli_binary, &workspace, &["history"]);
    ev(
        "history.json",
        serde_json::json!({ "exit": history.exit_code, "events": history.events.len() }),
    );
    assert!(history.is_success(), "history: {:?}", history.events);
    let entries: Vec<_> = history
        .events
        .iter()
        .filter(|e| e["tagName"] == "revisionHistoryEntry")
        .collect();
    assert!(!entries.is_empty(), "must have history entry");

    // Cleanup: shutdown, prove ports freed
    manager.shutdown().await;
    assert_eq!(manager.status().await, LoreStatus::Exited);
    tokio::time::sleep(Duration::from_millis(200)).await;
    let lore_freed = tokio::net::TcpListener::bind(format!("127.0.0.1:{lore_port}"))
        .await
        .is_ok();
    let health_freed = tokio::net::TcpListener::bind(format!("127.0.0.1:{health_port}"))
        .await
        .is_ok();
    assert!(lore_freed, "lore port freed");
    assert!(health_freed, "health port freed");
    ev(
        "cleanup.json",
        serde_json::json!({ "pid": lore_pid.unwrap_or(0), "status": "Exited" }),
    );

    // Done claim
    ev(
        "done_claim.json",
        serde_json::json!({
            "task": "todo3-managed-lore-fixture", "status": "Done",
            "checks": {
                "loreserver_ready": true, "provisioned_active": true,
                "stage_ok": stage.is_success(), "commit_ok": commit.is_success(),
                "push_ok": push.is_success(), "dump_ok": dump.is_success(),
                "history_ok": history.is_success(),
                "revision_ge_1": state_dump.revision_number >= 1,
                "all_nodes": node_names.contains(&"README.md".to_string())
                    && has_docs && node_names.contains(&"image.bin".to_string()),
                "ports_freed": lore_freed && health_freed,
            },
        }),
    );
}
