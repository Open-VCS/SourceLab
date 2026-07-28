//! HTTP handlers for Lore repository browsing and content operations.
//!
//! These handlers provide authenticated access to repository content via the
//! managed Lore server. All operations require a valid session cookie and
//! repository membership.

use actix_web::{HttpResponse, get, post, web};
use serde::{Deserialize, Serialize};
use sourcelab_domain::lore::LoreRepositoryService;
use sourcelab_domain::lore::{
    HistoryQuery, LoreIntegrationError, LoreRevisionId, RepositoryLocation, RepositoryPath,
    RevisionSelector, TreeEntryKind,
};
use sourcelab_domain::{DomainError, RepositoryId, RepositoryStorageId};
use utoipa::ToSchema;

use crate::{error::AppError, state::AppState};

/// Query parameters for tree browsing.
#[derive(Debug, Deserialize)]
pub struct TreeQuery {
    /// Repository-relative path (empty for root).
    pub path: Option<String>,
    /// Revision selector (branch name or revision hash).
    pub revision: Option<String>,
}

/// Tree entry response DTO.
#[derive(Debug, Serialize, ToSchema)]
pub struct TreeEntryResponse {
    pub path: String,
    pub kind: String,
}

/// Tree listing response DTO.
#[derive(Debug, Serialize, ToSchema)]
pub struct TreeResponse {
    pub entries: Vec<TreeEntryResponse>,
    pub revision: String,
}

/// Query parameters for file content.
#[derive(Debug, Deserialize)]
pub struct FileQuery {
    /// Repository-relative path to the file.
    pub path: String,
    /// Revision selector (branch name or revision hash).
    pub revision: Option<String>,
}

/// File content response DTO.
#[derive(Debug, Serialize, ToSchema)]
pub struct FileResponse {
    pub content: String,
    pub is_binary: bool,
    pub path: String,
    pub revision: String,
}

/// Query parameters for history.
#[derive(Debug, Deserialize)]
pub struct HistoryQueryParams {
    /// Maximum number of revisions to return.
    pub limit: Option<u32>,
}

/// Single revision entry in history.
#[derive(Debug, Serialize, ToSchema)]
pub struct HistoryEntryResponse {
    pub revision: String,
    pub summary: String,
}

/// History response DTO.
#[derive(Debug, Serialize, ToSchema)]
pub struct HistoryResponse {
    pub entries: Vec<HistoryEntryResponse>,
    pub has_more: bool,
}

/// README content response DTO.
#[derive(Debug, Serialize, ToSchema)]
pub struct ReadmeResponse {
    pub content: String,
    pub path: String,
}

/// File upload entry for multipart upload.
#[derive(Debug, Deserialize)]
pub struct UploadFileEntry {
    /// Repository-relative path for this file.
    pub path: String,
}

/// Commit request body.
#[derive(Debug, Deserialize, ToSchema)]
pub struct CommitRequest {
    /// Commit message.
    pub message: String,
    /// Files that were staged for this commit.
    pub files: Vec<String>,
}

/// Commit response DTO.
#[derive(Debug, Serialize, ToSchema)]
pub struct CommitResponse {
    pub revision: String,
    pub message: String,
}

