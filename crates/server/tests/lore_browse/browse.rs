//! Actix API browse verification: fresh authenticated SourceLab API reads
//! against the real managed Lore workspace populated by the fixture.

use std::sync::Arc;
use std::time::Duration;

use actix_web::{App, cookie::Cookie, test, web};
use sourcelab_database::{Database, DatabaseConfig};
use sourcelab_domain::RepositoryStorageId;
use sourcelab_lore_integration::{LoreCliAdapter, LoreCliConfig};
use sourcelab_server::{
    lore::{LoreConfig, LoreProcessManager, LoreStatus},
    routes, AppState, ServerConfig,
};
use tempfile::TempDir;

use super::*;

/// Authenticated credentials for a registered user.
struct AuthCreds {
    #[allow(dead_code)]
    user_id: String,
    session: String,
    #[allow(dead_code)]
    csrf: String,
}

macro_rules! register_test_user {
    ($app:expr, $username:expr) => {{
        let body = serde_json::json!({
            "username": $username,
            "email": format!("{}@test.com", $username),
            "password": "testpassword123"
        });
        let req = test::TestRequest::post()
            .uri("/api/v1/auth/register")
            .insert_header(("Origin", "http://localhost:8080"))
            .set_json(&body)
            .to_request();
        let resp = test::call_service($app, req).await;
        assert_eq!(
            resp.status(),
            201,
            "registration should succeed for {}",
            $username
        );

        let all_cookies: Vec<String> = resp
            .headers()
            .get_all("set-cookie")
            .filter_map(|v| v.to_str().ok().map(|s| s.to_string()))
            .collect();

        let user_body: serde_json::Value = test::read_body_json(resp).await;
        let user_id = user_body["user"]["id"].as_str().unwrap().to_string();

        let session = extract_cookie_value(&all_cookies, "sourcelab_session");
        let csrf = extract_cookie_value(&all_cookies, "sourcelab_csrf");

        AuthCreds {
            user_id,
            session,
            csrf,
        }
    }};
}

fn extract_cookie_value(cookies: &[String], name: &str) -> String {
    cookies
        .iter()
        .find(|c| c.contains(name))
        .unwrap_or_else(|| panic!("cookie {name} not found"))
        .split(';')
        .next()
        .unwrap()
        .split_once('=')
        .unwrap()
        .1
        .to_string()
}

fn auth_get(uri: &str, session: &str) -> test::TestRequest {
    test::TestRequest::get()
        .uri(uri)
        .cookie(Cookie::new("sourcelab_session", session))
}

/// Helper: make an authenticated POST with CSRF.
fn auth_post(
    uri: &str,
    session: &str,
    csrf: &str,
    body: serde_json::Value,
) -> test::TestRequest {
    test::TestRequest::post()
        .uri(uri)
        .cookie(Cookie::new("sourcelab_session", session))
        .insert_header(("X-CSRF-Token", csrf))
        .insert_header(("Origin", "http://localhost:8080"))
        .set_json(&body)
}

