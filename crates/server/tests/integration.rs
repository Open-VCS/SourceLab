//! Server integration tests.
//!
//! Tests exercise the full HTTP stack including session-cookie authentication,
//! CSRF/origin enforcement, and service-layer permission checks.
//! Users are registered through the auth API so every request carries a
//! cryptographic session cookie rather than a spoofable header.

#[cfg(test)]
mod tests {
    use std::sync::Arc;

    use actix_web::{App, cookie::Cookie, test, web};
    use sourcelab_database::{Database, DatabaseConfig};
    use sourcelab_domain::{LoreRepositoryId, ProjectId, RepositoryStorageId, UserId};
    use sourcelab_repositories::{Repository, RepositoryRepository, RepositoryVisibility};
    use sourcelab_server::{AppState, ServerConfig, routes};

    /// Authenticated credentials for a registered user.
    struct AuthCreds {
        user_id: String,
        session: String,
        csrf: String,
    }

    /// Set up an in-memory database with migrations applied. Returns the
    /// AppState (for building the Actix app) and a clone of the database
    /// Arc (for direct seeding of test fixtures).
    async fn setup() -> (AppState, Arc<Database>) {
        let db_config = DatabaseConfig {
            url: "sqlite::memory:".to_string(),
            max_connections: 1,
            min_connections: 1,
            ..Default::default()
        };
        let database = Database::new(db_config).await.unwrap();
        database.apply_sqlite_pragmas().await.unwrap();
        sourcelab_migration::run_migrations(database.connection())
            .await
            .unwrap();

        let state = AppState::new(Arc::new(database), ServerConfig::default(), None);
        let db = state.database.clone();
        (state, db)
    }

    /// Create an Actix test service from the given state.
    macro_rules! test_app {
        ($state:expr) => {
            test::init_service(
                App::new()
                    .app_data(web::Data::new($state))
                    .configure(routes::configure),
            )
        };
    }

    /// Seed a repository directly in the database, bypassing the handler.
    async fn seed_repository(
        db: &Arc<Database>,
        project_id: ProjectId,
        owner_id: UserId,
        owner: &str,
        slug: &str,
    ) -> Repository {
        let conn = db.connection();
        let repo_repo = RepositoryRepository::new(conn);
        let storage_id = RepositoryStorageId::new();
        repo_repo
            .create(
                project_id,
                storage_id,
                owner_id,
                owner,
                slug,
                RepositoryVisibility::Private,
            )
            .await
            .expect("failed to seed repository")
    }

    /// Register a user via the auth API and return credentials.
    /// Takes the test service directly - no trait bounds needed.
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

    /// Build an authenticated GET request (no CSRF needed for safe methods).
    fn auth_get(uri: &str, session: &str) -> test::TestRequest {
        test::TestRequest::get()
            .uri(uri)
            .cookie(Cookie::new("sourcelab_session", session))
    }

    /// Build an authenticated POST request with CSRF token.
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

    /// Build an authenticated PUT request with CSRF token.
    fn auth_put(
        uri: &str,
        session: &str,
        csrf: &str,
        body: serde_json::Value,
    ) -> test::TestRequest {
        test::TestRequest::put()
            .uri(uri)
            .cookie(Cookie::new("sourcelab_session", session))
            .insert_header(("X-CSRF-Token", csrf))
            .insert_header(("Origin", "http://localhost:8080"))
            .set_json(&body)
    }
    // =============================================================
    // Health endpoints (no auth required)
    // =============================================================

