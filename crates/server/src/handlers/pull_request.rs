//! HTTP handlers for pull requests.
//!
//! All handlers authenticate via session cookie and delegate to `PullRequestService`
//! which enforces permission checks.

use actix_web::{HttpResponse, get, web};
use serde::Serialize;
use sourcelab_domain::{PullRequest, PullRequestState};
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