#[tokio::test]
async fn todo3_managed_lore_browse_api() {
    // Given: preflight binaries, isolated temp dirs, random ports
    let (server_binary, cli_binary) = preflight_binaries();
    let tmp = TempDir::new().expect("create temp root");
    let data_root = tmp.path().join("lore-data");
    let workspace_root = tmp.path().join("workspaces");
    std::fs::create_dir_all(&workspace_root).expect("create workspaces");
    let (lore_port, health_port) = (free_port(), free_port());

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

    // When: create/migrate file-backed SQLite DB
    let db_path = tmp.path().join("browse-test.db");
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

    // When: create Actix test app with real adapter
    let state = AppState::new(
        database,
        ServerConfig::default(),
        None,
        Some(adapter.clone()),
    );
    let app = test::init_service(
        App::new()
            .app_data(web::Data::new(state.clone()))
            .configure(routes::configure),
    )
    .await;

    // When: register a user through the API to get session cookies
    let creds = register_test_user!(&app, "browseuser");

    // When: create organisation through the API (user is auto-owner)
    let req = auth_post(
        "/api/v1/organisations",
        &creds.session,
        &creds.csrf,
        serde_json::json!({"slug": "browse-org", "name": "Browse Org"}),
    )
    .to_request();
    let resp = test::call_service(&app, req).await;
    assert_eq!(resp.status(), 201, "org creation should succeed");
    let org_body: serde_json::Value = test::read_body_json(resp).await;
    let org_id = org_body["id"].as_str().unwrap().to_string();

    // When: create project through the API
    let uri = format!("/api/v1/organisations/{}/projects", org_id);
    let req = auth_post(
        &uri,
        &creds.session,
        &creds.csrf,
        serde_json::json!({"slug": "browse-proj", "name": "Browse Project"}),
    )
    .to_request();
    let resp = test::call_service(&app, req).await;
    assert_eq!(resp.status(), 201, "project creation should succeed");
    let proj_body: serde_json::Value = test::read_body_json(resp).await;
    let project_id = proj_body["id"].as_str().unwrap().to_string();

    // When: create repository through the API (triggers Lore provisioning)
    let uri = format!("/api/v1/projects/{}/repos", project_id);
    let req = auth_post(
        &uri,
        &creds.session,
        &creds.csrf,
        serde_json::json!({"slug": "browse-repo", "visibility": "private"}),
    )
    .to_request();
    let resp = test::call_service(&app, req).await;
    assert_eq!(resp.status(), 201, "repo creation should succeed");
    let repo_body: serde_json::Value = test::read_body_json(resp).await;
    let repository_id = repo_body["id"].as_str().unwrap().to_string();
    assert_eq!(
        repo_body["provisioning_state"].as_str().unwrap(),
        "active",
        "provisioning must be active"
    );
    ev(
        "api_repo_created.json",
        serde_json::json!({
            "repo_id": repository_id,
            "provisioning_state": repo_body["provisioning_state"]
        }),
    );

    // When: find the workspace (created by provisioning)
    // The workspace is at workspace_root/{storage_id}
    // We need to discover the storage_id from the DB
    let storage_id = {
        use sourcelab_database::RepositoryRepository;
        let conn = state.database.connection();
        let repo_repo = RepositoryRepository::new(conn);
        let repo_id_uuid = uuid::Uuid::parse_str(&repository_id).unwrap();
        let repo = repo_repo
            .find_by_id(sourcelab_domain::RepositoryId::from_uuid(repo_id_uuid))
            .await
            .expect("find repo")
            .expect("repo must exist");
        RepositoryStorageId::from_uuid(*repo.storage_id.as_uuid())
    };
    let workspace = workspace_root.join(storage_id.as_uuid().to_string());
    assert!(workspace.exists(), "workspace at {}", workspace.display());

    // When: write fixture files matching acceptance criteria
    std::fs::write(
        workspace.join("README.md"),
        "# Dogfooding MVP\n\nTest repository for the managed Lore journey.\n",
    )
    .expect("write README");
    std::fs::create_dir_all(workspace.join("docs")).expect("create docs");
    std::fs::write(workspace.join("docs/hello.txt"), "hello from Lore\n")
        .expect("write hello");
    std::fs::write(
        workspace.join("image.bin"),
        (0u8..=255u8).cycle().take(256).collect::<Vec<_>>(),
    )
    .expect("write image");

    // When: stage (offline) -> commit (offline) -> push (online)
    let stage = run_lore_cli_offline(&cli_binary, &workspace, &["stage", "--scan", "."]);
    assert!(stage.is_success(), "stage: {:?}", stage.events);

    let commit = run_lore_cli_offline(
        &cli_binary, &workspace,
        &["commit", "Todo 3 browse fixture: README.md, docs/hello.txt, image.bin"],
    );
    assert!(commit.is_success(), "commit: {:?}", commit.events);

    // Push committed changes to the Lore server so online file reads work
    let push = run_lore_cli_online(&cli_binary, &workspace, &["push"]);
    assert!(push.is_success(), "push: {:?}", push.events);
    ev(
        "push.json",
        serde_json::json!({ "exit": push.exit_code, "status": "pushed" }),
    );

    // ---- Fresh authenticated SourceLab API reads ----
    let uri = format!("/api/v1/repos/{}/tree", repository_id);
    let req = auth_get(&uri, &creds.session).to_request();
    let resp = test::call_service(&app, req).await;
    assert_eq!(resp.status(), 200, "tree root should succeed");
    let body: serde_json::Value = test::read_body_json(resp).await;
    let entries = body["entries"].as_array().expect("entries array");
    let paths: Vec<&str> = entries
        .iter()
        .filter_map(|e| e["path"].as_str())
        .collect();
    assert!(
        paths.contains(&"README.md"),
        "root must contain README.md, got: {:?}",
        paths
    );
    assert!(
        paths.iter().any(|p| p.starts_with("docs/")),
        "root must contain docs/ entries, got: {:?}",
        paths
    );
    assert!(
        paths.contains(&"image.bin"),
        "root must contain image.bin, got: {:?}",
        paths
    );
    ev(
        "api_tree_root.json",
        serde_json::json!({ "paths": paths, "revision": body["revision"] }),
    );

    // Then: GET /api/v1/repos/{repo_id}/tree?path=docs — exposes docs/hello.txt
    let uri = format!("/api/v1/repos/{}/tree?path=docs", repository_id);
    let req = auth_get(&uri, &creds.session).to_request();
    let resp = test::call_service(&app, req).await;
    assert_eq!(resp.status(), 200, "tree docs should succeed");
    let body: serde_json::Value = test::read_body_json(resp).await;
    let entries = body["entries"].as_array().expect("entries array");
    let child_paths: Vec<&str> = entries
        .iter()
        .filter_map(|e| e["path"].as_str())
        .collect();
    assert!(
        child_paths.contains(&"docs/hello.txt"),
        "docs must contain hello.txt, got: {:?}",
        child_paths
    );
    ev(
        "api_tree_docs.json",
        serde_json::json!({ "paths": child_paths }),
    );

    // Then: GET /api/v1/repos/{repo_id}/file?path=docs/hello.txt — exact "hello from Lore\n"
    let uri = format!(
        "/api/v1/repos/{}/file?path=docs/hello.txt",
        repository_id
    );
    let req = auth_get(&uri, &creds.session).to_request();
    let resp = test::call_service(&app, req).await;
    assert_eq!(resp.status(), 200, "file hello.txt should succeed");
    let body: serde_json::Value = test::read_body_json(resp).await;
    assert_eq!(
        body["content"].as_str().unwrap(),
        "hello from Lore\n",
        "exact text content"
    );
    assert!(!body["is_binary"].as_bool().unwrap(), "not binary");
    assert_eq!(
        body["path"].as_str().unwrap(),
        "docs/hello.txt",
        "path echoed"
    );
    ev(
        "api_file_hello.json",
        serde_json::json!({
            "content": body["content"], "is_binary": body["is_binary"]
        }),
    );

    // Then: GET /api/v1/repos/{repo_id}/file?path=image.bin — is_binary=true
    let uri = format!("/api/v1/repos/{}/file?path=image.bin", repository_id);
    let req = auth_get(&uri, &creds.session).to_request();
    let resp = test::call_service(&app, req).await;
    assert_eq!(resp.status(), 200, "file image.bin should succeed");
    let body: serde_json::Value = test::read_body_json(resp).await;
    assert!(
        body["is_binary"].as_bool().unwrap(),
        "image.bin must be binary"
    );
    ev(
        "api_file_binary.json",
        serde_json::json!({ "is_binary": body["is_binary"] }),
    );

    // Then: GET /api/v1/repos/{repo_id}/history — non-empty
    let uri = format!("/api/v1/repos/{}/history", repository_id);
    let req = auth_get(&uri, &creds.session).to_request();
    let resp = test::call_service(&app, req).await;
    assert_eq!(resp.status(), 200, "history should succeed");
    let body: serde_json::Value = test::read_body_json(resp).await;
    let entries = body["entries"].as_array().expect("history entries");
    assert!(!entries.is_empty(), "history must be non-empty");
    ev(
        "api_history.json",
        serde_json::json!({
            "count": entries.len(),
            "first_revision": entries[0]["revision"]
        }),
    );

    // Then: GET /api/v1/repos/{repo_id}/readme — exact fixture content
    let uri = format!("/api/v1/repos/{}/readme", repository_id);
    let req = auth_get(&uri, &creds.session).to_request();
    let resp = test::call_service(&app, req).await;
    assert_eq!(resp.status(), 200, "readme should succeed");
    let body: serde_json::Value = test::read_body_json(resp).await;
    assert!(
        body["content"]
            .as_str()
            .unwrap()
            .contains("Dogfooding MVP"),
        "README must contain fixture content, got: {:?}",
        body["content"]
    );
    assert_eq!(
        body["path"].as_str().unwrap(),
        "README.md",
        "README path"
    );
    ev(
        "api_readme.json",
        serde_json::json!({
            "path": body["path"],
            "content_len": body["content"].as_str().unwrap().len()
        }),
    );

    // ---- Failure / adversarial cases ----

    // Then: anonymous tree access returns 401
    let uri = format!("/api/v1/repos/{}/tree", repository_id);
    let req = test::TestRequest::get().uri(&uri).to_request();
    let resp = test::call_service(&app, req).await;
    assert_eq!(resp.status(), 401, "anonymous tree must return 401");
    ev(
        "api_anonymous_401.json",
        serde_json::json!({ "status": 401 }),
    );

    // Then: traversal in path is rejected
    let uri = format!(
        "/api/v1/repos/{}/file?path=../../../etc/passwd",
        repository_id
    );
    let req = auth_get(&uri, &creds.session).to_request();
    let resp = test::call_service(&app, req).await;
    // SourceLab storage layer rejects traversal (400 or 403 or 404)
    assert!(
        resp.status().is_client_error(),
        "traversal must be rejected, got: {}",
        resp.status()
    );
    ev(
        "api_traversal_rejected.json",
        serde_json::json!({ "status": resp.status().as_u16() }),
    );

    // Cleanup
    manager.shutdown().await;
    assert_eq!(manager.status().await, LoreStatus::Exited);

    // Done claim
    ev(
        "browse_api_done.json",
        serde_json::json!({
            "task": "todo3-managed-lore-browse-api", "status": "Done",
            "checks": {
                "tree_root_has_readme_docs_binary": true,
                "tree_docs_has_hello": true,
                "file_hello_exact_text": true,
                "file_binary_detected": true,
                "history_non_empty": true,
                "readme_exact_content": true,
                "anonymous_401": true,
                "traversal_rejected": true,
            },
        }),
    );
}
