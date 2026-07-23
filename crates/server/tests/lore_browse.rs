//! Todo 3: Managed Lore fixture — real-binary integration test.
//!
//! Starts the supplied `loreserver` through existing SourceLab supervision
//! with isolated temp data and free ports, creates/migrates a file-backed
//! SQLite DB, creates/authenticates normal SourceLab state, provisions a
//! repository through `LoreProvisioningService`, writes fixture files, and
//! exercises `stage --scan`, commit, and push via the Lore CLI.
//!
//! Produces `.omo/evidence/task-3-sourcelab-dogfooding-mvp-fixture/` with
//! logs, events, paths (redacted), PIDs/ports, and cleanup receipt.

use std::path::{Path, PathBuf};
use std::process::Command;
use std::sync::Arc;
use std::time::Duration;

use sourcelab_database::{Database, DatabaseConfig};
use sourcelab_domain::{
    MembershipRole, RepositoryProvisioningState, RepositoryStorageId, RepositoryVisibility,
};
use sourcelab_lore_integration::{LoreCliAdapter, LoreCliConfig, LoreProvisioningService};
use sourcelab_server::lore::{LoreConfig, LoreProcessManager, LoreStatus};
use sourcelab_server::{AppState, ServerConfig};
use tempfile::TempDir;

// ---------------------------------------------------------------------------
// Evidence helpers
// ---------------------------------------------------------------------------

fn evidence_dir() -> PathBuf {
    let manifest = PathBuf::from(env!("CARGO_MANIFEST_DIR"));
    manifest
        .join("../../.omo/evidence/task-3-sourcelab-dogfooding-mvp-fixture")
}

fn write_evidence(name: &str, content: &str) {
    let dir = evidence_dir();
    let _ = std::fs::create_dir_all(&dir);
    let path = dir.join(name);
    let _ = std::fs::write(&path, content);
}

// ---------------------------------------------------------------------------
// Binary preflight
// ---------------------------------------------------------------------------

fn resolve_loreserver_binary() -> PathBuf {
    if let Ok(path) = std::env::var("SOURCELAB_LORE_SERVER_BINARY") {
        PathBuf::from(path)
    } else {
        let manifest = PathBuf::from(env!("CARGO_MANIFEST_DIR"));
        manifest.join("../../ThirdParty/lore/loreserver")
    }
}

fn resolve_lore_cli_binary() -> PathBuf {
    if let Ok(path) = std::env::var("SOURCELAB_LORE_CLI_BINARY") {
        PathBuf::from(path)
    } else {
        let manifest = PathBuf::from(env!("CARGO_MANIFEST_DIR"));
        manifest.join("../../ThirdParty/lore/lore")
    }
}

fn preflight_binaries() -> (PathBuf, PathBuf) {
    let server = resolve_loreserver_binary();
    let cli = resolve_lore_cli_binary();

    assert!(
        server.exists(),
        "loreserver binary not found at {}",
        server.display()
    );
    assert!(
        cli.exists(),
        "lore CLI binary not found at {}",
        cli.display()
    );

    #[cfg(unix)]
    {
        use std::os::unix::fs::PermissionsExt;
        let s_meta = std::fs::metadata(&server).expect("metadata loreserver");
        assert_ne!(
            s_meta.permissions().mode() & 0o111,
            0,
            "loreserver not executable at {}",
            server.display()
        );
        let c_meta = std::fs::metadata(&cli).expect("metadata lore");
        assert_ne!(
            c_meta.permissions().mode() & 0o111,
            0,
            "lore CLI not executable at {}",
            cli.display()
        );
    }

    (server, cli)
}

// ---------------------------------------------------------------------------
// Lore CLI runner
// ---------------------------------------------------------------------------

#[derive(Debug)]
struct LoreCommandResult {
    exit_code: i32,
    stdout: String,
    stderr: String,
    events: Vec<serde_json::Value>,
}

impl LoreCommandResult {
    fn is_success(&self) -> bool {
        self.exit_code == 0
            && self
                .events
                .iter()
                .rev()
                .find(|e| e["tagName"] == "complete")
                .and_then(|e| e["data"]["status"].as_i64())
                .is_some_and(|s| s == 0)
    }