/// Get the tree listing for a repository.
#[utoipa::path(
    get,
    path = "/api/v1/repos/{repo_id}/tree",
    tag = "lore",
    params(
        ("repo_id" = String, Path, description = "Repository ID"),
        ("path" = Option<String>, Query, description = "Repository-relative path"),
        ("revision" = Option<String>, Query, description = "Branch or revision hash")
    ),
    responses(
        (status = 200, description = "Tree listing", body = TreeResponse),
        (status = 401, description = "Not authenticated"),
        (status = 403, description = "Not authorized"),
        (status = 404, description = "Repository not found"),
        (status = 503, description = "Lore integration unavailable")
    )
)]
#[get("/api/v1/repos/{repo_id}/tree")]
pub async fn get_tree(
    state: web::Data<AppState>,
    path: web::Path<String>,
    query: web::Query<TreeQuery>,
    req: actix_web::HttpRequest,
) -> Result<HttpResponse, AppError> {
    let caller_id = state.authorize_request(&req).await?;
    let repo_id = parse_repo_id(&path)?;
    let adapter = require_adapter(&state)?;

    // Verify permission and get repository
    let repo = get_repository_with_permission(&state, repo_id, caller_id).await?;

    let storage_id = RepositoryStorageId::from_uuid(*repo.storage_id.as_uuid());
    let location = RepositoryLocation {
        repository_id: repo_id,
        storage_id,
        remote_name: repo.lore_remote_name.clone(),
        lore_repository_id: repo.lore_repository_id.clone(),
    };

    // Open the repository handle
    let handle = adapter
        .open_repository(location)
        .await
        .map_err(map_lore_err)?;

    // Parse revision selector
    let selector = parse_revision_selector(query.revision.as_deref());

    // Parse path
    let repo_path = match query.path.as_deref() {
        Some(p) if !p.is_empty() => RepositoryPath::parse(p)
            .map_err(|_| DomainError::InvalidOperation("invalid repository path".to_string()))?,
        _ => RepositoryPath::root(),
    };

    // Get tree listing
    let listing = adapter
        .tree(handle, selector, repo_path)
        .await
        .map_err(map_lore_err)?;

    // Get current revision info
    let revision = listing
        .entries
        .first()
        .map(|_| "HEAD".to_string())
        .unwrap_or_else(|| "HEAD".to_string());

    let entries: Vec<TreeEntryResponse> = listing
        .entries
        .iter()
        .map(|e| TreeEntryResponse {
            path: e.path.as_str().to_string(),
            kind: match e.kind {
                TreeEntryKind::Directory => "dir".to_string(),
                TreeEntryKind::File => "file".to_string(),
            },
        })
        .collect();

    Ok(HttpResponse::Ok().json(TreeResponse { entries, revision }))
}

/// Get file content from a repository.
#[utoipa::path(
    get,
    path = "/api/v1/repos/{repo_id}/file",
    tag = "lore",
    params(
        ("repo_id" = String, Path, description = "Repository ID"),
        ("path" = String, Query, description = "Repository-relative file path"),
        ("revision" = Option<String>, Query, description = "Branch or revision hash")
    ),
    responses(
        (status = 200, description = "File content", body = FileResponse),
        (status = 401, description = "Not authenticated"),
        (status = 403, description = "Not authorized"),
        (status = 404, description = "File not found"),
        (status = 503, description = "Lore integration unavailable")
    )
)]
#[get("/api/v1/repos/{repo_id}/file")]
pub async fn get_file(
    state: web::Data<AppState>,
    path: web::Path<String>,
    query: web::Query<FileQuery>,
    req: actix_web::HttpRequest,
) -> Result<HttpResponse, AppError> {
    let caller_id = state.authorize_request(&req).await?;
    let repo_id = parse_repo_id(&path)?;
    let adapter = require_adapter(&state)?;

    let repo = get_repository_with_permission(&state, repo_id, caller_id).await?;

    let storage_id = RepositoryStorageId::from_uuid(*repo.storage_id.as_uuid());
    let location = RepositoryLocation {
        repository_id: repo_id,
        storage_id,
        remote_name: repo.lore_remote_name.clone(),
        lore_repository_id: repo.lore_repository_id.clone(),
    };

    let handle = adapter
        .open_repository(location)
        .await
        .map_err(map_lore_err)?;

    let selector = parse_revision_selector(query.revision.as_deref());

    let file_path = RepositoryPath::parse(&query.path)
        .map_err(|_| DomainError::InvalidOperation("invalid file path".to_string()))?;

    let content = adapter
        .file(handle, selector, file_path.clone())
        .await
        .map_err(map_lore_err)?;

    // Truncate very large text files for display
    let display_content = if content.is_binary {
        "[binary file]".to_string()
    } else if content.bytes.len() > 1024 * 1024 {
        let mut s = String::from_utf8_lossy(&content.bytes[..1024 * 1024]).to_string();
        s.push_str("\n... [truncated at 1MB]");
        s
    } else {
        String::from_utf8_lossy(&content.bytes).to_string()
    };

    Ok(HttpResponse::Ok().json(FileResponse {
        content: display_content,
        is_binary: content.is_binary,
        path: query.path.clone(),
        revision: "HEAD".to_string(),
    }))
}

