//! Server integration tests.

#[cfg(test)]
mod tests {
    use actix_web::{App, test, web};
    use sourcelab_database::{Database, DatabaseConfig};
    use sourcelab_server::{AppState, ServerConfig, routes};
    use uuid::Uuid;

    /// Creates a test app with in-memory database.
    async fn create_test_app() -> App<
        impl actix_web::dev::ServiceFactory<
            actix_web::dev::ServiceRequest,
            Config = (),
            Response = actix_web::dev::ServiceResponse<impl actix_web::body::MessageBody>,
            Error = actix_web::Error,
            InitError = (),
        >,
    > {
        let db_config = DatabaseConfig {
            url: "sqlite::memory:".to_string(),
            max_connections: 1,
            min_connections: 1,
            ..Default::default()
        };
        let database = Database::new(db_config).await.unwrap();
        database.apply_sqlite_pragmas().await.unwrap();

        // Run migrations to create tables
        sourcelab_migration::run_migrations(database.connection()).await.unwrap();

        let config = ServerConfig::default();
        let state = AppState::new(database, config);

        App::new()
            .app_data(web::Data::new(state))
            .configure(routes::configure)
    }

    fn user_header(user_id: &str) -> (&'static str, String) {
        ("X-User-Id", user_id.to_string())
    }

    // =============================================================
    // Health endpoints
    // =============================================================

    #[actix_web::test]
    async fn test_health_endpoint() {
        let app = test::init_service(create_test_app().await).await;
        let req = test::TestRequest::get().uri("/health").to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 200);