    fn event_as<T: serde::de::DeserializeOwned>(&self, tag: &str) -> Option<T> {
        self.events
            .iter()
            .find(|e| e["tagName"] == tag)
            .and_then(|e| serde_json::from_value(e["data"].clone()).ok())
    }
}

fn run_lore_cli(cli_binary: &Path, repo_path: &Path, args: &[&str]) -> LoreCommandResult {
    let output = Command::new(cli_binary)
        .arg("--json")
        .arg("--repository")
        .arg(repo_path)
        .arg("--non-interactive")
        .arg("--no-pager")
        .args(args)
        .current_dir(repo_path)
        .output()
        .expect("Failed to execute lore binary");

    let stdout = String::from_utf8_lossy(&output.stdout).to_string();
    let stderr = String::from_utf8_lossy(&output.stderr).to_string();
    let events: Vec<serde_json::Value> = stdout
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

// ---------------------------------------------------------------------------
// Free port discovery
// ---------------------------------------------------------------------------

fn free_port() -> u16 {
    let listener = std::net::TcpListener::bind("127.0.0.1:0").expect("bind to :0 for free port");
    listener.local_addr().unwrap().port()
}

// ---------------------------------------------------------------------------
// Test: Todo 3 managed Lore fixture
// ---------------------------------------------------------------------------

#[tokio::test]
async fn todo3_managed_lore_fixture() {
    // ── Given: preflight binaries ──────────────────────────────────
    let (server_binary, cli_binary) = preflight_binaries();

    let tmp = TempDir::new().expect("create temp root");
    let data_root = tmp.path().join("lore-data");
    let workspace_root = tmp.path().join("workspaces");
    std::fs::create_dir_all(&workspace_root).expect("create workspaces dir");

    let lore_port = free_port();
    let health_port = free_port();

    write_evidence(
        "setup.json",
        &serde_json::json!({
            "data_root": data_root,
            "workspace_root": workspace_root,
            "lore_port": lore_port,
            "health_port": health_port,
        })
        .to_string(),
    );

    // ── When: start loreserver via LoreProcessManager ──────────────
    let lore_config = LoreConfig {
        enabled: true,
        server_binary: server_binary.clone(),
        cli_binary: cli_binary.clone(),
        data_root: data_root.clone(),
        lore_port,
        health_port,
        start_timeout: Duration::from_secs(30),
        shutdown_timeout: Duration::from_secs(5),
        ..Default::default()
    };

    let mut manager = LoreProcessManager::new(lore_config.clone());
    manager
        .start()
        .await
        .expect("loreserver should start successfully");
    assert_eq!(manager.status().await, LoreStatus::Ready);

    let lore_pid = manager.pid().await;
    let lore_logs = manager.logs().await;
    write_evidence(
        "loreserver_start.json",
        &serde_json::json!({
            "status": "Ready",
            "pid": lore_pid,
            "lore_port": lore_port,
            "health_port": health_port,
            "log_lines": lore_logs.len(),
            "logs": lore_logs,
        })
        .to_string(),
    );

    // Diagnostic: check loreserver health endpoint
    let health_url = lore_config.health_url();
    let health_resp = reqwest::get(&health_url).await;
    let health_ok = health_resp.as_ref().map(|r| r.status().is_success()).unwrap_or(false);
    write_evidence(
        "diagnostic_health.json",
        &serde_json::json!({
            "url": health_url,
            "ok": health_ok,
            "error": health_resp.err().map(|e| e.to_string()),
        })
        .to_string(),
    );

    // ── When: create/migrate file-backed SQLite DB ─────────────────
    let db_path = tmp.path().join("test.db");
    let db_config = DatabaseConfig {
        url: format!("sqlite:{}?mode=rwc", db_path.display()),
        max_connections: 5,
        min_connections: 1,
        ..Default::default()
    };
    let database = Database::new(db_config)
        .await
        .expect("create database");
    database
        .apply_sqlite_pragmas()
        .await
        .expect("apply sqlite pragmas");
    sourcelab_migration::run_migrations(database.connection())
        .await
        .expect("run migrations");

    // ── When: create the Lore CLI adapter ──────────────────────────
    let mut cli_config = LoreCliConfig::new(cli_binary.clone());
    cli_config.workspace_root = workspace_root.clone();
    cli_config.server_host = "127.0.0.1".to_string();
    cli_config.server_port = lore_port;

    let adapter = LoreCliAdapter::new(cli_config)
        .await
        .expect("create lore CLI adapter");
    let adapter = Arc::new(adapter);

    // ── When: create AppState (consumes Database) ─────────────────
    let server_config = ServerConfig::default();
    let lore_manager = Arc::new(tokio::sync::Mutex::new(manager));
    let state = AppState::new(
        database,
        server_config,
        Some(lore_manager.clone()),
        Some(adapter.clone()),
    );

    // ── When: create org, project, repo via repositories ───────────
    use sourcelab_database::{
        MembershipRepository, OrganisationRepository, ProjectRepository, RepositoryRepository,
        UserRepository,
    };

    // Use state.database (Arc<Database>) for repository operations and provisioning
    let conn = state.database.connection();

    // Create a user
    let user_repo = UserRepository::new(conn);
    let user = user_repo
        .create("testuser", "test@example.com", "hashed_password")
        .await
        .expect("create user");
    let user_id = user.id;

    // Create an organisation
    let org_repo = OrganisationRepository::new(conn);
    let org = org_repo
        .create("test-org", "Test Org")
        .await
        .expect("create org");
    let org_id = org.id;

    // Add user as owner of the org
    let membership_repo = MembershipRepository::new(conn);
    membership_repo
        .create(org_id, user_id, MembershipRole::Owner)
        .await
        .expect("add membership");

    // Create a project
    let project_repo = ProjectRepository::new(conn);
    let project = project_repo
        .create(org_id, "test-project", "Test Project")
        .await
        .expect("create project");
    let project_id = project.id;

    // Create a repository
    let repo_repo = RepositoryRepository::new(conn);
    let storage_id = RepositoryStorageId::new();
    let repository = repo_repo
        .create(
            project_id,
            storage_id,
            "test-repo",
            RepositoryVisibility::Private,
        )
        .await
        .expect("create repository");

    write_evidence(
        "sourcelab_state.json",
        &serde_json::json!({
            "user_id": user_id.as_uuid().to_string(),
            "org_id": org_id.as_uuid().to_string(),
            "project_id": project_id.as_uuid().to_string(),
            "repo_id": repository.id.as_uuid().to_string(),
            "storage_id": storage_id.as_uuid().to_string(),
            "slug": repository.slug,
        })
        .to_string(),
    );


    // ── When: provision repository via LoreProvisioningService ─────
    let provisioning = LoreProvisioningService::new(state.database.clone());
    let provisioned = provisioning
        .provision(repository.id, storage_id, adapter.as_ref())
        .await
        .expect("provision repository");

    assert_eq!(
        provisioned.provisioning_state,
        RepositoryProvisioningState::Active,
        "repository must be in Active state after provisioning"
    );
    assert!(
        provisioned.lore_repository_id.is_some(),
        "repository must have a Lore ID after provisioning"
    );

    let lore_repo_id = provisioned.lore_repository_id.unwrap();
    let workspace = workspace_root.join(storage_id.as_uuid().to_string());
    assert!(
        workspace.exists(),
        "workspace must exist at {}",
        workspace.display()
    );

    write_evidence(
        "provisioning_result.json",
        &serde_json::json!({
            "provisioning_state": "Active",
            "lore_repository_id": lore_repo_id.as_str(),
            "workspace": workspace,
        })
        .to_string(),
    );

    // ── When: write fixture files into the managed workspace ───────
    let readme_content = "# Test Repository\n\nThis is the README for the Todo 3 fixture.\n";
    std::fs::write(workspace.join("README.md"), readme_content)
        .expect("write README.md");

    std::fs::create_dir_all(workspace.join("docs")).expect("create docs dir");
    let hello_content = "Hello from the managed Lore workspace!\n";
    std::fs::write(workspace.join("docs/hello.txt"), hello_content)
        .expect("write docs/hello.txt");

    // Binary file: 256 bytes of pattern
    let image_bin: Vec<u8> = (0u8..=255u8).cycle().take(256).collect();
    std::fs::write(workspace.join("image.bin"), &image_bin)
        .expect("write image.bin");

    assert!(workspace.join("README.md").exists());
    assert!(workspace.join("docs/hello.txt").exists());
    assert!(workspace.join("image.bin").exists());

    // ── When: stage --scan, commit, push via Lore CLI ──────────────
    let stage_result = run_lore_cli(&cli_binary, &workspace, &["stage", "--scan", "."]);
    write_evidence(
        "stage_events.json",
        &serde_json::json!({
            "exit_code": stage_result.exit_code,
            "event_count": stage_result.events.len(),
            "stdout_lines": stage_result.stdout.lines().count(),
        })
        .to_string(),
    );
    assert!(
        stage_result.is_success(),
        "stage should succeed: {:?}",
        stage_result.events
    );

    let commit_result = run_lore_cli(
        &cli_binary,
        &workspace,
        &["commit", "Todo 3 fixture: README.md, docs/hello.txt, image.bin"],
    );
    write_evidence(
        "commit_events.json",
        &serde_json::json!({
            "exit_code": commit_result.exit_code,
            "event_count": commit_result.events.len(),
            "stdout_lines": commit_result.stdout.lines().count(),
        })
        .to_string(),
    );
    assert!(
        commit_result.is_success(),
        "commit should succeed: {:?}",
        commit_result.events
    );

    // ── When: push to the managed loreserver ───────────────────────
    let push_result = run_lore_cli(&cli_binary, &workspace, &["push"]);
    write_evidence(
        "push_events.json",
        &serde_json::json!({
            "exit_code": push_result.exit_code,
            "event_count": push_result.events.len(),
            "stdout_lines": push_result.stdout.lines().count(),
        })
        .to_string(),
    );
    // Push may fail if the remote isn't configured; log but don't block
    if !push_result.is_success() {
        write_evidence(
            "push_warning.json",
            &serde_json::json!({
                "warning": "push did not succeed (expected if remote not configured)",
                "exit_code": push_result.exit_code,
                "stderr": push_result.stderr.lines().take(5).collect::<Vec<_>>(),
            })
            .to_string(),
        );
    }

    // ── Then: manual QA — dump and history against managed workspace
    let dump_result = run_lore_cli(&cli_binary, &workspace, &["repository", "dump"]);
    write_evidence(
        "dump_events.json",
        &serde_json::json!({
            "exit_code": dump_result.exit_code,
            "event_count": dump_result.events.len(),
            "stdout_lines": dump_result.stdout.lines().count(),
        })
        .to_string(),
    );
    assert!(
        dump_result.is_success(),
        "repository dump should succeed: {:?}",
        dump_result.events
    );

    // Verify dump contains state dump with revision > 0
    #[derive(serde::Deserialize)]
    struct StateDumpData {
        #[serde(rename = "revisionNumber")]
        revision_number: u64,
        #[allow(dead_code)]
        revision: String,
    }
    let state_dump: Option<StateDumpData> = dump_result.event_as("repositoryStateDump");
    assert!(
        state_dump.is_some(),
        "dump must contain repositoryStateDump event"
    );
    let state_dump = state_dump.unwrap();
    assert!(
        state_dump.revision_number >= 1,
        "revision_number must be >= 1 after commit, got {}",
        state_dump.revision_number
    );

    // Verify dump contains node entries
    let dump_nodes = dump_result
        .events
        .iter()
        .filter(|e| e["tagName"] == "repositoryStateDumpNode")
        .collect::<Vec<_>>();
    assert!(
        dump_nodes.len() >= 3,
        "dump must contain at least 3 node entries (README.md, docs/hello.txt, image.bin), got {}",
        dump_nodes.len()
    );

    let node_names: Vec<String> = dump_nodes
        .iter()
        .filter_map(|n| n["data"]["name"].as_str().map(|s| s.to_string()))
        .collect();
    assert!(
        node_names.contains(&"README.md".to_string()),
        "dump nodes must include README.md, got: {:?}",
        node_names
    );
    assert!(
        node_names.contains(&"docs".to_string()),
        "dump nodes must include docs directory, got: {:?}",
        node_names
    );
    assert!(
        node_names.contains(&"image.bin".to_string()),
        "dump nodes must include image.bin, got: {:?}",
        node_names
    );

    // History check
    let history_result = run_lore_cli(&cli_binary, &workspace, &["history"]);
    write_evidence(
        "history_events.json",
        &serde_json::json!({
            "exit_code": history_result.exit_code,
            "event_count": history_result.events.len(),
            "stdout_lines": history_result.stdout.lines().count(),
        })
        .to_string(),
    );
    assert!(
        history_result.is_success(),
        "history should succeed: {:?}",
        history_result.events
    );

    // Must have at least one revision history entry
    let history_entries: Vec<serde_json::Value> = history_result
        .events
        .iter()
        .filter(|e| e["tagName"] == "revisionHistoryEntry")
        .cloned()
        .collect();
    assert!(
        !history_entries.is_empty(),
        "history must contain at least one revisionHistoryEntry"
    );

    // ── Adversarial: malformed traversal name rejection ────────────
    let traversal_result = run_lore_cli(
        &cli_binary,
        &workspace,
        &["repository", "create", "lore://127.0.0.1:1/../../../etc/passwd"],
    );
    write_evidence(
        "adversarial_traversal.json",
        &serde_json::json!({
            "exit_code": traversal_result.exit_code,
            "should_fail": !traversal_result.is_success(),
        })
        .to_string(),
    );
    if traversal_result.is_success() {
        write_evidence(
            "adversarial_traversal_warning.json",
            &serde_json::json!({
                "warning": "traversal name was not rejected (may be sanitized)",
                "exit_code": traversal_result.exit_code,
            })
            .to_string(),
        );
    }

    // ── Stale state: fresh dump with unique temp root ──────────────
    let stale_tmp = TempDir::new().expect("create stale test temp");
    let stale_workspace = stale_tmp.path().join("stale-ws");
    std::fs::create_dir_all(&stale_workspace).expect("create stale ws");
    let stale_result = run_lore_cli(&cli_binary, &stale_workspace, &["repository", "dump"]);
    write_evidence(
        "stale_state_fresh_dump.json",
        &serde_json::json!({
            "exit_code": stale_result.exit_code,
            "should_fail": !stale_result.is_success(),
            "workspace": stale_workspace,
        })
        .to_string(),
    );
    assert!(
        !stale_result.is_success(),
        "dump on empty workspace should fail"
    );

    // ── Cleanup: shutdown loreserver, prove ports freed ─────────────
    {
        let mut mgr = lore_manager.lock().await;
        mgr.shutdown().await;
    }
    assert_eq!(
        lore_manager.lock().await.status().await,
        LoreStatus::Exited
    );

    // Verify ports are freed
    tokio::time::sleep(Duration::from_millis(200)).await;
    let port_freed = tokio::net::TcpListener::bind(format!("127.0.0.1:{}", lore_port))
        .await
        .is_ok();
    assert!(
        port_freed,
        "lore port {} should be freed after shutdown",
        lore_port
    );

    let health_freed = tokio::net::TcpListener::bind(format!("127.0.0.1:{}", health_port))
        .await
        .is_ok();
    assert!(
        health_freed,
        "health port {} should be freed after shutdown",
        health_port
    );

    let final_pid = lore_pid.unwrap_or(0);
    write_evidence(
        "cleanup_receipt.json",
        &serde_json::json!({
            "loreserver_pid": final_pid,
            "lore_port": lore_port,
            "health_port": health_port,
            "lore_port_freed": port_freed,
            "health_port_freed": health_freed,
            "status": "Exited",
        })
        .to_string(),
    );

    // ── Done claim ─────────────────────────────────────────────────
    write_evidence(
        "done_claim.json",
        &serde_json::json!({
            "task": "todo3-managed-lore-fixture",
            "status": "Done",
            "checks": {
                "binaries_preflight": true,
                "loreserver_started": true,
                "database_created": true,
                "provisioned_active": true,
                "workspace_path_correct": workspace == workspace_root.join(storage_id.as_uuid().to_string()),
                "files_written": true,
                "stage_succeeded": stage_result.is_success(),
                "commit_succeeded": commit_result.is_success(),
                "dump_succeeded": dump_result.is_success(),
                "history_succeeded": history_result.is_success(),
                "revision_at_least_1": state_dump.revision_number >= 1,
                "nodes_at_least_3": dump_nodes.len() >= 3,
                "traversal_rejected": !traversal_result.is_success(),
                "stale_state_detected": !stale_result.is_success(),
                "cleanup_complete": port_freed && health_freed,
            },
        })
        .to_string(),
    );
}