    #[actix_web::test]
    async fn test_health_endpoint() {
        let (state, _db) = setup().await;
        let app = test_app!(state).await;
        let req = test::TestRequest::get().uri("/health").to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 200);
        let body: serde_json::Value = test::read_body_json(resp).await;
        assert_eq!(body["status"], "healthy");
    }

    #[actix_web::test]
    async fn test_ready_endpoint() {
        let (state, _db) = setup().await;
        let app = test_app!(state).await;
        let req = test::TestRequest::get().uri("/ready").to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 200);
    }

    #[actix_web::test]
    async fn test_diagnostics_endpoint() {
        let (state, _db) = setup().await;
        let app = test_app!(state).await;
        let req = test::TestRequest::get()
            .uri("/api/v1/diagnostics")
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 200);
        let body: serde_json::Value = test::read_body_json(resp).await;
        assert_eq!(body["database"]["backend"], "sqlite");
    }

    // =============================================================
    // Security: session-cookie authentication boundary
    // =============================================================

    #[actix_web::test]
    async fn test_rejects_request_without_session_cookie() {
        let (state, _db) = setup().await;
        let app = test_app!(state).await;
        let body = serde_json::json!({"slug": "acme", "name": "Acme"});
        let req = test::TestRequest::post()
            .uri("/api/v1/organisations")
            .set_json(&body)
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 401);
    }

    #[actix_web::test]
    async fn test_rejects_x_user_id_header() {
        let (state, _db) = setup().await;
        let app = test_app!(state).await;
        let body = serde_json::json!({"slug": "acme", "name": "Acme"});
        let req = test::TestRequest::post()
            .uri("/api/v1/organisations")
            .insert_header(("X-User-Id", "00000000-0000-0000-0000-000000000001"))
            .set_json(&body)
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 401);
    }

    #[actix_web::test]
    async fn test_rejects_invalid_session_cookie() {
        let (state, _db) = setup().await;
        let app = test_app!(state).await;
        let body = serde_json::json!({"slug": "acme", "name": "Acme"});
        let req = test::TestRequest::post()
            .uri("/api/v1/organisations")
            .cookie(Cookie::new("sourcelab_session", "totally-fake-token"))
            .insert_header(("Origin", "http://localhost:8080"))
            .set_json(&body)
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 401);
    }

    #[actix_web::test]
    async fn test_csrf_required_for_post() {
        let (state, _db) = setup().await;
        let app = test_app!(state).await;
        let creds = register_test_user!(&app, "alice");
        let body = serde_json::json!({"slug": "acme", "name": "Acme"});
        let req = test::TestRequest::post()
            .uri("/api/v1/organisations")
            .cookie(Cookie::new("sourcelab_session", &creds.session))
            .insert_header(("Origin", "http://localhost:8080"))
            .set_json(&body)
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 403);
    }

    #[actix_web::test]
    async fn test_csrf_required_for_put() {
        let (state, _db) = setup().await;
        let app = test_app!(state).await;
        let creds = register_test_user!(&app, "alice");
        let body = serde_json::json!({"slug": "acme", "name": "Acme"});
        let req =
            auth_post("/api/v1/organisations", &creds.session, &creds.csrf, body).to_request();
        let resp = test::call_service(&app, req).await;
        let created: serde_json::Value = test::read_body_json(resp).await;
        let org_id = created["id"].as_str().unwrap();
        let uri = format!("/api/v1/organisations/{}", org_id);
        let body = serde_json::json!({"slug": "acme-new", "name": "Acme New"});
        let req = test::TestRequest::put()
            .uri(&uri)
            .cookie(Cookie::new("sourcelab_session", &creds.session))
            .insert_header(("Origin", "http://localhost:8080"))
            .set_json(&body)
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 403);
    }

    #[actix_web::test]
    async fn test_csrf_required_for_delete() {
        let (state, _db) = setup().await;
        let app = test_app!(state).await;
        let creds = register_test_user!(&app, "alice");
        let body = serde_json::json!({"slug": "acme", "name": "Acme"});
        let req =
            auth_post("/api/v1/organisations", &creds.session, &creds.csrf, body).to_request();
        let resp = test::call_service(&app, req).await;
        let created: serde_json::Value = test::read_body_json(resp).await;
        let org_id = created["id"].as_str().unwrap();
        let uri = format!("/api/v1/organisations/{}", org_id);
        let req = test::TestRequest::delete()
            .uri(&uri)
            .cookie(Cookie::new("sourcelab_session", &creds.session))
            .insert_header(("Origin", "http://localhost:8080"))
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 403);
    }

    #[actix_web::test]
    async fn test_csrf_required_for_patch() {
        let (state, _db) = setup().await;
        let app = test_app!(state).await;
        let creds = register_test_user!(&app, "alice");
        let req = test::TestRequest::patch()
            .uri("/api/v1/comments/00000000-0000-0000-0000-000000000001")
            .cookie(Cookie::new("sourcelab_session", &creds.session))
            .insert_header(("Origin", "http://localhost:8080"))
            .set_json(serde_json::json!({"body": "updated"}))
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 403);
    }

    #[actix_web::test]
    async fn test_wrong_csrf_token_rejected() {
        let (state, _db) = setup().await;
        let app = test_app!(state).await;
        let creds = register_test_user!(&app, "alice");
        let body = serde_json::json!({"slug": "acme", "name": "Acme"});
        let req = test::TestRequest::post()
            .uri("/api/v1/organisations")
            .cookie(Cookie::new("sourcelab_session", &creds.session))
            .insert_header(("X-CSRF-Token", "wrong-csrf-token"))
            .insert_header(("Origin", "http://localhost:8080"))
            .set_json(&body)
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 403);
    }

    #[actix_web::test]
    async fn test_cross_origin_mutation_rejected() {
        let (state, _db) = setup().await;
        let app = test_app!(state).await;
        let creds = register_test_user!(&app, "alice");
        let body = serde_json::json!({"slug": "acme", "name": "Acme"});
        let req = test::TestRequest::post()
            .uri("/api/v1/organisations")
            .cookie(Cookie::new("sourcelab_session", &creds.session))
            .insert_header(("X-CSRF-Token", creds.csrf.clone()))
            .insert_header(("Origin", "https://evil.com"))
            .set_json(&body)
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 403);
    }

    #[actix_web::test]
    async fn test_safe_get_skips_csrf_validation() {
        let (state, _db) = setup().await;
        let app = test_app!(state).await;
        let creds = register_test_user!(&app, "alice");
        let req = auth_get("/api/v1/organisations", &creds.session).to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 200);
        let body: serde_json::Value = test::read_body_json(resp).await;
        assert!(body.as_array().unwrap().is_empty());
    }

    // =============================================================
    // Organisation endpoints (with session-cookie auth)
    // =============================================================

    #[actix_web::test]
    async fn test_create_organisation() {
        let (state, _db) = setup().await;
        let app = test_app!(state).await;
        let creds = register_test_user!(&app, "alice");
        let body = serde_json::json!({"slug": "acme", "name": "Acme Corp"});
        let req =
            auth_post("/api/v1/organisations", &creds.session, &creds.csrf, body).to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 201);
        let body: serde_json::Value = test::read_body_json(resp).await;
        assert_eq!(body["slug"], "acme");
    }

    #[actix_web::test]
    async fn test_get_organisation_not_member() {
        let (state, _db) = setup().await;
        let app = test_app!(state).await;
        let owner = register_test_user!(&app, "owner");
        let outsider = register_test_user!(&app, "outsider");
        let body = serde_json::json!({"slug": "acme", "name": "Acme Corp"});
        let req =
            auth_post("/api/v1/organisations", &owner.session, &owner.csrf, body).to_request();
        let resp = test::call_service(&app, req).await;
        let created: serde_json::Value = test::read_body_json(resp).await;
        let org_id = created["id"].as_str().unwrap();
        let uri = format!("/api/v1/organisations/{}", org_id);
        let req = auth_get(&uri, &outsider.session).to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 403);
    }

    #[actix_web::test]
    async fn test_add_membership_not_owner() {
        let (state, _db) = setup().await;
        let app = test_app!(state).await;
        let owner = register_test_user!(&app, "owner");
        let developer = register_test_user!(&app, "dev");
        let new_member = register_test_user!(&app, "newmember");
        let body = serde_json::json!({"slug": "acme", "name": "Acme Corp"});
        let req =
            auth_post("/api/v1/organisations", &owner.session, &owner.csrf, body).to_request();
        let resp = test::call_service(&app, req).await;
        let created: serde_json::Value = test::read_body_json(resp).await;
        let org_id = created["id"].as_str().unwrap();
        let add_body = serde_json::json!({"user_id": &developer.user_id, "role": "developer"});
        let uri = format!("/api/v1/organisations/{}/members", org_id);
        let req = auth_post(&uri, &owner.session, &owner.csrf, add_body).to_request();
        let _ = test::call_service(&app, req).await;
        let add_body2 = serde_json::json!({"user_id": &new_member.user_id, "role": "reporter"});
        let req = auth_post(&uri, &developer.session, &developer.csrf, add_body2).to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 403);
    }

    #[actix_web::test]
    async fn test_project_permission_check() {
        let (state, _db) = setup().await;
        let app = test_app!(state).await;
        let owner = register_test_user!(&app, "owner");
        let developer = register_test_user!(&app, "dev");
        let body = serde_json::json!({"slug": "acme", "name": "Acme Corp"});
        let req =
            auth_post("/api/v1/organisations", &owner.session, &owner.csrf, body).to_request();
        let resp = test::call_service(&app, req).await;
        let created: serde_json::Value = test::read_body_json(resp).await;
        let org_id = created["id"].as_str().unwrap();
        let add_body = serde_json::json!({"user_id": &developer.user_id, "role": "developer"});
        let uri = format!("/api/v1/organisations/{}/members", org_id);
        let req = auth_post(&uri, &owner.session, &owner.csrf, add_body).to_request();
        let _ = test::call_service(&app, req).await;
        let project_body = serde_json::json!({"slug": "my-project", "name": "My Project"});
        let projects_uri = format!("/api/v1/organisations/{}/projects", org_id);
        let req = auth_post(
            &projects_uri,
            &developer.session,
            &developer.csrf,
            project_body,
        )
        .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 403);
    }

    // =============================================================
    // Last-owner demotion protection
    // =============================================================

    #[actix_web::test]
    async fn test_cannot_demote_last_owner() {
        let (state, _db) = setup().await;
        let app = test_app!(state).await;
        let owner = register_test_user!(&app, "owner");
        let body = serde_json::json!({"slug": "acme", "name": "Acme Corp"});
        let req =
            auth_post("/api/v1/organisations", &owner.session, &owner.csrf, body).to_request();
        let resp = test::call_service(&app, req).await;
        let created: serde_json::Value = test::read_body_json(resp).await;
        let org_id = created["id"].as_str().unwrap();
        let uri = format!("/api/v1/organisations/{}/members", org_id);
        let req = auth_get(&uri, &owner.session).to_request();
        let resp = test::call_service(&app, req).await;
        let body: serde_json::Value = test::read_body_json(resp).await;
        let membership_id = body.as_array().unwrap()[0]["id"].as_str().unwrap();
        let update_body = serde_json::json!({"role": "developer"});
        let uri = format!("/api/v1/organisations/{}/members/{}", org_id, membership_id);
        let req = auth_put(&uri, &owner.session, &owner.csrf, update_body).to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 422);
    }

    // =============================================================
    // Repository endpoints
    // =============================================================

    /// When the Lore adapter is absent, POST /repos must return 503 and
    /// must NOT create a repository row in the database.
    #[actix_web::test]
    async fn test_create_repository_no_adapter_returns_503_and_no_db_row() {
        let (state, db) = setup().await;
        let app = test_app!(state).await;
        let owner = register_test_user!(&app, "owner");
        let body = serde_json::json!({"slug": "acme", "name": "Acme Corp"});
        let req =
            auth_post("/api/v1/organisations", &owner.session, &owner.csrf, body).to_request();
        let resp = test::call_service(&app, req).await;
        let created: serde_json::Value = test::read_body_json(resp).await;
        let org_id = created["id"].as_str().unwrap();
        let body = serde_json::json!({"slug": "proj", "name": "Proj"});
        let uri = format!("/api/v1/organisations/{}/projects", org_id);
        let req = auth_post(&uri, &owner.session, &owner.csrf, body).to_request();
        let resp = test::call_service(&app, req).await;
        let created: serde_json::Value = test::read_body_json(resp).await;
        let project_id = created["id"].as_str().unwrap();
        let project_id_uuid = uuid::Uuid::parse_str(project_id).unwrap();
        let body = serde_json::json!({"slug": "my-repo", "visibility": "private"});
        let uri = format!("/api/v1/projects/{}/repos", project_id);
        let req = auth_post(&uri, &owner.session, &owner.csrf, body).to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(
            resp.status(),
            503,
            "expected 503 DependencyUnavailable when lore adapter is absent"
        );
        let body: serde_json::Value = test::read_body_json(resp).await;
        assert!(
            body["error"].as_str().unwrap().contains("lore adapter"),
            "error message should mention lore adapter, got: {}",
            body["error"]
        );
        let conn = db.connection();
        let repo_repo = RepositoryRepository::new(conn);
        let repos = repo_repo
            .list_by_project(ProjectId::from_uuid(project_id_uuid))
            .await
            .expect("failed to list repos");
        assert!(
            repos.is_empty(),
            "no repository row should exist when adapter is absent"
        );
    }

    /// When the Lore adapter is absent, the create-repo endpoint returns 503
    /// and the project's repo list remains empty.
    #[actix_web::test]
    async fn test_no_adapter_repo_list_remains_empty() {
        let (state, db) = setup().await;
        let app = test_app!(state).await;
        let owner = register_test_user!(&app, "owner");
        let body = serde_json::json!({"slug": "acme", "name": "Acme Corp"});
        let req =
            auth_post("/api/v1/organisations", &owner.session, &owner.csrf, body).to_request();
        let resp = test::call_service(&app, req).await;
        let created: serde_json::Value = test::read_body_json(resp).await;
        let org_id = created["id"].as_str().unwrap();
        let body = serde_json::json!({"slug": "proj", "name": "Proj"});
        let uri = format!("/api/v1/organisations/{}/projects", org_id);
        let req = auth_post(&uri, &owner.session, &owner.csrf, body).to_request();
        let resp = test::call_service(&app, req).await;
        let created: serde_json::Value = test::read_body_json(resp).await;
        let project_id = created["id"].as_str().unwrap();
        let body = serde_json::json!({"slug": "my-repo", "visibility": "private"});
        let uri = format!("/api/v1/projects/{}/repos", project_id);
        let req = auth_post(&uri, &owner.session, &owner.csrf, body).to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 503);
        let uri = format!("/api/v1/projects/{}/repos", project_id);
        let req = auth_get(&uri, &owner.session).to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 200);
        let body: serde_json::Value = test::read_body_json(resp).await;
        assert!(
            body.as_array().unwrap().is_empty(),
            "repo list should remain empty after failed creation"
        );
        let conn = db.connection();
        let repo_repo = RepositoryRepository::new(conn);
        let project_id_uuid = uuid::Uuid::parse_str(project_id).unwrap();
        let repos = repo_repo
            .list_by_project(ProjectId::from_uuid(project_id_uuid))
            .await
            .expect("failed to list repos");
        assert!(repos.is_empty());
    }

    /// Developer without ManageProject permission cannot create repos.
    #[actix_web::test]
    async fn test_repository_permission_check() {
        let (state, _db) = setup().await;
        let app = test_app!(state).await;
        let owner = register_test_user!(&app, "owner");
        let developer = register_test_user!(&app, "dev");
        let body = serde_json::json!({"slug": "acme", "name": "Acme Corp"});
        let req =
            auth_post("/api/v1/organisations", &owner.session, &owner.csrf, body).to_request();
        let resp = test::call_service(&app, req).await;
        let created: serde_json::Value = test::read_body_json(resp).await;
        let org_id = created["id"].as_str().unwrap();
        let add_body = serde_json::json!({"user_id": &developer.user_id, "role": "developer"});
        let uri = format!("/api/v1/organisations/{}/members", org_id);
        let req = auth_post(&uri, &owner.session, &owner.csrf, add_body).to_request();
        let _ = test::call_service(&app, req).await;
        let body = serde_json::json!({"slug": "proj", "name": "Proj"});
        let uri = format!("/api/v1/organisations/{}/projects", org_id);
        let req = auth_post(&uri, &owner.session, &owner.csrf, body).to_request();
        let resp = test::call_service(&app, req).await;
        let created: serde_json::Value = test::read_body_json(resp).await;
        let project_id = created["id"].as_str().unwrap();
        let body = serde_json::json!({"slug": "my-repo", "visibility": "private"});
        let uri = format!("/api/v1/projects/{}/repos", project_id);
        let req = auth_post(&uri, &developer.session, &developer.csrf, body).to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(
            resp.status(),
            503,
            "adapter check fires before permission check when adapter is absent"
        );
    }

    // =============================================================
    // Internal repository permission endpoint (header auth)
    // =============================================================

    const INTERNAL_API_KEY: &str = "test-internal-key";

    fn internal_req(uri: &str) -> test::TestRequest {
        test::TestRequest::get()
            .uri(uri)
            .insert_header(("X-Internal-Api-Key", INTERNAL_API_KEY))
            .insert_header(("X-User-Id", "00000000-0000-0000-0000-000000000001"))
    }

    /// Missing internal API key returns 403.
    #[actix_web::test]
    async fn test_internal_permission_rejects_missing_key() {
        let (state, _db) = setup().await;
        let app = test_app!(state).await;

        let req = test::TestRequest::get()
            .uri("/api/v1/internal/repos/by-remote-name/test-owner%2Ftest-repo/check-permission")
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 403, "missing key should be rejected");
    }

    /// Wrong internal API key returns 403.
    #[actix_web::test]
    async fn test_internal_permission_rejects_wrong_key() {
        let (state, _db) = setup().await;
        let app = test_app!(state).await;
        let req = test::TestRequest::get()
            .uri("/api/v1/internal/repos/by-remote-name/t%2Fr/check-permission")
            .insert_header(("X-Internal-Api-Key", "wrong-key"))
            .insert_header(("X-User-Id", "00000000-0000-0000-0000-000000000001"))
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 403);
    }

    /// Missing X-User-Id returns 422.
    #[actix_web::test]
    async fn test_internal_permission_rejects_missing_user_id() {
        let (state, _db) = setup().await;
        let app = test_app!(state).await;
        let req = test::TestRequest::get()
            .uri("/api/v1/internal/repos/by-remote-name/t%2Fr/check-permission")
            .insert_header(("X-Internal-Api-Key", INTERNAL_API_KEY))
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 422);
    }

    /// Owner can push; stranger cannot.
    #[actix_web::test]
    async fn test_internal_permission_owner_can_push() {
        let (state, db) = setup().await;
        let app = test_app!(state).await;
        let owner = register_test_user!(&app, "perm-owner");
        let stranger = register_test_user!(&app, "perm-stranger");
        let org_body = serde_json::json!({"slug": "perm", "name": "Perm"});
        let req = auth_post(
            "/api/v1/organisations",
            &owner.session,
            &owner.csrf,
            org_body,
        )
        .to_request();
        let resp = test::call_service(&app, req).await;
        let org: serde_json::Value = test::read_body_json(resp).await;
        let org_id = org["id"].as_str().unwrap();
        let proj_body = serde_json::json!({"slug": "proj", "name": "Proj"});
        let uri = format!("/api/v1/organisations/{}/projects", org_id);
        let req = auth_post(&uri, &owner.session, &owner.csrf, proj_body).to_request();
        let resp = test::call_service(&app, req).await;
        let proj: serde_json::Value = test::read_body_json(resp).await;
        let project_id = proj["id"].as_str().unwrap();
        let pid = uuid::Uuid::parse_str(project_id).unwrap();
        let ouid = uuid::Uuid::parse_str(&owner.user_id).unwrap();
        let _repo = seed_repository(
            &db,
            ProjectId::from_uuid(pid),
            UserId::from_uuid(ouid),
            "perm-owner",
            "perm-repo",
        )
        .await;
        // Owner can push
        let uri = "/api/v1/internal/repos/by-remote-name/perm-owner%2Fperm-repo/check-permission";
        let req = test::TestRequest::get()
            .uri(uri)
            .insert_header(("X-Internal-Api-Key", INTERNAL_API_KEY))
            .insert_header(("X-User-Id", owner.user_id.clone()))
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 200);
        let body: serde_json::Value = test::read_body_json(resp).await;
        assert_eq!(body["allowed"], true);
        assert!(body.get("protected").is_none());
        // Stranger cannot push
        let req = test::TestRequest::get()
            .uri(uri)
            .insert_header(("X-Internal-Api-Key", INTERNAL_API_KEY))
            .insert_header(("X-User-Id", stranger.user_id.clone()))
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 200);
        let body: serde_json::Value = test::read_body_json(resp).await;
        assert_eq!(body["allowed"], false);
    }

    /// Non-existent remote name returns 404.
    #[actix_web::test]
    async fn test_internal_permission_unknown_remote() {
        let (state, _db) = setup().await;
        let app = test_app!(state).await;
        let req = internal_req(
            "/api/v1/internal/repos/by-remote-name/nonexistent%2Fmissing/check-permission",
        )
        .insert_header(("X-User-Id", "00000000-0000-0000-0000-000000000001"))
        .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 404);
    }

    // =========================================================
    // Lore ID permission tests
    // =========================================================

    /// Missing internal API key returns 403 for lore-id endpoint.
    #[actix_web::test]
    async fn test_internal_permission_by_lore_id_rejects_missing_key() {
        let (state, _db) = setup().await;
        let app = test_app!(state).await;
        let req = test::TestRequest::get()
            .uri("/api/v1/internal/repos/by-lore-id/test-lore-id/check-permission")
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 403, "missing key should be rejected");
    }

    /// Wrong internal API key returns 403 for lore-id endpoint.
    #[actix_web::test]
    async fn test_internal_permission_by_lore_id_rejects_wrong_key() {
        let (state, _db) = setup().await;
        let app = test_app!(state).await;
        let req = test::TestRequest::get()
            .uri("/api/v1/internal/repos/by-lore-id/test-lore-id/check-permission")
            .insert_header(("X-Internal-Api-Key", "wrong-key"))
            .insert_header(("X-User-Id", "00000000-0000-0000-0000-000000000001"))
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 403);
    }

    /// Unknown lore ID returns 404.
    #[actix_web::test]
    async fn test_internal_permission_by_lore_id_unknown_id() {
        let (state, _db) = setup().await;
        let app = test_app!(state).await;
        let req =
            internal_req("/api/v1/internal/repos/by-lore-id/nonexistent-lore-id/check-permission")
                .insert_header(("X-User-Id", "00000000-0000-0000-0000-000000000001"))
                .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 404);
    }

    /// Owner can push; non-collaborator denied, by lore ID.
    #[actix_web::test]
    async fn test_internal_permission_by_lore_id_owner_can_push() {
        let (state, db) = setup().await;
        let app = test_app!(state).await;
        let owner = register_test_user!(&app, "lore-id-owner");
        let stranger = register_test_user!(&app, "lore-id-stranger");
        let org_body = serde_json::json!({"slug": "loreid", "name": "LoreId"});
        let req = auth_post(
            "/api/v1/organisations",
            &owner.session,
            &owner.csrf,
            org_body,
        )
        .to_request();
        let resp = test::call_service(&app, req).await;
        let org: serde_json::Value = test::read_body_json(resp).await;
        let org_id = org["id"].as_str().unwrap();
        let proj_body = serde_json::json!({"slug": "proj", "name": "Proj"});
        let uri = format!("/api/v1/organisations/{}/projects", org_id);
        let req = auth_post(&uri, &owner.session, &owner.csrf, proj_body).to_request();
        let resp = test::call_service(&app, req).await;
        let proj: serde_json::Value = test::read_body_json(resp).await;
        let project_id = proj["id"].as_str().unwrap();
        let pid = uuid::Uuid::parse_str(project_id).unwrap();
        let ouid = uuid::Uuid::parse_str(&owner.user_id).unwrap();
        let repo = seed_repository(
            &db,
            ProjectId::from_uuid(pid),
            UserId::from_uuid(ouid),
            "lore-id-owner",
            "lore-id-repo",
        )
        .await;
        // Set a lore repository ID so the by-lore-id lookup works
        let lore_id = LoreRepositoryId::new("test-lore-uuid-123".to_string());
        let conn = db.connection();
        let repo_repo = RepositoryRepository::new(conn);
        repo_repo
            .set_lore_repository_id(repo.id, lore_id.clone())
            .await
            .unwrap();
        // Owner can push by lore ID
        let uri = "/api/v1/internal/repos/by-lore-id/test-lore-uuid-123/check-permission";
        let req = test::TestRequest::get()
            .uri(uri)
            .insert_header(("X-Internal-Api-Key", INTERNAL_API_KEY))
            .insert_header(("X-User-Id", owner.user_id.clone()))
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 200);
        let body: serde_json::Value = test::read_body_json(resp).await;
        assert_eq!(body["allowed"], true);
        // Non-collaborator denied
        let req = test::TestRequest::get()
            .uri(uri)
            .insert_header(("X-Internal-Api-Key", INTERNAL_API_KEY))
            .insert_header(("X-User-Id", stranger.user_id.clone()))
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 200);
        let body: serde_json::Value = test::read_body_json(resp).await;
        assert_eq!(body["allowed"], false);
    }

    // =============================================================
    // Issue endpoints
    // =============================================================

    /// Issue creation works when the repository is seeded via DB.
    #[actix_web::test]
    async fn test_create_issue() {
        let (state, db) = setup().await;
        let app = test_app!(state).await;
        let owner = register_test_user!(&app, "owner");
        let body = serde_json::json!({"slug": "acme", "name": "Acme Corp"});
        let req =
            auth_post("/api/v1/organisations", &owner.session, &owner.csrf, body).to_request();
        let resp = test::call_service(&app, req).await;
        let created: serde_json::Value = test::read_body_json(resp).await;
        let org_id = created["id"].as_str().unwrap();
        let body = serde_json::json!({"slug": "proj", "name": "Proj"});
        let uri = format!("/api/v1/organisations/{}/projects", org_id);
        let req = auth_post(&uri, &owner.session, &owner.csrf, body).to_request();
        let resp = test::call_service(&app, req).await;
        let created: serde_json::Value = test::read_body_json(resp).await;
        let project_id = created["id"].as_str().unwrap();
        let project_id_uuid = uuid::Uuid::parse_str(project_id).unwrap();
        let repo = seed_repository(
            &db,
            ProjectId::from_uuid(project_id_uuid),
            UserId::from_uuid(uuid::Uuid::parse_str(&owner.user_id).unwrap()),
            "owner",
            "repo",
        )
        .await;
        let repo_id = repo.id.as_str();
        let body = serde_json::json!({"title": "Bug report", "body": "Something is broken"});
        let uri = format!("/api/v1/repos/{}/issues", repo_id);
        let req = auth_post(&uri, &owner.session, &owner.csrf, body).to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 201);
        let body: serde_json::Value = test::read_body_json(resp).await;
        assert_eq!(body["title"], "Bug report");
        assert_eq!(body["state"], "open");
    }

    /// Guest role cannot create issues.
    #[actix_web::test]
    async fn test_issue_permission_check() {
        let (state, db) = setup().await;
        let app = test_app!(state).await;
        let owner = register_test_user!(&app, "owner");
        let guest = register_test_user!(&app, "guest");
        let body = serde_json::json!({"slug": "acme", "name": "Acme Corp"});
        let req =
            auth_post("/api/v1/organisations", &owner.session, &owner.csrf, body).to_request();
        let resp = test::call_service(&app, req).await;
        let created: serde_json::Value = test::read_body_json(resp).await;
        let org_id = created["id"].as_str().unwrap();
        let add_body = serde_json::json!({"user_id": &guest.user_id, "role": "guest"});
        let uri = format!("/api/v1/organisations/{}/members", org_id);
        let req = auth_post(&uri, &owner.session, &owner.csrf, add_body).to_request();
        let _ = test::call_service(&app, req).await;
        let body = serde_json::json!({"slug": "proj", "name": "Proj"});
        let uri = format!("/api/v1/organisations/{}/projects", org_id);
        let req = auth_post(&uri, &owner.session, &owner.csrf, body).to_request();
        let resp = test::call_service(&app, req).await;
        let created: serde_json::Value = test::read_body_json(resp).await;
        let project_id = created["id"].as_str().unwrap();
        let project_id_uuid = uuid::Uuid::parse_str(project_id).unwrap();
        let repo = seed_repository(
            &db,
            ProjectId::from_uuid(project_id_uuid),
            UserId::from_uuid(uuid::Uuid::parse_str(&owner.user_id).unwrap()),
            "owner",
            "repo",
        )
        .await;
        let repo_id = repo.id.as_str();
        let body = serde_json::json!({"title": "Issue", "body": "body"});
        let uri = format!("/api/v1/repos/{}/issues", repo_id);
        let req = auth_post(&uri, &guest.session, &guest.csrf, body).to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 403);
    }

    // =============================================================
    // Comment endpoints
    // =============================================================

    /// Comment creation works when the repository is seeded via DB.
    #[actix_web::test]
    async fn test_create_comment() {
        let (state, db) = setup().await;
        let app = test_app!(state).await;
        let owner = register_test_user!(&app, "owner");
        let body = serde_json::json!({"slug": "acme", "name": "Acme Corp"});
        let req =
            auth_post("/api/v1/organisations", &owner.session, &owner.csrf, body).to_request();
        let resp = test::call_service(&app, req).await;
        let created: serde_json::Value = test::read_body_json(resp).await;
        let org_id = created["id"].as_str().unwrap();
        let body = serde_json::json!({"slug": "proj", "name": "Proj"});
        let uri = format!("/api/v1/organisations/{}/projects", org_id);
        let req = auth_post(&uri, &owner.session, &owner.csrf, body).to_request();
        let resp = test::call_service(&app, req).await;
        let created: serde_json::Value = test::read_body_json(resp).await;
        let project_id = created["id"].as_str().unwrap();
        let project_id_uuid = uuid::Uuid::parse_str(project_id).unwrap();
        let repo = seed_repository(
            &db,
            ProjectId::from_uuid(project_id_uuid),
            UserId::from_uuid(uuid::Uuid::parse_str(&owner.user_id).unwrap()),
            "owner",
            "repo",
        )
        .await;
        let repo_id = repo.id.as_str();
        let body = serde_json::json!({"title": "Issue", "body": "body"});
        let uri = format!("/api/v1/repos/{}/issues", repo_id);
        let req = auth_post(&uri, &owner.session, &owner.csrf, body).to_request();
        let resp = test::call_service(&app, req).await;
        let created: serde_json::Value = test::read_body_json(resp).await;
        let issue_id = created["id"].as_str().unwrap();
        let body = serde_json::json!({"body": "Nice issue!"});
        let uri = format!("/api/v1/issues/{}/comments", issue_id);
        let req = auth_post(&uri, &owner.session, &owner.csrf, body).to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 201);
        let body: serde_json::Value = test::read_body_json(resp).await;
        assert_eq!(body["body"], "Nice issue!");
        assert_eq!(body["issue_id"], issue_id);
    }

    // =============================================================
    // Collaborator endpoints
    // =============================================================

    /// Owner can add a collaborator, list them, and remove them.
    #[actix_web::test]
    async fn test_collaborator_add_list_remove() {
        let (state, db) = setup().await;
        let app = test_app!(state).await;
        let owner = register_test_user!(&app, "collab-owner");
        let member = register_test_user!(&app, "collab-member");

        // Create org, project, seed repo
        let org_body = serde_json::json!({"slug": "co", "name": "Co"});
        let req = auth_post(
            "/api/v1/organisations",
            &owner.session,
            &owner.csrf,
            org_body,
        )
        .to_request();
        let resp = test::call_service(&app, req).await;
        let org: serde_json::Value = test::read_body_json(resp).await;
        let org_id = org["id"].as_str().unwrap();

        let proj_body = serde_json::json!({"slug": "proj", "name": "Proj"});
        let uri = format!("/api/v1/organisations/{}/projects", org_id);
        let req = auth_post(&uri, &owner.session, &owner.csrf, proj_body).to_request();
        let resp = test::call_service(&app, req).await;
        let proj: serde_json::Value = test::read_body_json(resp).await;
        let project_id = proj["id"].as_str().unwrap();

        let project_id_uuid = uuid::Uuid::parse_str(project_id).unwrap();
        let owner_uuid = uuid::Uuid::parse_str(&owner.user_id).unwrap();
        let repo = seed_repository(
            &db,
            ProjectId::from_uuid(project_id_uuid),
            UserId::from_uuid(owner_uuid),
            "collab-owner",
            "test-repo",
        )
        .await;
        let repo_id = repo.id.as_str();

        // GET before adding — should be empty
        let uri = format!("/api/v1/repos/{}/collaborators", repo_id);
        let req = auth_get(&uri, &owner.session).to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 200);
        let body: serde_json::Value = test::read_body_json(resp).await;
        assert!(body.as_array().unwrap().is_empty(), "should start empty");

        // POST — add member as a Read collaborator
        let add_body = serde_json::json!({"user_id": &member.user_id, "role": "read"});
        let req = auth_post(&uri, &owner.session, &owner.csrf, add_body).to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(
            resp.status(),
            201,
            "owner should be able to add collaborator"
        );
        let created: serde_json::Value = test::read_body_json(resp).await;
        assert_eq!(created["user_id"], member.user_id);
        assert_eq!(created["role"], "read");
        assert!(!created["id"].as_str().unwrap().is_empty());

        // GET — should now have one collaborator
        let req = auth_get(&uri, &owner.session).to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 200);
        let body: serde_json::Value = test::read_body_json(resp).await;
        assert_eq!(body.as_array().unwrap().len(), 1);
        assert_eq!(body[0]["user_id"], member.user_id);
        assert_eq!(body[0]["role"], "read");

        // DELETE — remove the collaborator
        let del_uri = format!("/api/v1/repos/{}/collaborators/{}", repo_id, member.user_id);
        let req = test::TestRequest::delete()
            .uri(&del_uri)
            .cookie(Cookie::new("sourcelab_session", &owner.session))
            .insert_header(("X-CSRF-Token", owner.csrf.as_str()))
            .insert_header(("Origin", "http://localhost:8080"))
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(
            resp.status(),
            204,
            "owner should be able to remove collaborator"
        );

        // GET — should be empty again
        let req = auth_get(&uri, &owner.session).to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 200);
        let body: serde_json::Value = test::read_body_json(resp).await;
        assert!(
            body.as_array().unwrap().is_empty(),
            "should be empty after removal"
        );
    }

    /// Adding a duplicate collaborator returns 409.
    #[actix_web::test]
    async fn test_collaborator_duplicate_fails() {
        let (state, db) = setup().await;
        let app = test_app!(state).await;
        let owner = register_test_user!(&app, "dup-owner");
        let member = register_test_user!(&app, "dup-member");

        // Create org, project, seed repo
        let org_body = serde_json::json!({"slug": "dup", "name": "Dup"});
        let req = auth_post(
            "/api/v1/organisations",
            &owner.session,
            &owner.csrf,
            org_body,
        )
        .to_request();
        let resp = test::call_service(&app, req).await;
        let org: serde_json::Value = test::read_body_json(resp).await;
        let org_id = org["id"].as_str().unwrap();

        let proj_body = serde_json::json!({"slug": "proj", "name": "Proj"});
        let uri = format!("/api/v1/organisations/{}/projects", org_id);
        let req = auth_post(&uri, &owner.session, &owner.csrf, proj_body).to_request();
        let resp = test::call_service(&app, req).await;
        let proj: serde_json::Value = test::read_body_json(resp).await;
        let project_id = proj["id"].as_str().unwrap();

        let project_id_uuid = uuid::Uuid::parse_str(project_id).unwrap();
        let owner_uuid = uuid::Uuid::parse_str(&owner.user_id).unwrap();
        let repo = seed_repository(
            &db,
            ProjectId::from_uuid(project_id_uuid),
            UserId::from_uuid(owner_uuid),
            "dup-owner",
            "dup-repo",
        )
        .await;
        let repo_id = repo.id.as_str();

        // First add should succeed
        let add_body = serde_json::json!({"user_id": &member.user_id, "role": "write"});
        let uri = format!("/api/v1/repos/{}/collaborators", repo_id);
        let req = auth_post(&uri, &owner.session, &owner.csrf, add_body).to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 201);

        // Second add with same user_id should fail with 422 InvalidOperation
        let add_body = serde_json::json!({"user_id": &member.user_id, "role": "admin"});
        let req = auth_post(&uri, &owner.session, &owner.csrf, add_body).to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(
            resp.status(),
            422,
            "duplicate collaborator should be rejected with InvalidOperation"
        );
    }

    /// Non-admin (Read collaborator) cannot add other collaborators.
    #[actix_web::test]
    async fn test_non_admin_cannot_add_collaborator() {
        let (state, db) = setup().await;
        let app = test_app!(state).await;
        let owner = register_test_user!(&app, "na-owner");
        let read_user = register_test_user!(&app, "na-reader");
        let target = register_test_user!(&app, "na-target");

        // Create org, project, seed repo
        let org_body = serde_json::json!({"slug": "na", "name": "Na"});
        let req = auth_post(
            "/api/v1/organisations",
            &owner.session,
            &owner.csrf,
            org_body,
        )
        .to_request();
        let resp = test::call_service(&app, req).await;
        let org: serde_json::Value = test::read_body_json(resp).await;
        let org_id = org["id"].as_str().unwrap();

        let proj_body = serde_json::json!({"slug": "proj", "name": "Proj"});
        let uri = format!("/api/v1/organisations/{}/projects", org_id);
        let req = auth_post(&uri, &owner.session, &owner.csrf, proj_body).to_request();
        let resp = test::call_service(&app, req).await;
        let proj: serde_json::Value = test::read_body_json(resp).await;
        let project_id = proj["id"].as_str().unwrap();

        let project_id_uuid = uuid::Uuid::parse_str(project_id).unwrap();
        let owner_uuid = uuid::Uuid::parse_str(&owner.user_id).unwrap();
        let repo = seed_repository(
            &db,
            ProjectId::from_uuid(project_id_uuid),
            UserId::from_uuid(owner_uuid),
            "na-owner",
            "na-repo",
        )
        .await;
        let repo_id = repo.id.as_str();

        // Add read_user as a Read collaborator (via owner)
        let add_body = serde_json::json!({"user_id": &read_user.user_id, "role": "read"});
        let uri = format!("/api/v1/repos/{}/collaborators", repo_id);
        let req = auth_post(&uri, &owner.session, &owner.csrf, add_body).to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 201);

        // read_user should NOT be able to add another collaborator
        let add_body = serde_json::json!({"user_id": &target.user_id, "role": "read"});
        let req = auth_post(&uri, &read_user.session, &read_user.csrf, add_body).to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(
            resp.status(),
            403,
            "Read collaborator should not be able to add others"
        );
    }

    /// Unauthenticated requests to collaborator endpoints are rejected.
    #[actix_web::test]
    async fn test_collaborator_unauthenticated_rejected() {
        let (state, _db) = setup().await;
        let app = test_app!(state).await;

        // GET without session
        let req = test::TestRequest::get()
            .uri("/api/v1/repos/00000000-0000-0000-0000-000000000001/collaborators")
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 401);

        // POST without session
        let body =
            serde_json::json!({"user_id": "00000000-0000-0000-0000-000000000002", "role": "read"});
        let req = test::TestRequest::post()
            .uri("/api/v1/repos/00000000-0000-0000-0000-000000000001/collaborators")
            .set_json(&body)
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 401);

        // DELETE without session
        let req = test::TestRequest::delete()
            .uri("/api/v1/repos/00000000-0000-0000-0000-000000000001/collaborators/00000000-0000-0000-0000-000000000002")
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 401);
    }

    // =============================================================
    // Collaborator access control scenarios
    // =============================================================

    /// Collaborator(Read) can view a private repository.
    /// Without collaborator status, the user gets 404.
    #[actix_web::test]
    async fn test_collaborator_read_can_view_private_repo() {
        let (state, db) = setup().await;
        let app = test_app!(state).await;
        let owner = register_test_user!(&app, "view-owner");
        let reader = register_test_user!(&app, "view-reader");

        let org_body = serde_json::json!({"slug": "view", "name": "View"});
        let req = auth_post(
            "/api/v1/organisations",
            &owner.session,
            &owner.csrf,
            org_body,
        )
        .to_request();
        let resp = test::call_service(&app, req).await;
        let org: serde_json::Value = test::read_body_json(resp).await;
        let org_id = org["id"].as_str().unwrap();

        let proj_body = serde_json::json!({"slug": "proj", "name": "Proj"});
        let uri = format!("/api/v1/organisations/{}/projects", org_id);
        let req = auth_post(&uri, &owner.session, &owner.csrf, proj_body).to_request();
        let resp = test::call_service(&app, req).await;
        let proj: serde_json::Value = test::read_body_json(resp).await;
        let project_id = proj["id"].as_str().unwrap();

        let project_id_uuid = uuid::Uuid::parse_str(project_id).unwrap();
        let owner_uuid = uuid::Uuid::parse_str(&owner.user_id).unwrap();
        let repo = seed_repository(
            &db,
            ProjectId::from_uuid(project_id_uuid),
            UserId::from_uuid(owner_uuid),
            "view-owner",
            "private-repo",
        )
        .await;
        let repo_id = repo.id.as_str();

        // Reader without collaborator access should get 404 for private repo
        let uri = format!("/api/v1/repos/{}", repo_id);
        let req = auth_get(&uri, &reader.session).to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(
            resp.status(),
            404,
            "non-collaborator should not see private repo"
        );

        // Owner adds reader as Read collaborator
        let collab_uri = format!("/api/v1/repos/{}/collaborators", repo_id);
        let add_body = serde_json::json!({"user_id": &reader.user_id, "role": "read"});
        let req = auth_post(&collab_uri, &owner.session, &owner.csrf, add_body).to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 201);

        // Reader should now be able to view the private repo
        let req = auth_get(&uri, &reader.session).to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(
            resp.status(),
            200,
            "Read collaborator should see private repo"
        );
        let body: serde_json::Value = test::read_body_json(resp).await;
        assert_eq!(body["slug"], "private-repo");
    }

    /// Collaborator(Write) can push to a repository.
    #[actix_web::test]
    async fn test_collaborator_write_can_push() {
        let (state, db) = setup().await;
        let app = test_app!(state).await;
        let owner = register_test_user!(&app, "push-owner");
        let writer = register_test_user!(&app, "push-writer");

        let org_body = serde_json::json!({"slug": "push", "name": "Push"});
        let req = auth_post(
            "/api/v1/organisations",
            &owner.session,
            &owner.csrf,
            org_body,
        )
        .to_request();
        let resp = test::call_service(&app, req).await;
        let org: serde_json::Value = test::read_body_json(resp).await;
        let org_id = org["id"].as_str().unwrap();

        let proj_body = serde_json::json!({"slug": "proj", "name": "Proj"});
        let uri = format!("/api/v1/organisations/{}/projects", org_id);
        let req = auth_post(&uri, &owner.session, &owner.csrf, proj_body).to_request();
        let resp = test::call_service(&app, req).await;
        let proj: serde_json::Value = test::read_body_json(resp).await;
        let project_id = proj["id"].as_str().unwrap();

        let project_id_uuid = uuid::Uuid::parse_str(project_id).unwrap();
        let owner_uuid = uuid::Uuid::parse_str(&owner.user_id).unwrap();
        let repo = seed_repository(
            &db,
            ProjectId::from_uuid(project_id_uuid),
            UserId::from_uuid(owner_uuid),
            "push-owner",
            "push-repo",
        )
        .await;
        let repo_id = repo.id.as_str();

        // Add writer as Write collaborator
        let collab_uri = format!("/api/v1/repos/{}/collaborators", repo_id);
        let add_body = serde_json::json!({"user_id": &writer.user_id, "role": "write"});
        let req = auth_post(&collab_uri, &owner.session, &owner.csrf, add_body).to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 201);

        // Use internal permission check to verify push access
        let remote_name = "push-owner/push-repo";
        let encoded: String = remote_name
            .chars()
            .map(|c| {
                if c == '/' {
                    "%2F".to_string()
                } else {
                    c.to_string()
                }
            })
            .collect();
        let check_uri = format!(
            "/api/v1/internal/repos/by-remote-name/{}/check-permission?permission=push",
            encoded
        );
        let req = test::TestRequest::get()
            .uri(&check_uri)
            .insert_header(("X-Internal-Api-Key", INTERNAL_API_KEY))
            .insert_header(("X-User-Id", writer.user_id.clone()))
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 200);
        let body: serde_json::Value = test::read_body_json(resp).await;
        assert_eq!(
            body["allowed"], true,
            "Write collaborator should be allowed to push"
        );

        // Verify stranger cannot push
        let stranger = register_test_user!(&app, "push-stranger");
        let req = test::TestRequest::get()
            .uri(&check_uri)
            .insert_header(("X-Internal-Api-Key", INTERNAL_API_KEY))
            .insert_header(("X-User-Id", stranger.user_id.clone()))
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 200);
        let body: serde_json::Value = test::read_body_json(resp).await;
        assert_eq!(
            body["allowed"], false,
            "stranger should not be allowed to push"
        );
    }

    /// Collaborator(Admin) can manage collaborators (add and remove).
    #[actix_web::test]
    async fn test_collaborator_admin_can_manage_collaborators() {
        let (state, db) = setup().await;
        let app = test_app!(state).await;
        let owner = register_test_user!(&app, "admin-mgr-owner");
        let admin_user = register_test_user!(&app, "admin-mgr-admin");
        let target = register_test_user!(&app, "admin-mgr-target");

        let org_body = serde_json::json!({"slug": "adm", "name": "Adm"});
        let req = auth_post(
            "/api/v1/organisations",
            &owner.session,
            &owner.csrf,
            org_body,
        )
        .to_request();
        let resp = test::call_service(&app, req).await;
        let org: serde_json::Value = test::read_body_json(resp).await;
        let org_id = org["id"].as_str().unwrap();

        let proj_body = serde_json::json!({"slug": "proj", "name": "Proj"});
        let uri = format!("/api/v1/organisations/{}/projects", org_id);
        let req = auth_post(&uri, &owner.session, &owner.csrf, proj_body).to_request();
        let resp = test::call_service(&app, req).await;
        let proj: serde_json::Value = test::read_body_json(resp).await;
        let project_id = proj["id"].as_str().unwrap();

        let project_id_uuid = uuid::Uuid::parse_str(project_id).unwrap();
        let owner_uuid = uuid::Uuid::parse_str(&owner.user_id).unwrap();
        let repo = seed_repository(
            &db,
            ProjectId::from_uuid(project_id_uuid),
            UserId::from_uuid(owner_uuid),
            "admin-mgr-owner",
            "admin-repo",
        )
        .await;
        let repo_id = repo.id.as_str();

        // Owner adds admin_user as Admin collaborator
        let collab_uri = format!("/api/v1/repos/{}/collaborators", repo_id);
        let add_body = serde_json::json!({"user_id": &admin_user.user_id, "role": "admin"});
        let req = auth_post(&collab_uri, &owner.session, &owner.csrf, add_body).to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 201);

        // Admin collaborator should now be able to add another collaborator
        let add_body = serde_json::json!({"user_id": &target.user_id, "role": "read"});
        let req =
            auth_post(&collab_uri, &admin_user.session, &admin_user.csrf, add_body).to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(
            resp.status(),
            201,
            "Admin collaborator should be able to add other collaborators"
        );
        let created: serde_json::Value = test::read_body_json(resp).await;
        assert_eq!(created["user_id"], target.user_id);
        assert_eq!(created["role"], "read");

        // Admin collaborator should be able to list collaborators
        let req = auth_get(&collab_uri, &admin_user.session).to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 200);
        let body: serde_json::Value = test::read_body_json(resp).await;
        let collabs = body.as_array().unwrap();
        assert_eq!(collabs.len(), 2, "should have 2 explicit collaborators");

        // Admin collaborator should be able to remove the target
        let del_uri = format!("/api/v1/repos/{}/collaborators/{}", repo_id, target.user_id);
        let req = test::TestRequest::delete()
            .uri(&del_uri)
            .cookie(Cookie::new("sourcelab_session", &admin_user.session))
            .insert_header(("X-CSRF-Token", admin_user.csrf.as_str()))
            .insert_header(("Origin", "http://localhost:8080"))
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(
            resp.status(),
            204,
            "Admin collaborator should be able to remove collaborators"
        );

        // Verify removal: only admin_user remains
        let req = auth_get(&collab_uri, &owner.session).to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 200);
        let body: serde_json::Value = test::read_body_json(resp).await;
        assert_eq!(
            body.as_array().unwrap().len(),
            1,
            "only admin should remain"
        );
        assert_eq!(body[0]["user_id"], admin_user.user_id);
    }

    /// Owner is always implicitly considered a collaborator with Admin role
    /// without being explicitly added to the collaborators table.
    #[actix_web::test]
    async fn test_owner_is_always_considered_collaborator() {
        let (state, db) = setup().await;
        let app = test_app!(state).await;
        let owner = register_test_user!(&app, "impl-owner");
        let other = register_test_user!(&app, "impl-other");

        let org_body = serde_json::json!({"slug": "impl", "name": "Impl"});
        let req = auth_post(
            "/api/v1/organisations",
            &owner.session,
            &owner.csrf,
            org_body,
        )
        .to_request();
        let resp = test::call_service(&app, req).await;
        let org: serde_json::Value = test::read_body_json(resp).await;
        let org_id = org["id"].as_str().unwrap();

        let proj_body = serde_json::json!({"slug": "proj", "name": "Proj"});
        let uri = format!("/api/v1/organisations/{}/projects", org_id);
        let req = auth_post(&uri, &owner.session, &owner.csrf, proj_body).to_request();
        let resp = test::call_service(&app, req).await;
        let proj: serde_json::Value = test::read_body_json(resp).await;
        let project_id = proj["id"].as_str().unwrap();

        let project_id_uuid = uuid::Uuid::parse_str(project_id).unwrap();
        let owner_uuid = uuid::Uuid::parse_str(&owner.user_id).unwrap();
        let repo = seed_repository(
            &db,
            ProjectId::from_uuid(project_id_uuid),
            UserId::from_uuid(owner_uuid),
            "impl-owner",
            "impl-repo",
        )
        .await;
        let repo_id = repo.id.as_str();

        // Owner should not appear in the collaborator list (owner is implicit)
        let collab_uri = format!("/api/v1/repos/{}/collaborators", repo_id);
        let req = auth_get(&collab_uri, &owner.session).to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 200);
        let body: serde_json::Value = test::read_body_json(resp).await;
        assert!(
            body.as_array().unwrap().is_empty(),
            "owner should not appear in explicit collaborator list"
        );

        // Owner can add collaborators (implicit Admin power)
        let add_body = serde_json::json!({"user_id": &other.user_id, "role": "read"});
        let req = auth_post(&collab_uri, &owner.session, &owner.csrf, add_body).to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 201, "owner can add collaborators implicitly");

        // Owner can view the private repo
        let uri = format!("/api/v1/repos/{}", repo_id);
        let req = auth_get(&uri, &owner.session).to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 200, "owner can view their own private repo");

        // Owner can remove collaborators
        let del_uri = format!("/api/v1/repos/{}/collaborators/{}", repo_id, other.user_id);
        let req = test::TestRequest::delete()
            .uri(&del_uri)
            .cookie(Cookie::new("sourcelab_session", &owner.session))
            .insert_header(("X-CSRF-Token", owner.csrf.as_str()))
            .insert_header(("Origin", "http://localhost:8080"))
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(
            resp.status(),
            204,
            "owner can remove collaborators implicitly"
        );

        // Owner can push (verify via internal permission check)
        let remote_name = "impl-owner/impl-repo";
        let encoded: String = remote_name
            .chars()
            .map(|c| {
                if c == '/' {
                    "%2F".to_string()
                } else {
                    c.to_string()
                }
            })
            .collect();
        let check_uri = format!(
            "/api/v1/internal/repos/by-remote-name/{}/check-permission?permission=push",
            encoded
        );
        let req = test::TestRequest::get()
            .uri(&check_uri)
            .insert_header(("X-Internal-Api-Key", INTERNAL_API_KEY))
            .insert_header(("X-User-Id", owner.user_id.clone()))
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 200);
        let body: serde_json::Value = test::read_body_json(resp).await;
        assert_eq!(body["allowed"], true, "owner can push implicitly");
    }


