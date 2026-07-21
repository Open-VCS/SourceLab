//! Server integration tests.
//!
//! Tests exercise the full HTTP stack including service-layer permission checks.
//! Users are inserted into the DB before AppState consumes the Database.

#[cfg(test)]
mod tests {
    use actix_web::{App, test, web};
    use sourcelab_database::{Database, DatabaseConfig, UserRepository};
    use sourcelab_server::{AppState, ServerConfig, routes};

    /// Creates a test app with in-memory database, pre-inserts users.
    /// Returns (App, Vec<(username, user_id_string)>).
    async fn create_test_app_with_users(
        usernames: &[&str],
    ) -> (
        App<
            impl actix_web::dev::ServiceFactory<
                actix_web::dev::ServiceRequest,
                Config = (),
                Response = actix_web::dev::ServiceResponse<impl actix_web::body::MessageBody>,
                Error = actix_web::Error,
                InitError = (),
            >,
        >,
        Vec<(String, String)>,
    ) {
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

        let mut user_ids = Vec::new();
        for username in usernames {
            let user_repo = UserRepository::new(database.connection());
            let user = user_repo
                .create(username, &format!("{}@test.com", username), "hash")
                .await
                .unwrap();
            user_ids.push((username.to_string(), user.id.as_uuid().to_string()));
        }

        let config = ServerConfig::default();
        let state = AppState::new(database, config);
        (
            App::new()
                .app_data(web::Data::new(state))
                .configure(routes::configure),
            user_ids,
        )
    }

    fn get_user_id(users: &[(String, String)], name: &str) -> String {
        users
            .iter()
            .find(|(n, _)| n == name)
            .map(|(_, id)| id.clone())
            .unwrap_or_else(|| panic!("user {} not found", name))
    }

    // =============================================================
    // Health endpoints
    // =============================================================