/// Get commit history for a repository.
#[utoipa::path(
    get,
    path = "/api/v1/repos/{repo_id}/history",
    tag = "lore",
    params(
        ("repo_id" = String, Path, description = "Repository ID"),
        ("limit" = Option<u32>, Query, description = "Maximum entries to return")
    ),
    responses(
        (status = 200, description = "Commit history", body = HistoryResponse),
        (status = 401, description = "Not authenticated"),
        (status = 403, description = "Not authorized"),
        (status = 404, description = "Repository not found"),
        (status = 503, description = "Lore integration unavailable")
    )
)]
#[get("/api/v1/repos/{repo_id}/history")]
pub async fn get_history(
    state: web::Data<AppState>,
    path: web::Path<String>,
    query: web::Query<HistoryQueryParams>,
    req: actix_web::HttpRequest,
) -> Result<HttpResponse, AppError> {
    let caller_id = state.authorize_request(&req).await?;
    let repo_id = parse_repo_id(&path)?;
    let adapter = require_adapter(&state)?;

    let repo = get_repository_with_permission(&state, repo_id, caller_id).await?;

    let storage_id = RepositoryStorageId::from_uuid(*repo.storage_id.as_uuid());
    let location = RepositoryLocation {
        repository_id: repo_id,
        storage_id,
        remote_name: repo.lore_remote_name.clone(),
        lore_repository_id: repo.lore_repository_id.clone(),
    };

    let handle = adapter
        .open_repository(location)
        .await
        .map_err(map_lore_err)?;

    let limit = query.limit.unwrap_or(50).min(200);
    let history_query = HistoryQuery {
        limit,
        cursor: None,
    };

    let page = adapter
        .history(handle, history_query)
        .await
        .map_err(map_lore_err)?;

    let entries: Vec<HistoryEntryResponse> = page
        .revisions
        .iter()
        .map(|r| HistoryEntryResponse {
            revision: r.id.as_str().to_string(),
            summary: if r.summary.is_empty() {
                "No message".to_string()
            } else {
                r.summary.clone()
            },
        })
        .collect();

    Ok(HttpResponse::Ok().json(HistoryResponse {
        entries,
        has_more: page.next_cursor.is_some(),
    }))
}

/// Get README content from a repository.
///
/// Searches for common README filenames and returns the first one found.
#[utoipa::path(
    get,
    path = "/api/v1/repos/{repo_id}/readme",
    tag = "lore",
    params(
        ("repo_id" = String, Path, description = "Repository ID")
    ),
    responses(
        (status = 200, description = "README content", body = ReadmeResponse),
        (status = 401, description = "Not authenticated"),
        (status = 403, description = "Not authorized"),
        (status = 404, description = "README not found"),
        (status = 503, description = "Lore integration unavailable")
    )
)]
#[get("/api/v1/repos/{repo_id}/readme")]
pub async fn get_readme(
    state: web::Data<AppState>,
    path: web::Path<String>,
    req: actix_web::HttpRequest,
) -> Result<HttpResponse, AppError> {
    let caller_id = state.authorize_request(&req).await?;
    let repo_id = parse_repo_id(&path)?;
    let adapter = require_adapter(&state)?;

    let repo = get_repository_with_permission(&state, repo_id, caller_id).await?;

    let storage_id = RepositoryStorageId::from_uuid(*repo.storage_id.as_uuid());
    let location = RepositoryLocation {
        repository_id: repo_id,
        storage_id,
        remote_name: repo.lore_remote_name.clone(),
        lore_repository_id: repo.lore_repository_id.clone(),
    };

    let handle = adapter
        .open_repository(location)
        .await
        .map_err(map_lore_err)?;

    let selector = RevisionSelector::Branch("main".to_string());

    // Try common README filenames
    let candidates = [
        "README.md",
        "readme.md",
        "README.rst",
        "README.txt",
        "README",
    ];

    for candidate in &candidates {
        let path = match RepositoryPath::parse(candidate) {
            Ok(p) => p,
            Err(_) => continue,
        };

        match adapter.file(handle.clone(), selector.clone(), path).await {
            Ok(content) if !content.is_binary && !content.bytes.is_empty() => {
                let text = String::from_utf8_lossy(&content.bytes).to_string();
                return Ok(HttpResponse::Ok().json(ReadmeResponse {
                    content: text,
                    path: candidate.to_string(),
                }));
            }
            _ => continue,
        }
    }

    Err(AppError(DomainError::NotFound(
        "README not found".to_string(),
    )))
}