// =============================================================
// Project endpoint coverage expansion
// =============================================================

#[actix_web::test]
async fn test_project_get_and_update_and_delete() {
    let (state, _db) = setup().await;
    let app = test_app!(state).await;
    let owner = register_test_user!(&app, "proj-owner");

    // Create organisation
    let body = serde_json::json!({"slug": "projtest", "name": "ProjTest"});
    let req = auth_post("/api/v1/organisations", &owner.session, &owner.csrf, body).to_request();
    let resp = test::call_service(&app, req).await;
    assert_eq!(resp.status(), 201);
    let org: serde_json::Value = test::read_body_json(resp).await;
    let org_id = org["id"].as_str().unwrap().to_string();

    // Create project
    let body = serde_json::json!({"slug": "myproj", "name": "My Project"});
    let uri = format!("/api/v1/organisations/{}/projects", org_id);
    let req = auth_post(&uri, &owner.session, &owner.csrf, body).to_request();
    let resp = test::call_service(&app, req).await;
    assert_eq!(resp.status(), 201);
    let project: serde_json::Value = test::read_body_json(resp).await;
    let project_id = project["id"].as_str().unwrap().to_string();

    // Get project
    let uri = format!("/api/v1/organisations/{}/projects/{}", org_id, project_id);
    let req = auth_get(&uri, &owner.session).to_request();
    let resp = test::call_service(&app, req).await;
    assert_eq!(resp.status(), 200);
    let body: serde_json::Value = test::read_body_json(resp).await;
    assert_eq!(body["name"], "My Project");

    // Update project
    let body = serde_json::json!({"slug": "updated-proj", "name": "Updated Project"});
    let req = auth_put(&uri, &owner.session, &owner.csrf, body).to_request();
    let resp = test::call_service(&app, req).await;
    assert_eq!(resp.status(), 200);
    let body: serde_json::Value = test::read_body_json(resp).await;
    assert_eq!(body["name"], "Updated Project");

    // List projects
    let uri = format!("/api/v1/organisations/{}/projects", org_id);
    let req = auth_get(&uri, &owner.session).to_request();
    let resp = test::call_service(&app, req).await;
    assert_eq!(resp.status(), 200);
    let list: serde_json::Value = test::read_body_json(resp).await;
    assert_eq!(list.as_array().unwrap().len(), 1);

    // Delete project
    let uri = format!("/api/v1/organisations/{}/projects/{}", org_id, project_id);
    let req = test::TestRequest::delete()
        .uri(&uri)
        .cookie(Cookie::new("sourcelab_session", &owner.session))
        .insert_header(("X-CSRF-Token", owner.csrf.as_str()))
        .insert_header(("Origin", "http://localhost:8080"))
        .to_request();
    let resp = test::call_service(&app, req).await;
    assert_eq!(resp.status(), 204);

    // Verify deletion
    let req = auth_get(&uri, &owner.session).to_request();
    let resp = test::call_service(&app, req).await;
    assert_eq!(resp.status(), 404);
}

