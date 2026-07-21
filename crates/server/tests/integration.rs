//! Server unit tests.

#[cfg(test)]
mod tests {
    use actix_web::{test, App, web};
    use sourcelab_database::{Database, DatabaseConfig};
    use sourcelab_server::{AppState, ServerConfig, handlers, routes};

    /// Creates a test app with in-memory database.
    async fn create_test_app() -> impl actix_web::dev::ServiceFactory<
        actix_web::dev::ServiceRequest,
        Config = (),
        Response = actix_web::dev::ServiceResponse<impl actix_web::body::MessageBody>,
        Error = actix_web::Error,
        InitError = (),
    > {
        let db_config = DatabaseConfig {
            url: "sqlite::memory:".to_string(),
            max_connections: 1,
            min_connections: 1,
            ..Default::default()
        };
        let database = Database::new(db_config).await.unwrap();
        database.apply_sqlite_pragmas().await.unwrap();

        let config = ServerConfig::default();
        let state = AppState::new(database, config);

        App::new()
            .app_data(web::Data::new(state))
            .configure(routes::configure)
    }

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

    #[actix_web::test]
    async fn test_openapi_endpoint() {
        let app = test::init_service(create_test_app().await).await;
        let req = test::TestRequest::get()
            .uri("/api-docs/openapi.json")
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 200);

        let body: serde_json::Value = test::read_body_json(resp).await;
        assert!(body["openapi"].is_string());
        assert!(body["info"]["title"].is_string());
    }
}