/// Stage and commit files to a repository.
///
/// This endpoint:
/// 1. Stages the specified files
/// 2. Creates a commit with the provided message
/// 3. Pushes to the remote
#[utoipa::path(
    post,
    path = "/api/v1/repos/{repo_id}/commit",
    tag = "lore",
    params(
        ("repo_id" = String, Path, description = "Repository ID")
    ),
    request_body = CommitRequest,
    responses(
        (status = 200, description = "Commit created", body = CommitResponse),
        (status = 401, description = "Not authenticated"),
        (status = 403, description = "Not authorized"),
        (status = 404, description = "Repository not found"),
        (status = 503, description = "Lore integration unavailable")
    )
)]
#[post("/api/v1/repos/{repo_id}/commit")]
pub async fn commit_files(
    state: web::Data<AppState>,
    path: web::Path<String>,
    body: web::Json<CommitRequest>,
    req: actix_web::HttpRequest,
) -> Result<HttpResponse, AppError> {
    let caller_id = state.authorize_request(&req).await?;
    let repo_id = parse_repo_id(&path)?;
    let adapter = require_adapter(&state)?;

    let repo = get_repository_with_permission(&state, repo_id, caller_id).await?;

    // Verify PushRepository permission
    let conn = state.database.connection();
    let project_repo = sourcelab_repositories::ProjectRepository::new(conn);
    let membership_repo = sourcelab_organisations::MembershipRepository::new(conn);

    let project = project_repo
        .find_by_id(repo.project_id)
        .await
        .map_err(DomainError::from)?
        .ok_or_else(|| DomainError::NotFound(format!("project {:?}", repo.project_id)))?;

    let membership = membership_repo
        .find_by_org_and_user(project.organisation_id, caller_id)
        .await
        .map_err(DomainError::from)?
        .ok_or_else(|| {
            DomainError::PermissionDenied("not a member of this organisation".to_string())
        })?;

    if !membership
        .role
        .allows(sourcelab_organisations::Permission::PushRepository)
    {
        return Err(AppError(DomainError::PermissionDenied(
            "insufficient permissions to push".to_string(),
        )));
    }

    // Get the workspace path for this repository
    let storage_id = RepositoryStorageId::from_uuid(*repo.storage_id.as_uuid());
    let workspace_path = adapter.workspace_path(&storage_id.to_string());

    // Stage files using lore CLI
    for file_path in &body.files {
        let validated_path = RepositoryPath::parse(file_path).map_err(|_| {
            DomainError::InvalidOperation(format!("invalid file path: {file_path}"))
        })?;

        let _ = validated_path; // Path is validated
        adapter
            .stage_files(&workspace_path, &[file_path])
            .await
            .map_err(|e| AppError(DomainError::Internal(format!("stage failed: {e}"))))?;
    }

    // Commit
    let revision = adapter
        .commit(&workspace_path, &body.message)
        .await
        .map_err(|e| AppError(DomainError::Internal(format!("commit failed: {e}"))))?;

    // Push to remote (best-effort)
    let _ = adapter.push(&workspace_path).await;

    Ok(HttpResponse::Ok().json(CommitResponse {
        revision,
        message: body.message.clone(),
    }))
}

// Helper functions

/// Parse repository ID from path parameter.
fn parse_repo_id(path: &str) -> Result<RepositoryId, AppError> {
    let uuid = uuid::Uuid::parse_str(path)
        .map_err(|_| DomainError::InvalidOperation("invalid repository ID".to_string()))?;
    Ok(RepositoryId::from_uuid(uuid))
}