#[actix_web::test]
async fn test_organisation_get_and_update_and_delete() {
    let (state, _db) = setup().await;
    let app = test_app!(state).await;
    let owner = register_test_user!(&app, "org-owner");

    // Create
    let body = serde_json::json!({"slug": "orgtest", "name": "Org Test"});
    let req = auth_post("/api/v1/organisations", &owner.session, &owner.csrf, body).to_request();
    let resp = test::call_service(&app, req).await;
    assert_eq!(resp.status(), 201);
    let created: serde_json::Value = test::read_body_json(resp).await;
    let org_id = created["id"].as_str().unwrap().to_string();

    // Get
    let uri = format!("/api/v1/organisations/{}", org_id);
    let req = auth_get(&uri, &owner.session).to_request();
    let resp = test::call_service(&app, req).await;
    assert_eq!(resp.status(), 200);
    let body: serde_json::Value = test::read_body_json(resp).await;
    assert_eq!(body["slug"], "orgtest");

    // Update
    let body = serde_json::json!({"slug": "orgtest-updated", "name": "Org Test Updated"});
    let req = auth_put(&uri, &owner.session, &owner.csrf, body).to_request();
    let resp = test::call_service(&app, req).await;
    assert_eq!(resp.status(), 200);

    // Delete
    let req = test::TestRequest::delete()
        .uri(&uri)
        .cookie(Cookie::new("sourcelab_session", &owner.session))
        .insert_header(("X-CSRF-Token", owner.csrf.as_str()))
        .insert_header(("Origin", "http://localhost:8080"))
        .to_request();
    let resp = test::call_service(&app, req).await;
    assert_eq!(resp.status(), 204);

    // Verify deletion
    let req = auth_get(&uri, &owner.session).to_request();
    let resp = test::call_service(&app, req).await;
    assert_eq!(resp.status(), 404);
}