    #[actix_web::test]
    async fn test_health_endpoint() {
        let (app, _users) = create_test_app_with_users(&[]).await;
        let app = test::init_service(app).await;
        let req = test::TestRequest::get().uri("/health").to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 200);
        let body: serde_json::Value = test::read_body_json(resp).await;
        assert_eq!(body["status"], "healthy");
    }

    #[actix_web::test]
    async fn test_ready_endpoint() {
        let (app, _users) = create_test_app_with_users(&[]).await;
        let app = test::init_service(app).await;
        let req = test::TestRequest::get().uri("/ready").to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 200);
    }

    #[actix_web::test]
    async fn test_diagnostics_endpoint() {
        let (app, _users) = create_test_app_with_users(&[]).await;
        let app = test::init_service(app).await;
        let req = test::TestRequest::get()
            .uri("/api/v1/diagnostics")
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 200);
        let body: serde_json::Value = test::read_body_json(resp).await;
        assert_eq!(body["database"]["backend"], "sqlite");
    }

    // =============================================================
    // Organisation endpoints
    // =============================================================

    #[actix_web::test]
    async fn test_create_organisation() {
        let (app, users) = create_test_app_with_users(&["alice"]).await;
        let app = test::init_service(app).await;
        let user_id = get_user_id(&users, "alice");
        let body = serde_json::json!({"slug": "acme", "name": "Acme Corp"});
        let req = test::TestRequest::post()
            .uri("/api/v1/organisations")
            .insert_header(("X-User-Id", user_id))
            .set_json(&body)
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 201);
        let body: serde_json::Value = test::read_body_json(resp).await;
        assert_eq!(body["slug"], "acme");
    }

    #[actix_web::test]
    async fn test_create_organisation_missing_header() {
        let (app, _users) = create_test_app_with_users(&[]).await;
        let app = test::init_service(app).await;
        let body = serde_json::json!({"slug": "acme", "name": "Acme Corp"});
        let req = test::TestRequest::post()
            .uri("/api/v1/organisations")
            .set_json(&body)
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 422);
    }

    #[actix_web::test]
    async fn test_get_organisation_not_member() {
        let (app, users) = create_test_app_with_users(&["owner", "outsider"]).await;
        let app = test::init_service(app).await;
        let owner_id = get_user_id(&users, "owner");
        let outsider_id = get_user_id(&users, "outsider");
        let body = serde_json::json!({"slug": "acme", "name": "Acme Corp"});
        let req = test::TestRequest::post()
            .uri("/api/v1/organisations")
            .insert_header(("X-User-Id", owner_id))
            .set_json(&body)
            .to_request();
        let resp = test::call_service(&app, req).await;
        let created: serde_json::Value = test::read_body_json(resp).await;
        let org_id = created["id"].as_str().unwrap();
        let uri = format!("/api/v1/organisations/{}", org_id);
        let req = test::TestRequest::get()
            .uri(&uri)
            .insert_header(("X-User-Id", outsider_id))
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 403);
    }

    #[actix_web::test]
    async fn test_add_membership_not_owner() {
        let (app, users) = create_test_app_with_users(&["owner", "dev", "newmember"]).await;
        let app = test::init_service(app).await;
        let owner_id = get_user_id(&users, "owner");
        let developer_id = get_user_id(&users, "dev");
        let new_member_id = get_user_id(&users, "newmember");
        let body = serde_json::json!({"slug": "acme", "name": "Acme Corp"});
        let req = test::TestRequest::post()
            .uri("/api/v1/organisations")
            .insert_header(("X-User-Id", owner_id.clone()))
            .set_json(&body)
            .to_request();
        let resp = test::call_service(&app, req).await;
        let created: serde_json::Value = test::read_body_json(resp).await;
        let org_id = created["id"].as_str().unwrap();
        // Add developer
        let add_body = serde_json::json!({"user_id": developer_id.clone(), "role": "developer"});
        let uri = format!("/api/v1/organisations/{}/members", org_id);
        let req = test::TestRequest::post()
            .uri(&uri)
            .insert_header(("X-User-Id", owner_id))
            .set_json(&add_body)
            .to_request();
        let _ = test::call_service(&app, req).await;
        // Developer tries to add another member (should fail)
        let add_body2 = serde_json::json!({"user_id": new_member_id, "role": "reporter"});
        let req = test::TestRequest::post()
            .uri(&uri)
            .insert_header(("X-User-Id", developer_id))
            .set_json(&add_body2)
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 403);
    }

    #[actix_web::test]
    async fn test_project_permission_check() {
        let (app, users) = create_test_app_with_users(&["owner", "dev"]).await;
        let app = test::init_service(app).await;
        let owner_id = get_user_id(&users, "owner");
        let developer_id = get_user_id(&users, "dev");
        let body = serde_json::json!({"slug": "acme", "name": "Acme Corp"});
        let req = test::TestRequest::post()
            .uri("/api/v1/organisations")
            .insert_header(("X-User-Id", owner_id.clone()))
            .set_json(&body)
            .to_request();
        let resp = test::call_service(&app, req).await;
        let created: serde_json::Value = test::read_body_json(resp).await;
        let org_id = created["id"].as_str().unwrap();
        let add_body = serde_json::json!({"user_id": developer_id.clone(), "role": "developer"});
        let uri = format!("/api/v1/organisations/{}/members", org_id);
        let req = test::TestRequest::post()
            .uri(&uri)
            .insert_header(("X-User-Id", owner_id))
            .set_json(&add_body)
            .to_request();
        let _ = test::call_service(&app, req).await;
        // Developer tries to create project (should fail - needs ManageProject)
        let project_body = serde_json::json!({"slug": "my-project", "name": "My Project"});
        let projects_uri = format!("/api/v1/organisations/{}/projects", org_id);
        let req = test::TestRequest::post()
            .uri(&projects_uri)
            .insert_header(("X-User-Id", developer_id))
            .set_json(&project_body)
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 403);
    }

    // =============================================================
    // Last-owner demotion protection
    // =============================================================

    #[actix_web::test]
    async fn test_cannot_demote_last_owner() {
        let (app, users) = create_test_app_with_users(&["owner"]).await;
        let app = test::init_service(app).await;
        let owner_id = get_user_id(&users, "owner");
        let body = serde_json::json!({"slug": "acme", "name": "Acme Corp"});
        let req = test::TestRequest::post()
            .uri("/api/v1/organisations")
            .insert_header(("X-User-Id", owner_id.clone()))
            .set_json(&body)
            .to_request();
        let resp = test::call_service(&app, req).await;
        let created: serde_json::Value = test::read_body_json(resp).await;
        let org_id = created["id"].as_str().unwrap();
        // Get the owner's membership ID
        let uri = format!("/api/v1/organisations/{}/members", org_id);
        let req = test::TestRequest::get()
            .uri(&uri)
            .insert_header(("X-User-Id", owner_id.clone()))
            .to_request();
        let resp = test::call_service(&app, req).await;
        let body: serde_json::Value = test::read_body_json(resp).await;
        let membership_id = body.as_array().unwrap()[0]["id"].as_str().unwrap();
        // Try to demote the last owner (should fail)
        let update_body = serde_json::json!({"role": "developer"});
        let uri = format!("/api/v1/organisations/{}/members/{}", org_id, membership_id);
        let req = test::TestRequest::put()
            .uri(&uri)
            .insert_header(("X-User-Id", owner_id))
            .set_json(&update_body)
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 422); // InvalidOperation
    }
    // =============================================================
    // Repository endpoints
    // =============================================================

    #[actix_web::test]
    async fn test_create_repository() {
        let (app, users) = create_test_app_with_users(&["owner"]).await;
        let app = test::init_service(app).await;
        let owner_id = get_user_id(&users, "owner");
        let body = serde_json::json!({"slug": "acme", "name": "Acme Corp"});
        let req = test::TestRequest::post()
            .uri("/api/v1/organisations")
            .insert_header(("X-User-Id", owner_id.clone()))
            .set_json(&body)
            .to_request();
        let resp = test::call_service(&app, req).await;
        let created: serde_json::Value = test::read_body_json(resp).await;
        let org_id = created["id"].as_str().unwrap();
        let body = serde_json::json!({"slug": "proj", "name": "Proj"});
        let uri = format!("/api/v1/organisations/{}/projects", org_id);
        let req = test::TestRequest::post()
            .uri(&uri)
            .insert_header(("X-User-Id", owner_id.clone()))
            .set_json(&body)
            .to_request();
        let resp = test::call_service(&app, req).await;
        let created: serde_json::Value = test::read_body_json(resp).await;
        let project_id = created["id"].as_str().unwrap();
        let body = serde_json::json!({"slug": "my-repo", "visibility": "private"});
        let uri = format!("/api/v1/projects/{}/repos", project_id);
        let req = test::TestRequest::post()
            .uri(&uri)
            .insert_header(("X-User-Id", owner_id))
            .set_json(&body)
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 201);
        let body: serde_json::Value = test::read_body_json(resp).await;
        assert_eq!(body["slug"], "my-repo");
    }

    #[actix_web::test]
    async fn test_repository_permission_check() {
        let (app, users) = create_test_app_with_users(&["owner", "dev"]).await;
        let app = test::init_service(app).await;
        let owner_id = get_user_id(&users, "owner");
        let developer_id = get_user_id(&users, "dev");
        let body = serde_json::json!({"slug": "acme", "name": "Acme Corp"});
        let req = test::TestRequest::post()
            .uri("/api/v1/organisations")
            .insert_header(("X-User-Id", owner_id.clone()))
            .set_json(&body)
            .to_request();
        let resp = test::call_service(&app, req).await;
        let created: serde_json::Value = test::read_body_json(resp).await;
        let org_id = created["id"].as_str().unwrap();
        let add_body = serde_json::json!({"user_id": developer_id.clone(), "role": "developer"});
        let uri = format!("/api/v1/organisations/{}/members", org_id);
        let req = test::TestRequest::post()
            .uri(&uri)
            .insert_header(("X-User-Id", owner_id.clone()))
            .set_json(&add_body)
            .to_request();
        let _ = test::call_service(&app, req).await;
        let body = serde_json::json!({"slug": "proj", "name": "Proj"});
        let uri = format!("/api/v1/organisations/{}/projects", org_id);
        let req = test::TestRequest::post()
            .uri(&uri)
            .insert_header(("X-User-Id", owner_id))
            .set_json(&body)
            .to_request();
        let resp = test::call_service(&app, req).await;
        let created: serde_json::Value = test::read_body_json(resp).await;
        let project_id = created["id"].as_str().unwrap();
        // Developer tries to create repo (should fail)
        let body = serde_json::json!({"slug": "my-repo", "visibility": "private"});
        let uri = format!("/api/v1/projects/{}/repos", project_id);
        let req = test::TestRequest::post()
            .uri(&uri)
            .insert_header(("X-User-Id", developer_id))
            .set_json(&body)
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 403);
    }

    // =============================================================
    // Issue endpoints
    // =============================================================

    #[actix_web::test]
    async fn test_create_issue() {
        let (app, users) = create_test_app_with_users(&["owner"]).await;
        let app = test::init_service(app).await;
        let owner_id = get_user_id(&users, "owner");
        // Create org -> project -> repo
        let body = serde_json::json!({"slug": "acme", "name": "Acme Corp"});
        let req = test::TestRequest::post()
            .uri("/api/v1/organisations")
            .insert_header(("X-User-Id", owner_id.clone()))
            .set_json(&body)
            .to_request();
        let resp = test::call_service(&app, req).await;
        let created: serde_json::Value = test::read_body_json(resp).await;
        let org_id = created["id"].as_str().unwrap();
        let body = serde_json::json!({"slug": "proj", "name": "Proj"});
        let uri = format!("/api/v1/organisations/{}/projects", org_id);
        let req = test::TestRequest::post()
            .uri(&uri)
            .insert_header(("X-User-Id", owner_id.clone()))
            .set_json(&body)
            .to_request();
        let resp = test::call_service(&app, req).await;
        let created: serde_json::Value = test::read_body_json(resp).await;
        let project_id = created["id"].as_str().unwrap();
        let body = serde_json::json!({"slug": "repo", "visibility": "private"});
        let uri = format!("/api/v1/projects/{}/repos", project_id);
        let req = test::TestRequest::post()
            .uri(&uri)
            .insert_header(("X-User-Id", owner_id.clone()))
            .set_json(&body)
            .to_request();
        let resp = test::call_service(&app, req).await;
        let created: serde_json::Value = test::read_body_json(resp).await;
        let repo_id = created["id"].as_str().unwrap();
        // Create issue
        let body = serde_json::json!({"title": "Bug report", "body": "Something is broken"});
        let uri = format!("/api/v1/repos/{}/issues", repo_id);
        let req = test::TestRequest::post()
            .uri(&uri)
            .insert_header(("X-User-Id", owner_id))
            .set_json(&body)
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 201);
        let body: serde_json::Value = test::read_body_json(resp).await;
        assert_eq!(body["title"], "Bug report");
        assert_eq!(body["state"], "open");
    }

    #[actix_web::test]
    async fn test_issue_permission_check() {
        let (app, users) = create_test_app_with_users(&["owner", "guest"]).await;
        let app = test::init_service(app).await;
        let owner_id = get_user_id(&users, "owner");
        let guest_id = get_user_id(&users, "guest");
        // Owner creates org, project, repo
        let body = serde_json::json!({"slug": "acme", "name": "Acme Corp"});
        let req = test::TestRequest::post()
            .uri("/api/v1/organisations")
            .insert_header(("X-User-Id", owner_id.clone()))
            .set_json(&body)
            .to_request();
        let resp = test::call_service(&app, req).await;
        let created: serde_json::Value = test::read_body_json(resp).await;
        let org_id = created["id"].as_str().unwrap();
        // Add guest as guest role
        let add_body = serde_json::json!({"user_id": guest_id.clone(), "role": "guest"});
        let uri = format!("/api/v1/organisations/{}/members", org_id);
        let req = test::TestRequest::post()
            .uri(&uri)
            .insert_header(("X-User-Id", owner_id.clone()))
            .set_json(&add_body)
            .to_request();
        let _ = test::call_service(&app, req).await;
        let body = serde_json::json!({"slug": "proj", "name": "Proj"});
        let uri = format!("/api/v1/organisations/{}/projects", org_id);
        let req = test::TestRequest::post()
            .uri(&uri)
            .insert_header(("X-User-Id", owner_id.clone()))
            .set_json(&body)
            .to_request();
        let resp = test::call_service(&app, req).await;
        let created: serde_json::Value = test::read_body_json(resp).await;
        let project_id = created["id"].as_str().unwrap();
        let body = serde_json::json!({"slug": "repo", "visibility": "private"});
        let uri = format!("/api/v1/projects/{}/repos", project_id);
        let req = test::TestRequest::post()
            .uri(&uri)
            .insert_header(("X-User-Id", owner_id))
            .set_json(&body)
            .to_request();
        let resp = test::call_service(&app, req).await;
        let created: serde_json::Value = test::read_body_json(resp).await;
        let repo_id = created["id"].as_str().unwrap();
        // Guest tries to create issue (should fail)
        let body = serde_json::json!({"title": "Issue", "body": "body"});
        let uri = format!("/api/v1/repos/{}/issues", repo_id);
        let req = test::TestRequest::post()
            .uri(&uri)
            .insert_header(("X-User-Id", guest_id))
            .set_json(&body)
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 403);
    }

    // =============================================================
    // Comment endpoints
    // =============================================================

    #[actix_web::test]
    async fn test_create_comment() {
        let (app, users) = create_test_app_with_users(&["owner"]).await;
        let app = test::init_service(app).await;
        let owner_id = get_user_id(&users, "owner");
        // Create org -> project -> repo -> issue -> comment
        let body = serde_json::json!({"slug": "acme", "name": "Acme Corp"});
        let req = test::TestRequest::post()
            .uri("/api/v1/organisations")
            .insert_header(("X-User-Id", owner_id.clone()))
            .set_json(&body)
            .to_request();
        let resp = test::call_service(&app, req).await;
        let created: serde_json::Value = test::read_body_json(resp).await;
        let org_id = created["id"].as_str().unwrap();
        let body = serde_json::json!({"slug": "proj", "name": "Proj"});
        let uri = format!("/api/v1/organisations/{}/projects", org_id);
        let req = test::TestRequest::post()
            .uri(&uri)
            .insert_header(("X-User-Id", owner_id.clone()))
            .set_json(&body)
            .to_request();
        let resp = test::call_service(&app, req).await;
        let created: serde_json::Value = test::read_body_json(resp).await;
        let project_id = created["id"].as_str().unwrap();
        let body = serde_json::json!({"slug": "repo", "visibility": "private"});
        let uri = format!("/api/v1/projects/{}/repos", project_id);
        let req = test::TestRequest::post()
            .uri(&uri)
            .insert_header(("X-User-Id", owner_id.clone()))
            .set_json(&body)
            .to_request();
        let resp = test::call_service(&app, req).await;
        let created: serde_json::Value = test::read_body_json(resp).await;
        let repo_id = created["id"].as_str().unwrap();
        let body = serde_json::json!({"title": "Issue", "body": "body"});
        let uri = format!("/api/v1/repos/{}/issues", repo_id);
        let req = test::TestRequest::post()
            .uri(&uri)
            .insert_header(("X-User-Id", owner_id.clone()))
            .set_json(&body)
            .to_request();
        let resp = test::call_service(&app, req).await;
        let created: serde_json::Value = test::read_body_json(resp).await;
        let issue_id = created["id"].as_str().unwrap();
        // Create comment
        let body = serde_json::json!({"body": "Nice issue!"});
        let uri = format!("/api/v1/issues/{}/comments", issue_id);
        let req = test::TestRequest::post()
            .uri(&uri)
            .insert_header(("X-User-Id", owner_id))
            .set_json(&body)
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 201);
        let body: serde_json::Value = test::read_body_json(resp).await;
        assert_eq!(body["body"], "Nice issue!");
        assert_eq!(body["issue_id"], issue_id);
    }
}