fn require_adapter(state: &AppState) -> Result<&sourcelab_lore_lib::LoreLibAdapter, AppError> {
    state.lore_adapter.as_deref().ok_or_else(|| {
        AppError(DomainError::DependencyUnavailable(
            "lore integration is not available".to_string(),
        ))
    })
}

/// Get a repository and verify the caller has ViewRepository permission.
async fn get_repository_with_permission(
    state: &AppState,
    repo_id: RepositoryId,
    caller_id: sourcelab_domain::UserId,
) -> Result<sourcelab_repositories::Repository, AppError> {
    let service = crate::services::RepositoryService::new(&state.database);
    service
        .get(repo_id, Some(caller_id))
        .await
        .map_err(AppError::from)
}

/// Parse a revision selector from an optional string.
fn parse_revision_selector(revision: Option<&str>) -> RevisionSelector {
    match revision {
        Some(r) if !r.is_empty() => {
            // Check if it looks like a hex revision hash
            if r.len() >= 8 && r.chars().all(|c| c.is_ascii_hexdigit()) {
                RevisionSelector::Revision(LoreRevisionId::new(r.to_string()))
            } else {
                RevisionSelector::Branch(r.to_string())
            }
        }
        _ => RevisionSelector::Branch("main".to_string()),
    }
}