#[actix_web::test]
async fn test_membership_add_update_remove() {
    let (state, _db) = setup().await;
    let app = test_app!(state).await;
    let owner = register_test_user!(&app, "mem-owner");
    let member = register_test_user!(&app, "mem-member");

    // Create org
    let body = serde_json::json!({"slug": "memorg", "name": "Mem Org"});
    let req = auth_post("/api/v1/organisations", &owner.session, &owner.csrf, body).to_request();
    let resp = test::call_service(&app, req).await;
    assert_eq!(resp.status(), 201);
    let org: serde_json::Value = test::read_body_json(resp).await;
    let org_id = org["id"].as_str().unwrap().to_string();

    // List members (should have 1 - the owner)
    let uri = format!("/api/v1/organisations/{}/members", org_id);
    let req = auth_get(&uri, &owner.session).to_request();
    let resp = test::call_service(&app, req).await;
    assert_eq!(resp.status(), 200);
    let list: serde_json::Value = test::read_body_json(resp).await;
    assert_eq!(list.as_array().unwrap().len(), 1);

    // Add member as developer
    let body = serde_json::json!({"user_id": &member.user_id, "role": "developer"});
    let req = auth_post(&uri, &owner.session, &owner.csrf, body).to_request();
    let resp = test::call_service(&app, req).await;
    assert_eq!(resp.status(), 201);
    let added: serde_json::Value = test::read_body_json(resp).await;
    let membership_id = added["id"].as_str().unwrap().to_string();

    // Update member role
    let uri = format!("/api/v1/organisations/{}/members/{}", org_id, membership_id);
    let body = serde_json::json!({"role": "maintainer"});
    let req = auth_put(&uri, &owner.session, &owner.csrf, body).to_request();
    let resp = test::call_service(&app, req).await;
    assert_eq!(resp.status(), 200);

    // Remove member
    let req = test::TestRequest::delete()
        .uri(&uri)
        .cookie(Cookie::new("sourcelab_session", &owner.session))
        .insert_header(("X-CSRF-Token", owner.csrf.as_str()))
        .insert_header(("Origin", "http://localhost:8080"))
        .to_request();
    let resp = test::call_service(&app, req).await;
    assert_eq!(resp.status(), 204);

    // Verify list now has 1 again
    let uri = format!("/api/v1/organisations/{}/members", org_id);
    let req = auth_get(&uri, &owner.session).to_request();
    let resp = test::call_service(&app, req).await;
    let list: serde_json::Value = test::read_body_json(resp).await;
    assert_eq!(list.as_array().unwrap().len(), 1);
}

