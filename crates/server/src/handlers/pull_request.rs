//! HTTP handlers for pull requests.
//!
//! All handlers authenticate via session cookie and delegate to `PullRequestService`
//! which enforces permission checks.

use actix_web::{HttpResponse, get, web};
use serde::Serialize;
use sourcelab_pull_requests::{PullRequest, PullRequestState};
use utoipa::ToSchema;

use crate::{error::AppError, services::PullRequestService, state::AppState};

/// Pull request response DTO.
#[derive(Debug, Serialize, ToSchema)]
pub struct PullRequestResponse {
    pub id: String,
    pub repository_id: String,
    pub title: String,
    pub description: String,
    pub state: PullRequestState,
    pub author_id: String,
    pub source_branch: String,
    pub target_branch: String,
    pub created_at: String,
    pub updated_at: String,
}

impl From<PullRequest> for PullRequestResponse {
    fn from(pr: PullRequest) -> Self {
        Self {
            id: pr.id.as_uuid().to_string(),
            repository_id: pr.repository_id.as_uuid().to_string(),
            title: pr.title,
            description: pr.description,
            state: pr.state,
            author_id: pr.author_id.as_uuid().to_string(),
            source_branch: pr.source_branch,
            target_branch: pr.target_branch,
            created_at: pr.created_at.to_rfc3339(),
            updated_at: pr.updated_at.to_rfc3339(),
        }
    }
}

/// List pull requests across repositories the authenticated user has access to.
///
/// Returns all pull requests from repositories the user can view.
/// Requires a valid session cookie.
#[utoipa::path(
    get,
    path = "/api/v1/user/pulls",
    tag = "pull_requests",
    responses(
        (status = 200, description = "List of pull requests", body = Vec<PullRequestResponse>),
        (status = 401, description = "Not authenticated")
    )
)]
#[get("/api/v1/user/pulls")]
pub async fn list_user_pull_requests(
    state: web::Data<AppState>,
    req: actix_web::HttpRequest,
) -> Result<HttpResponse, AppError> {
    let caller_id = state.authorize_request(&req).await?;

    let service = PullRequestService::new(&state.database);
    let pull_requests = service.list_for_user(caller_id).await?;

    let responses: Vec<PullRequestResponse> = pull_requests
        .into_iter()
        .map(PullRequestResponse::from)
        .collect();
    Ok(HttpResponse::Ok().json(responses))
}

#[cfg(test)]
mod tests {
    use actix_web::{App, test, web};
    use std::sync::Arc;
    use sourcelab_database::{Database, DatabaseConfig};
    use crate::{AppState, ServerConfig, routes};

    #[actix_web::test]
    async fn test_list_user_pull_requests_requires_auth() {
        let db_config = DatabaseConfig {
            url: "sqlite::memory:".to_string(), max_connections: 1, min_connections: 1, ..Default::default()
        };
        let database = Database::new(db_config).await.unwrap();
        database.apply_sqlite_pragmas().await.unwrap();
        sourcelab_migration::run_migrations(database.connection()).await.unwrap();
        let config = ServerConfig { public_url: "http://localhost:8080".to_string(), allowed_origins: vec!["http://localhost:8080".to_string()], ..Default::default() };
        let state = AppState::new(Arc::new(database), config, None);
        let app = test::init_service(
            App::new().app_data(web::Data::new(state)).configure(routes::configure)
        ).await;
        let req = test::TestRequest::get().uri("/api/v1/user/pulls").to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 401);
    }

    #[actix_web::test]
    async fn test_list_user_pull_requests_success() {
        let db_config = DatabaseConfig {
            url: "sqlite::memory:".to_string(), max_connections: 1, min_connections: 1, ..Default::default()
        };
        let database = Database::new(db_config).await.unwrap();
        database.apply_sqlite_pragmas().await.unwrap();
        sourcelab_migration::run_migrations(database.connection()).await.unwrap();
        let config = ServerConfig {
            public_url: "http://localhost:8080".to_string(),
            allowed_origins: vec!["http://localhost:8080".to_string()],
            ..Default::default()
        };
        let state = AppState::new(Arc::new(database), config, None);
        let app = test::init_service(
            App::new().app_data(web::Data::new(state)).configure(routes::configure)
        ).await;

        // Register a user to get a session cookie
        let body = serde_json::json!({
            "username": "puller",
            "email": "puller@test.com",
            "password": "testpassword123"
        });
        let req = test::TestRequest::post()
            .uri("/api/v1/auth/register")
            .insert_header(("Origin", "http://localhost:8080"))
            .set_json(&body)
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 201);

        // Extract session cookie
        let all_cookies: Vec<String> = resp
            .headers()
            .get_all("set-cookie")
            .filter_map(|v| v.to_str().ok().map(|s| s.to_string()))
            .collect();
        let session = all_cookies
            .iter()
            .find(|c| c.contains("sourcelab_session"))
            .unwrap()
            .split(';')
            .next()
            .unwrap()
            .split_once('=')
            .unwrap()
            .1
            .to_string();

        // Call the pull requests endpoint
        let req = test::TestRequest::get()
            .uri("/api/v1/user/pulls")
            .cookie(actix_web::cookie::Cookie::new("sourcelab_session", session))
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 200);

        // Should return empty list
        let body: serde_json::Value = test::read_body_json(resp).await;
        assert_eq!(body, serde_json::json!([]), "expected empty pull requests");
    }
}