        let body: serde_json::Value = test::read_body_json(resp).await;
        assert_eq!(body["status"], "healthy");
        assert!(body["version"].is_string());
    }

    #[actix_web::test]
    async fn test_ready_endpoint() {
        let app = test::init_service(create_test_app().await).await;
        let req = test::TestRequest::get().uri("/ready").to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 200);

        let body: serde_json::Value = test::read_body_json(resp).await;
        assert_eq!(body["status"], "healthy");
        assert!(body["components"].is_array());
    }

    #[actix_web::test]
    async fn test_diagnostics_endpoint() {
        let app = test::init_service(create_test_app().await).await;
        let req = test::TestRequest::get()
            .uri("/api/v1/diagnostics")
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 200);

        let body: serde_json::Value = test::read_body_json(resp).await;
        assert_eq!(body["database"]["backend"], "sqlite");
        assert_eq!(body["lore_integration"]["status"], "blocked");
    }

    // =============================================================
    // Organisation endpoints
    // =============================================================

    #[actix_web::test]
    async fn test_create_organisation() {
        let app = test::init_service(create_test_app().await).await;
        let user_id = Uuid::new_v4().to_string();

        let body = serde_json::json!({
            "slug": "acme",
            "name": "Acme Corp"
        });

        let req = test::TestRequest::post()
            .uri("/api/v1/organisations")
            .insert_header(("X-User-Id", &user_id))
            .set_json(&body)
            .to_request();

        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 201);

        let body: serde_json::Value = test::read_body_json(resp).await;
        assert_eq!(body["slug"], "acme");
        assert_eq!(body["name"], "Acme Corp");
        assert!(body["id"].is_string());
    }

    #[actix_web::test]
    async fn test_list_organisations() {
        let app = test::init_service(create_test_app().await).await;
        let user_id = Uuid::new_v4().to_string();

        // Create an organisation first
        let body = serde_json::json!({
            "slug": "test-org",
            "name": "Test Org"
        });

        let req = test::TestRequest::post()
            .uri("/api/v1/organisations")
            .insert_header(("X-User-Id", &user_id))
            .set_json(&body)
            .to_request();
        let _ = test::call_service(&app, req).await;

        // List organisations
        let req = test::TestRequest::get()
            .uri("/api/v1/organisations")
            .insert_header(("X-User-Id", &user_id))
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 200);

        let body: serde_json::Value = test::read_body_json(resp).await;
        assert!(body.is_array());
        assert!(body.as_array().unwrap().len() >= 1);
    }

    #[actix_web::test]
    async fn test_create_organisation_missing_header() {
        let app = test::init_service(create_test_app().await).await;

        let body = serde_json::json!({
            "slug": "acme",
            "name": "Acme Corp"
        });

        let req = test::TestRequest::post()
            .uri("/api/v1/organisations")
            .set_json(&body)
            .to_request();

        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 422); // Unprocessable Entity
    }

    #[actix_web::test]
    async fn test_get_organisation() {
        let app = test::init_service(create_test_app().await).await;
        let user_id = Uuid::new_v4().to_string();

        // Create organisation
        let body = serde_json::json!({
            "slug": "acme",
            "name": "Acme Corp"
        });
        let req = test::TestRequest::post()
            .uri("/api/v1/organisations")
            .insert_header(("X-User-Id", &user_id))
            .set_json(&body)
            .to_request();
        let resp = test::call_service(&app, req).await;
        let created: serde_json::Value = test::read_body_json(resp).await;
        let org_id = created["id"].as_str().unwrap();

        // Get organisation
        let uri = format!("/api/v1/organisations/{}", org_id);
        let req = test::TestRequest::get()
            .uri(&uri)
            .insert_header(("X-User-Id", &user_id))
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 200);

        let body: serde_json::Value = test::read_body_json(resp).await;
        assert_eq!(body["slug"], "acme");
        assert_eq!(body["name"], "Acme Corp");
    }

    #[actix_web::test]
    async fn test_get_organisation_not_member() {
        let app = test::init_service(create_test_app().await).await;
        let owner_id = Uuid::new_v4().to_string();
        let outsider_id = Uuid::new_v4().to_string();

        // Create organisation as owner
        let body = serde_json::json!({
            "slug": "acme",
            "name": "Acme Corp"
        });
        let req = test::TestRequest::post()
            .uri("/api/v1/organisations")
            .insert_header(("X-User-Id", &owner_id))
            .set_json(&body)
            .to_request();
        let resp = test::call_service(&app, req).await;
        let created: serde_json::Value = test::read_body_json(resp).await;
        let org_id = created["id"].as_str().unwrap();

        // Try to get as non-member
        let uri = format!("/api/v1/organisations/{}", org_id);
        let req = test::TestRequest::get()
            .uri(&uri)
            .insert_header(("X-User-Id", &outsider_id))
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 422); // InvalidOperation -> 422
    }

    #[actix_web::test]
    async fn test_update_organisation() {
        let app = test::init_service(create_test_app().await).await;
        let user_id = Uuid::new_v4().to_string();

        // Create organisation
        let body = serde_json::json!({
            "slug": "acme",
            "name": "Acme Corp"
        });
        let req = test::TestRequest::post()
            .uri("/api/v1/organisations")
            .insert_header(("X-User-Id", &user_id))
            .set_json(&body)
            .to_request();
        let resp = test::call_service(&app, req).await;
        let created: serde_json::Value = test::read_body_json(resp).await;
        let org_id = created["id"].as_str().unwrap();

        // Update organisation
        let update_body = serde_json::json!({
            "slug": "acme-updated",
            "name": "Acme Corporation"
        });
        let uri = format!("/api/v1/organisations/{}", org_id);
        let req = test::TestRequest::put()
            .uri(&uri)
            .insert_header(("X-User-Id", &user_id))
            .set_json(&update_body)
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 200);

        let body: serde_json::Value = test::read_body_json(resp).await;
        assert_eq!(body["slug"], "acme-updated");
        assert_eq!(body["name"], "Acme Corporation");
    }

    #[actix_web::test]
    async fn test_delete_organisation() {
        let app = test::init_service(create_test_app().await).await;
        let user_id = Uuid::new_v4().to_string();

        // Create organisation
        let body = serde_json::json!({
            "slug": "acme",
            "name": "Acme Corp"
        });
        let req = test::TestRequest::post()
            .uri("/api/v1/organisations")
            .insert_header(("X-User-Id", &user_id))
            .set_json(&body)
            .to_request();
        let resp = test::call_service(&app, req).await;
        let created: serde_json::Value = test::read_body_json(resp).await;
        let org_id = created["id"].as_str().unwrap();

        // Delete organisation
        let uri = format!("/api/v1/organisations/{}", org_id);
        let req = test::TestRequest::delete()
            .uri(&uri)
            .insert_header(("X-User-Id", &user_id))
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 204);

        // Verify it's gone
        let req = test::TestRequest::get()
            .uri(&uri)
            .insert_header(("X-User-Id", &user_id))
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 404);
    }

    // =============================================================
    // Membership endpoints
    // =============================================================

    #[actix_web::test]
    async fn test_list_memberships() {
        let app = test::init_service(create_test_app().await).await;
        let user_id = Uuid::new_v4().to_string();

        // Create organisation
        let body = serde_json::json!({
            "slug": "acme",
            "name": "Acme Corp"
        });
        let req = test::TestRequest::post()
            .uri("/api/v1/organisations")
            .insert_header(("X-User-Id", &user_id))
            .set_json(&body)
            .to_request();
        let resp = test::call_service(&app, req).await;
        let created: serde_json::Value = test::read_body_json(resp).await;
        let org_id = created["id"].as_str().unwrap();

        // List members
        let uri = format!("/api/v1/organisations/{}/members", org_id);
        let req = test::TestRequest::get()
            .uri(&uri)
            .insert_header(("X-User-Id", &user_id))
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 200);

        let body: serde_json::Value = test::read_body_json(resp).await;
        assert!(body.is_array());
        assert_eq!(body.as_array().unwrap().len(), 1); // Owner is the only member
    }

    #[actix_web::test]
    async fn test_add_membership() {
        let app = test::init_service(create_test_app().await).await;
        let owner_id = Uuid::new_v4().to_string();
        let new_member_id = Uuid::new_v4().to_string();

        // Create organisation
        let body = serde_json::json!({
            "slug": "acme",
            "name": "Acme Corp"
        });
        let req = test::TestRequest::post()
            .uri("/api/v1/organisations")
            .insert_header(("X-User-Id", &owner_id))
            .set_json(&body)
            .to_request();
        let resp = test::call_service(&app, req).await;
        let created: serde_json::Value = test::read_body_json(resp).await;
        let org_id = created["id"].as_str().unwrap();

        // Add member
        let add_body = serde_json::json!({
            "user_id": new_member_id,
            "role": "developer"
        });
        let uri = format!("/api/v1/organisations/{}/members", org_id);
        let req = test::TestRequest::post()
            .uri(&uri)
            .insert_header(("X-User-Id", &owner_id))
            .set_json(&add_body)
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 201);

        let body: serde_json::Value = test::read_body_json(resp).await;
        assert_eq!(body["role"], "developer");
    }

    #[actix_web::test]
    async fn test_add_membership_not_owner() {
        let app = test::init_service(create_test_app().await).await;
        let owner_id = Uuid::new_v4().to_string();
        let developer_id = Uuid::new_v4().to_string();
        let new_member_id = Uuid::new_v4().to_string();

        // Create organisation
        let body = serde_json::json!({
            "slug": "acme",
            "name": "Acme Corp"
        });
        let req = test::TestRequest::post()
            .uri("/api/v1/organisations")
            .insert_header(("X-User-Id", &owner_id))
            .set_json(&body)
            .to_request();
        let resp = test::call_service(&app, req).await;
        let created: serde_json::Value = test::read_body_json(resp).await;
        let org_id = created["id"].as_str().unwrap();

        // Add developer as member
        let add_body = serde_json::json!({
            "user_id": developer_id,
            "role": "developer"
        });
        let uri = format!("/api/v1/organisations/{}/members", org_id);
        let req = test::TestRequest::post()
            .uri(&uri)
            .insert_header(("X-User-Id", &owner_id))
            .set_json(&add_body)
            .to_request();
        let _ = test::call_service(&app, req).await;

        // Developer tries to add another member (should fail)
        let add_body2 = serde_json::json!({
            "user_id": new_member_id,
            "role": "reporter"
        });
        let req = test::TestRequest::post()
            .uri(&uri)
            .insert_header(("X-User-Id", &developer_id))
            .set_json(&add_body2)
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 422); // InvalidOperation -> 422
    }

    // =============================================================
    // Project endpoints
    // =============================================================

    #[actix_web::test]
    async fn test_create_project() {
        let app = test::init_service(create_test_app().await).await;
        let user_id = Uuid::new_v4().to_string();

        // Create organisation
        let body = serde_json::json!({
            "slug": "acme",
            "name": "Acme Corp"
        });
        let req = test::TestRequest::post()
            .uri("/api/v1/organisations")
            .insert_header(("X-User-Id", &user_id))
            .set_json(&body)
            .to_request();
        let resp = test::call_service(&app, req).await;
        let created: serde_json::Value = test::read_body_json(resp).await;
        let org_id = created["id"].as_str().unwrap();

        // Create project
        let project_body = serde_json::json!({
            "slug": "my-project",
            "name": "My Project"
        });
        let uri = format!("/api/v1/organisations/{}/projects", org_id);
        let req = test::TestRequest::post()
            .uri(&uri)
            .insert_header(("X-User-Id", &user_id))
            .set_json(&project_body)
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 201);

        let body: serde_json::Value = test::read_body_json(resp).await;
        assert_eq!(body["slug"], "my-project");
        assert_eq!(body["name"], "My Project");
        assert_eq!(body["organisation_id"], org_id);
    }

    #[actix_web::test]
    async fn test_list_projects() {
        let app = test::init_service(create_test_app().await).await;
        let user_id = Uuid::new_v4().to_string();

        // Create organisation
        let body = serde_json::json!({
            "slug": "acme",
            "name": "Acme Corp"
        });
        let req = test::TestRequest::post()
            .uri("/api/v1/organisations")
            .insert_header(("X-User-Id", &user_id))
            .set_json(&body)
            .to_request();
        let resp = test::call_service(&app, req).await;
        let created: serde_json::Value = test::read_body_json(resp).await;
        let org_id = created["id"].as_str().unwrap();

        // Create project
        let project_body = serde_json::json!({
            "slug": "my-project",
            "name": "My Project"
        });
        let uri = format!("/api/v1/organisations/{}/projects", org_id);
        let req = test::TestRequest::post()
            .uri(&uri)
            .insert_header(("X-User-Id", &user_id))
            .set_json(&project_body)
            .to_request();
        let _ = test::call_service(&app, req).await;

        // List projects
        let req = test::TestRequest::get()
            .uri(&uri)
            .insert_header(("X-User-Id", &user_id))
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 200);

        let body: serde_json::Value = test::read_body_json(resp).await;
        assert!(body.is_array());
        assert_eq!(body.as_array().unwrap().len(), 1);
    }

    #[actix_web::test]
    async fn test_get_project() {
        let app = test::init_service(create_test_app().await).await;
        let user_id = Uuid::new_v4().to_string();

        // Create organisation
        let body = serde_json::json!({
            "slug": "acme",
            "name": "Acme Corp"
        });
        let req = test::TestRequest::post()
            .uri("/api/v1/organisations")
            .insert_header(("X-User-Id", &user_id))
            .set_json(&body)
            .to_request();
        let resp = test::call_service(&app, req).await;
        let created: serde_json::Value = test::read_body_json(resp).await;
        let org_id = created["id"].as_str().unwrap();

        // Create project
        let project_body = serde_json::json!({
            "slug": "my-project",
            "name": "My Project"
        });
        let projects_uri = format!("/api/v1/organisations/{}/projects", org_id);
        let req = test::TestRequest::post()
            .uri(&projects_uri)
            .insert_header(("X-User-Id", &user_id))
            .set_json(&project_body)
            .to_request();
        let resp = test::call_service(&app, req).await;
        let created_project: serde_json::Value = test::read_body_json(resp).await;
        let project_id = created_project["id"].as_str().unwrap();

        // Get project
        let uri = format!(
            "/api/v1/organisations/{}/projects/{}",
            org_id, project_id
        );
        let req = test::TestRequest::get()
            .uri(&uri)
            .insert_header(("X-User-Id", &user_id))
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 200);

        let body: serde_json::Value = test::read_body_json(resp).await;
        assert_eq!(body["slug"], "my-project");
        assert_eq!(body["name"], "My Project");
    }

    #[actix_web::test]
    async fn test_delete_project() {
        let app = test::init_service(create_test_app().await).await;
        let user_id = Uuid::new_v4().to_string();

        // Create organisation
        let body = serde_json::json!({
            "slug": "acme",
            "name": "Acme Corp"
        });
        let req = test::TestRequest::post()
            .uri("/api/v1/organisations")
            .insert_header(("X-User-Id", &user_id))
            .set_json(&body)
            .to_request();
        let resp = test::call_service(&app, req).await;
        let created: serde_json::Value = test::read_body_json(resp).await;
        let org_id = created["id"].as_str().unwrap();

        // Create project
        let project_body = serde_json::json!({
            "slug": "my-project",
            "name": "My Project"
        });
        let projects_uri = format!("/api/v1/organisations/{}/projects", org_id);
        let req = test::TestRequest::post()
            .uri(&projects_uri)
            .insert_header(("X-User-Id", &user_id))
            .set_json(&project_body)
            .to_request();
        let resp = test::call_service(&app, req).await;
        let created_project: serde_json::Value = test::read_body_json(resp).await;
        let project_id = created_project["id"].as_str().unwrap();

        // Delete project
        let uri = format!(
            "/api/v1/organisations/{}/projects/{}",
            org_id, project_id
        );
        let req = test::TestRequest::delete()
            .uri(&uri)
            .insert_header(("X-User-Id", &user_id))
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 204);
    }

    #[actix_web::test]
    async fn test_project_permission_check() {
        let app = test::init_service(create_test_app().await).await;
        let owner_id = Uuid::new_v4().to_string();
        let developer_id = Uuid::new_v4().to_string();

        // Create organisation
        let body = serde_json::json!({
            "slug": "acme",
            "name": "Acme Corp"
        });
        let req = test::TestRequest::post()
            .uri("/api/v1/organisations")
            .insert_header(("X-User-Id", &owner_id))
            .set_json(&body)
            .to_request();
        let resp = test::call_service(&app, req).await;
        let created: serde_json::Value = test::read_body_json(resp).await;
        let org_id = created["id"].as_str().unwrap();

        // Add developer as member
        let add_body = serde_json::json!({
            "user_id": developer_id,
            "role": "developer"
        });
        let members_uri = format!("/api/v1/organisations/{}/members", org_id);
        let req = test::TestRequest::post()
            .uri(&members_uri)
            .insert_header(("X-User-Id", &owner_id))
            .set_json(&add_body)
            .to_request();
        let _ = test::call_service(&app, req).await;

        // Developer tries to create project (should fail - needs ManageProject)
        let project_body = serde_json::json!({
            "slug": "my-project",
            "name": "My Project"
        });
        let projects_uri = format!("/api/v1/organisations/{}/projects", org_id);
        let req = test::TestRequest::post()
            .uri(&projects_uri)
            .insert_header(("X-User-Id", &developer_id))
            .set_json(&project_body)
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 422); // InvalidOperation -> 422
    }
}