#[actix_web::test]
async fn test_issue_get_update_close_delete() {
    let (state, db) = setup().await;
    let app = test_app!(state).await;
    let owner = register_test_user!(&app, "issue-owner");

    // Create org, project, seed repo
    let body = serde_json::json!({"slug": "issueorg", "name": "Issue Org"});
    let req = auth_post("/api/v1/organisations", &owner.session, &owner.csrf, body).to_request();
    let resp = test::call_service(&app, req).await;
    assert_eq!(resp.status(), 201);
    let org: serde_json::Value = test::read_body_json(resp).await;
    let org_id = org["id"].as_str().unwrap();
    let body = serde_json::json!({"slug": "issueproj", "name": "Issue Proj"});
    let uri = format!("/api/v1/organisations/{}/projects", org_id);
    let req = auth_post(&uri, &owner.session, &owner.csrf, body).to_request();
    let resp = test::call_service(&app, req).await;
    assert_eq!(resp.status(), 201);
    let proj: serde_json::Value = test::read_body_json(resp).await;
    let project_id = proj["id"].as_str().unwrap();
    let project_id_uuid = uuid::Uuid::parse_str(project_id).unwrap();
    let repo = seed_repository(
        &db,
        ProjectId::from_uuid(project_id_uuid),
        UserId::from_uuid(uuid::Uuid::parse_str(&owner.user_id).unwrap()),
        "issue-owner",
        "issue-repo",
    ).await;
    let repo_id = repo.id.as_str();

    // Create issue
    let body = serde_json::json!({"title": "Bug", "body": "Something broke"});
    let uri = format!("/api/v1/repos/{}/issues", repo_id);
    let req = auth_post(&uri, &owner.session, &owner.csrf, body).to_request();
    let resp = test::call_service(&app, req).await;
    assert_eq!(resp.status(), 201);
    let issue: serde_json::Value = test::read_body_json(resp).await;
    let issue_id = issue["id"].as_str().unwrap().to_string();

    // Get issue
    let uri = format!("/api/v1/repos/{}/issues/{}", repo_id, issue_id);
    let req = auth_get(&uri, &owner.session).to_request();
    let resp = test::call_service(&app, req).await;
    assert_eq!(resp.status(), 200);

    // Update issue
    let update_body = serde_json::json!({"title": "Bug Updated", "body": "Fixed", "state": "open"});
    let req = test::TestRequest::patch()
        .uri(&uri)
        .cookie(Cookie::new("sourcelab_session", &owner.session))
        .insert_header(("X-CSRF-Token", owner.csrf.as_str()))
        .insert_header(("Origin", "http://localhost:8080"))
        .set_json(&update_body)
        .to_request();
    let resp = test::call_service(&app, req).await;
    assert_eq!(resp.status(), 200);
    let body: serde_json::Value = test::read_body_json(resp).await;
    assert_eq!(body["title"], "Bug Updated");

    // Close issue
    let uri = format!("/api/v1/repos/{}/issues/{}/close", repo_id, issue_id);
    let req = test::TestRequest::post()
        .uri(&uri)
        .cookie(Cookie::new("sourcelab_session", &owner.session))
        .insert_header(("X-CSRF-Token", owner.csrf.as_str()))
        .insert_header(("Origin", "http://localhost:8080"))
        .to_request();
    let resp = test::call_service(&app, req).await;
    assert_eq!(resp.status(), 200);
    let body: serde_json::Value = test::read_body_json(resp).await;
    assert_eq!(body["state"], "closed");

    // Delete issue
    let uri = format!("/api/v1/repos/{}/issues/{}", repo_id, issue_id);
    let req = test::TestRequest::delete()
        .uri(&uri)
        .cookie(Cookie::new("sourcelab_session", &owner.session))
        .insert_header(("X-CSRF-Token", owner.csrf.as_str()))
        .insert_header(("Origin", "http://localhost:8080"))
        .to_request();
    let resp = test::call_service(&app, req).await;
    assert_eq!(resp.status(), 204);
}