/// Map a Lore integration error to a domain error.
fn map_lore_err(err: LoreIntegrationError) -> AppError {
    match err {
        LoreIntegrationError::RepositoryNotFound => AppError(DomainError::NotFound(
            "repository not found in Lore".to_string(),
        )),
        LoreIntegrationError::RepositoryBusy => AppError(DomainError::DependencyUnavailable(
            "repository is busy".to_string(),
        )),
        LoreIntegrationError::IncompatibleVersion => AppError(DomainError::DependencyUnavailable(
            "Lore version incompatible".to_string(),
        )),
        LoreIntegrationError::InvalidRepositoryPath => AppError(DomainError::InvalidOperation(
            "invalid repository path".to_string(),
        )),
        _ => AppError(DomainError::Internal(format!("lore error: {err}"))),
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use actix_web::{App, test};
    use std::sync::Arc;
    use sourcelab_database::{Database, DatabaseConfig};
    use crate::{ServerConfig, routes};

    #[tokio::test]
    async fn test_parse_revision_selector_branch() {
        let sel = parse_revision_selector(Some("main"));
        assert!(matches!(sel, RevisionSelector::Branch(_)));
    }

    #[tokio::test]
    async fn test_parse_revision_selector_revision() {
        let sel = parse_revision_selector(Some("abc12345"));
        assert!(matches!(sel, RevisionSelector::Revision(_)));
    }

    #[tokio::test]
    async fn test_parse_revision_selector_default() {
        let sel = parse_revision_selector(None);
        assert!(matches!(sel, RevisionSelector::Branch(b) if b == "main"));
    }

    #[tokio::test]
    async fn test_parse_revision_selector_empty() {
        let sel = parse_revision_selector(Some(""));
        assert!(matches!(sel, RevisionSelector::Branch(b) if b == "main"));
    }

    #[tokio::test]
    async fn test_map_lore_err_repository_not_found() {
        let err = LoreIntegrationError::RepositoryNotFound;
        let app_err = map_lore_err(err);
        assert_eq!(app_err.0.status_code(), 404);
    }

    #[tokio::test]
    async fn test_map_lore_err_repository_busy() {
        let err = LoreIntegrationError::RepositoryBusy;
        let app_err = map_lore_err(err);
        assert_eq!(app_err.0.status_code(), 503);
    }

    #[tokio::test]
    async fn test_map_lore_err_incompatible_version() {
        let err = LoreIntegrationError::IncompatibleVersion;
        let app_err = map_lore_err(err);
        assert_eq!(app_err.0.status_code(), 503);
    }

    #[tokio::test]
    async fn test_map_lore_err_invalid_repository_path() {
        let err = LoreIntegrationError::InvalidRepositoryPath;
        let app_err = map_lore_err(err);
        assert_eq!(app_err.0.status_code(), 422);
    }

    #[tokio::test]
    async fn test_map_lore_err_internal() {
        let err = LoreIntegrationError::IntegrityFailure;
        let app_err = map_lore_err(err);
        assert_eq!(app_err.0.status_code(), 500);
    }

    #[actix_web::test]
    async fn test_get_tree_without_adapter() {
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
        // Without lore adapter, get_tree should return 503 with adapter unavailable
        let body = serde_json::json!({"username": "loreuser", "email": "loreuser@test.com", "password": "test123"});
        let req = test::TestRequest::post().uri("/api/v1/auth/register")
            .insert_header(("Origin", "http://localhost:8080"))
            .set_json(&body).to_request();
        let resp = test::call_service(&app, req).await;
        let cookies: Vec<_> = resp.headers().get_all("set-cookie").filter_map(|v| v.to_str().ok().map(|s| s.to_string())).collect();
        let session = cookies.iter().find(|c| c.contains("sourcelab_session")).unwrap().split(';').next().unwrap().split_once('=').unwrap().1.to_string();

        let req = test::TestRequest::get().uri("/api/v1/repos/00000000-0000-0000-0000-000000000000/tree")
            .cookie(actix_web::cookie::Cookie::new("sourcelab_session", session))
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 503);
    }

    #[actix_web::test]
    async fn test_get_file_without_adapter() {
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
        let body = serde_json::json!({"username": "loreuser2", "email": "loreuser2@test.com", "password": "test123"});
        let req = test::TestRequest::post().uri("/api/v1/auth/register")
            .insert_header(("Origin", "http://localhost:8080"))
            .set_json(&body).to_request();
        let resp = test::call_service(&app, req).await;
        let cookies: Vec<_> = resp.headers().get_all("set-cookie").filter_map(|v| v.to_str().ok().map(|s| s.to_string())).collect();
        let session = cookies.iter().find(|c| c.contains("sourcelab_session")).unwrap().split(';').next().unwrap().split_once('=').unwrap().1.to_string();

        let req = test::TestRequest::get().uri("/api/v1/repos/00000000-0000-0000-0000-000000000000/file?path=test.md")
            .cookie(actix_web::cookie::Cookie::new("sourcelab_session", session))
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 503);
    }

    #[actix_web::test]
    async fn test_get_history_without_adapter() {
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
        let body = serde_json::json!({"username": "loreuser3", "email": "loreuser3@test.com", "password": "test123"});
        let req = test::TestRequest::post().uri("/api/v1/auth/register")
            .insert_header(("Origin", "http://localhost:8080"))
            .set_json(&body).to_request();
        let resp = test::call_service(&app, req).await;
        let cookies: Vec<_> = resp.headers().get_all("set-cookie").filter_map(|v| v.to_str().ok().map(|s| s.to_string())).collect();
        let session = cookies.iter().find(|c| c.contains("sourcelab_session")).unwrap().split(';').next().unwrap().split_once('=').unwrap().1.to_string();

        let req = test::TestRequest::get().uri("/api/v1/repos/00000000-0000-0000-0000-000000000000/history")
            .cookie(actix_web::cookie::Cookie::new("sourcelab_session", session))
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 503);
    }

    #[actix_web::test]
    async fn test_get_readme_without_adapter() {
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
        let body = serde_json::json!({"username": "loreuser4", "email": "loreuser4@test.com", "password": "test123"});
        let req = test::TestRequest::post().uri("/api/v1/auth/register")
            .insert_header(("Origin", "http://localhost:8080"))
            .set_json(&body).to_request();
        let resp = test::call_service(&app, req).await;
        let cookies: Vec<_> = resp.headers().get_all("set-cookie").filter_map(|v| v.to_str().ok().map(|s| s.to_string())).collect();
        let session = cookies.iter().find(|c| c.contains("sourcelab_session")).unwrap().split(';').next().unwrap().split_once('=').unwrap().1.to_string();

        let req = test::TestRequest::get().uri("/api/v1/repos/00000000-0000-0000-0000-000000000000/readme")
            .cookie(actix_web::cookie::Cookie::new("sourcelab_session", session))
            .to_request();
        let resp = test::call_service(&app, req).await;
        assert_eq!(resp.status(), 503);
    }
}