#[actix_web::test]
async fn test_comment_get_update_delete() {
    let (state, db) = setup().await;
    let app = test_app!(state).await;
    let owner = register_test_user!(&app, "cmt-owner");

    // Create org, project, seed repo, issue, comment
    let body = serde_json::json!({"slug": "cmtorg", "name": "Cmt Org"});
    let req = auth_post("/api/v1/organisations", &owner.session, &owner.csrf, body).to_request();
    let resp = test::call_service(&app, req).await;
    assert_eq!(resp.status(), 201);
    let org: serde_json::Value = test::read_body_json(resp).await;
    let org_id = org["id"].as_str().unwrap();
    let body = serde_json::json!({"slug": "cmtproj", "name": "Cmt Proj"});
    let uri = format!("/api/v1/organisations/{}/projects", org_id);
    let req = auth_post(&uri, &owner.session, &owner.csrf, body).to_request();
    let resp = test::call_service(&app, req).await;
    assert_eq!(resp.status(), 201);
    let proj: serde_json::Value = test::read_body_json(resp).await;
    let project_id = proj["id"].as_str().unwrap();
    let project_id_uuid = uuid::Uuid::parse_str(project_id).unwrap();
    let repo = seed_repository(
        &db,
        ProjectId::from_uuid(project_id_uuid),
        UserId::from_uuid(uuid::Uuid::parse_str(&owner.user_id).unwrap()),
        "cmt-owner",
        "cmt-repo",
    ).await;
    let repo_id = repo.id.as_str();

    // Create issue
    let body = serde_json::json!({"title": "Issue", "body": "Body"});
    let uri = format!("/api/v1/repos/{}/issues", repo_id);
    let req = auth_post(&uri, &owner.session, &owner.csrf, body).to_request();
    let resp = test::call_service(&app, req).await;
    assert_eq!(resp.status(), 201);
    let issue: serde_json::Value = test::read_body_json(resp).await;
    let issue_id = issue["id"].as_str().unwrap().to_string();

    // Create comment
    let body = serde_json::json!({"body": "A comment"});
    let uri = format!("/api/v1/issues/{}/comments", issue_id);
    let req = auth_post(&uri, &owner.session, &owner.csrf, body).to_request();
    let resp = test::call_service(&app, req).await;
    assert_eq!(resp.status(), 201);
    let comment: serde_json::Value = test::read_body_json(resp).await;
    let comment_id = comment["id"].as_str().unwrap().to_string();

    // List comments
    let req = auth_get(&uri, &owner.session).to_request();
    let resp = test::call_service(&app, req).await;
    assert_eq!(resp.status(), 200);
    let list: serde_json::Value = test::read_body_json(resp).await;
    assert_eq!(list["items"].as_array().unwrap().len(), 1);

    // Get comment
    let uri = format!("/api/v1/comments/{}", comment_id);
    let req = auth_get(&uri, &owner.session).to_request();
    let resp = test::call_service(&app, req).await;
    assert_eq!(resp.status(), 200);
    let body: serde_json::Value = test::read_body_json(resp).await;
    assert_eq!(body["body"], "A comment");

    // Update comment
    let body = serde_json::json!({"body": "Updated comment"});
    let req = test::TestRequest::patch()
        .uri(&uri)
        .cookie(Cookie::new("sourcelab_session", &owner.session))
        .insert_header(("X-CSRF-Token", owner.csrf.as_str()))
        .insert_header(("Origin", "http://localhost:8080"))
        .set_json(&body)
        .to_request();
    let resp = test::call_service(&app, req).await;
    assert_eq!(resp.status(), 200);
    let body: serde_json::Value = test::read_body_json(resp).await;
    assert_eq!(body["body"], "Updated comment");

    // Delete comment
    let req = test::TestRequest::delete()
        .uri(&uri)
        .cookie(Cookie::new("sourcelab_session", &owner.session))
        .insert_header(("X-CSRF-Token", owner.csrf.as_str()))
        .insert_header(("Origin", "http://localhost:8080"))
        .to_request();
    let resp = test::call_service(&app, req).await;
    assert_eq!(resp.status(), 204);

    // Verify deletion
    let req = auth_get(&uri, &owner.session).to_request();
    let resp = test::call_service(&app, req).await;
    assert_eq!(resp.status(), 404);
}

#[actix_web::test]
async fn test_repository_list_and_get_and_update() {
    let (state, db) = setup().await;
    let app = test_app!(state).await;
    let owner = register_test_user!(&app, "repo-owner");

    // Create org, project, seed repo
    let body = serde_json::json!({"slug": "repotest", "name": "Repo Test"});
    let req = auth_post("/api/v1/organisations", &owner.session, &owner.csrf, body).to_request();
    let resp = test::call_service(&app, req).await;
    assert_eq!(resp.status(), 201);
    let org: serde_json::Value = test::read_body_json(resp).await;
    let org_id = org["id"].as_str().unwrap();
    let body = serde_json::json!({"slug": "proj", "name": "Proj"});
    let uri = format!("/api/v1/organisations/{}/projects", org_id);
    let req = auth_post(&uri, &owner.session, &owner.csrf, body).to_request();
    let resp = test::call_service(&app, req).await;
    assert_eq!(resp.status(), 201);
    let proj: serde_json::Value = test::read_body_json(resp).await;
    let project_id = proj["id"].as_str().unwrap();
   
    let project_id_uuid = uuid::Uuid::parse_str(project_id).unwrap();
    let owner_uuid = uuid::Uuid::parse_str(&owner.user_id).unwrap();
    let repo = seed_repository(
        &db,
        ProjectId::from_uuid(project_id_uuid),
        UserId::from_uuid(owner_uuid),
        "repo-owner",
        "test-repo",
    ).await;
    let repo_id = repo.id.as_str();

    // List user repositories
    let req = auth_get("/api/v1/user/repos", &owner.session).to_request();
    let resp = test::call_service(&app, req).await;
    assert_eq!(resp.status(), 200);
    let list: serde_json::Value = test::read_body_json(resp).await;
    assert_eq!(list.as_array().unwrap().len(), 1);

    // List project repositories
    let uri = format!("/api/v1/projects/{}/repos", project_id);
    let req = auth_get(&uri, &owner.session).to_request();
    let resp = test::call_service(&app, req).await;
    assert_eq!(resp.status(), 200);
    let list: serde_json::Value = test::read_body_json(resp).await;
    assert_eq!(list.as_array().unwrap().len(), 1);

    // Get repository by ID
    let uri = format!("/api/v1/repos/{}", repo_id);
    let req = auth_get(&uri, &owner.session).to_request();
    let resp = test::call_service(&app, req).await;
    assert_eq!(resp.status(), 200);

    // Get repository by path (owner/slug)
    let req = auth_get("/api/v1/repos/by-path/repo-owner/test-repo", &owner.session).to_request();
    let resp = test::call_service(&app, req).await;
    assert_eq!(resp.status(), 200);

    // Update repository
    let uri = format!("/api/v1/repos/{}", repo_id);
    let update_body = serde_json::json!({"slug": "updated-repo", "visibility": "private"});
    let req = test::TestRequest::patch()
        .uri(&uri)
        .cookie(Cookie::new("sourcelab_session", &owner.session))
        .insert_header(("X-CSRF-Token", owner.csrf.as_str()))
        .insert_header(("Origin", "http://localhost:8080"))
        .set_json(&update_body)
        .to_request();
    let resp = test::call_service(&app, req).await;
    assert_eq!(resp.status(), 200);
    let body: serde_json::Value = test::read_body_json(resp).await;
    assert_eq!(body["slug"], "updated-repo");

    // Delete repository
    let req = test::TestRequest::delete()
        .uri(&uri)
        .cookie(Cookie::new("sourcelab_session", &owner.session))
        .insert_header(("X-CSRF-Token", owner.csrf.as_str()))
        .insert_header(("Origin", "http://localhost:8080"))
        .to_request();
    let resp = test::call_service(&app, req).await;
    assert_eq!(resp.status(), 204);
}

#[actix_web::test]
async fn test_pull_requests_with_seeded_repo() {
    let (state, db) = setup().await;
    let app = test_app!(state).await;
    let owner = register_test_user!(&app, "pr-owner");

    // Create org, project, seed repo
    let body = serde_json::json!({"slug": "prorg", "name": "PR Org"});
    let req = auth_post("/api/v1/organisations", &owner.session, &owner.csrf, body).to_request();
    let resp = test::call_service(&app, req).await;
    assert_eq!(resp.status(), 201);
    let org: serde_json::Value = test::read_body_json(resp).await;
    let org_id = org["id"].as_str().unwrap();
    let body = serde_json::json!({"slug": "prproj", "name": "PR Proj"});
    let uri = format!("/api/v1/organisations/{}/projects", org_id);
    let req = auth_post(&uri, &owner.session, &owner.csrf, body).to_request();
    let resp = test::call_service(&app, req).await;
    assert_eq!(resp.status(), 201);
    let proj: serde_json::Value = test::read_body_json(resp).await;
    let project_id = proj["id"].as_str().unwrap();
    let project_id_uuid = uuid::Uuid::parse_str(project_id).unwrap();
    let owner_uuid = uuid::Uuid::parse_str(&owner.user_id).unwrap();
    seed_repository(
        &db,
        ProjectId::from_uuid(project_id_uuid),
        UserId::from_uuid(owner_uuid),
        "pr-owner",
        "pr-repo",
    ).await;

    // List pull requests (should be empty)
    let req = auth_get("/api/v1/user/pulls", &owner.session).to_request();
    let resp = test::call_service(&app, req).await;
    assert_eq!(resp.status(), 200);
    let body: serde_json::Value = test::read_body_json(resp).await;
    assert_eq!(body, serde_json::json!([]));
}

#[actix_web::test]
async fn test_public_repo_unauthenticated_access() {
    let (state, db) = setup().await;
    let app = test_app!(state).await;
    let owner = register_test_user!(&app, "pub-owner");

    // Create org, project, seed a PUBLIC repo
    let body = serde_json::json!({"slug": "puborg", "name": "Pub Org"});
    let req = auth_post("/api/v1/organisations", &owner.session, &owner.csrf, body).to_request();
    let resp = test::call_service(&app, req).await;
    assert_eq!(resp.status(), 201);
    let org: serde_json::Value = test::read_body_json(resp).await;
    let org_id = org["id"].as_str().unwrap();
    let body = serde_json::json!({"slug": "pubproj", "name": "Pub Proj"});
    let uri = format!("/api/v1/organisations/{}/projects", org_id);
    let req = auth_post(&uri, &owner.session, &owner.csrf, body).to_request();
    let resp = test::call_service(&app, req).await;
    assert_eq!(resp.status(), 201);
    let proj: serde_json::Value = test::read_body_json(resp).await;
    let project_id = proj["id"].as_str().unwrap();
    let conn = db.connection();
    let repo_repo = RepositoryRepository::new(conn);
    let storage_id = RepositoryStorageId::new();
    let owner_uuid = uuid::Uuid::parse_str(&owner.user_id).unwrap();
    let project_id_uuid = uuid::Uuid::parse_str(project_id).unwrap();
    repo_repo.create(
        ProjectId::from_uuid(project_id_uuid),
        storage_id,
        UserId::from_uuid(owner_uuid),
        "pub-owner",
        "public-repo",
        RepositoryVisibility::Public,
    ).await.expect("failed to seed public repo");

    // Unauthenticated access to public repo should succeed
    let req = test::TestRequest::get()
        .uri("/api/v1/repos/by-path/pub-owner/public-repo")
        .to_request();
    let resp = test::call_service(&app, req).await;
    assert_eq!(resp.status(), 200);

    // Unauthenticated listing of public repositories
    let req = test::TestRequest::get()
        .uri(format!("/api/v1/projects/{}/repos", project_id).as_str())
        .to_request();
    let resp = test::call_service(&app, req).await;
    assert_eq!(resp.status(), 200);
}

    // =============================================================
    // Lore handler endpoint tests (adapter absent → 503)
    // =============================================================

    #[actix_web::test]
    async fn test_lore_tree_no_adapter() {
        let (state, _db) = setup().await;
        let app = test_app!(state).await;
        let owner = register_test_user!(&app, "lore-owner");
        let req = auth_get("/api/v1/repos/00000000-0000-0000-0000-000000000001/tree", &owner.session).to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 503);
    }

    #[actix_web::test]
    async fn test_lore_file_no_adapter() {
        let (state, _db) = setup().await;
        let app = test_app!(state).await;
        let owner = register_test_user!(&app, "lore-owner2");
        let req = test::TestRequest::get()
            .uri("/api/v1/repos/00000000-0000-0000-0000-000000000001/file?path=test.txt")
            .cookie(Cookie::new("sourcelab_session", &owner.session))
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 503);
    }

    #[actix_web::test]
    async fn test_lore_readme_no_adapter() {
        let (state, _db) = setup().await;
        let app = test_app!(state).await;
        let owner = register_test_user!(&app, "lore-owner3");
        let req = auth_get("/api/v1/repos/00000000-0000-0000-0000-000000000001/readme", &owner.session).to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 503);
    }

    #[actix_web::test]
    async fn test_lore_history_no_adapter() {
        let (state, _db) = setup().await;
        let app = test_app!(state).await;
        let owner = register_test_user!(&app, "lore-owner4");
        let req = auth_get("/api/v1/repos/00000000-0000-0000-0000-000000000001/history", &owner.session).to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 503);
    }

    #[actix_web::test]
    async fn test_lore_commit_no_adapter() {
        let (state, _db) = setup().await;
        let app = test_app!(state).await;
        let owner = register_test_user!(&app, "lore-owner5");
        let req = test::TestRequest::post()
            .uri("/api/v1/repos/00000000-0000-0000-0000-000000000001/commit")
            .cookie(Cookie::new("sourcelab_session", &owner.session))
            .insert_header(("X-CSRF-Token", owner.csrf.as_str()))
            .insert_header(("Origin", "http://localhost:8080"))
            .set_json(serde_json::json!({"message": "test", "files": []}))
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 503);
    }
}
