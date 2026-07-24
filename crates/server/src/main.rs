//! SourceLab server binary.
//!
//! Provides CLI commands for running the server and managing migrations.
//!
//! # Commands
//!
//! - `sourcelab serve` - Start the HTTP server
//! - `sourcelab migrate` - Apply database migrations
//! - `sourcelab healthcheck` - Check if the server is running

use actix_web::{App, HttpServer, web};
use sourcelab_database::{Database, DatabaseConfig};
use tracing::info;
use utoipa::OpenApi;
use utoipa_swagger_ui::SwaggerUi;

mod openapi;

#[derive(OpenApi)]
#[openapi(
    info(
        title = "SourceLab API",
        version = "0.1.0",
        description = "SourceLab - Web platform for Lore repositories"
    ),
    paths(
        sourcelab_server::handlers::auth::register,
        sourcelab_server::handlers::auth::login,
        sourcelab_server::handlers::auth::current_user,
        sourcelab_server::handlers::auth::logout,
        sourcelab_server::handlers::health::health,
        sourcelab_server::handlers::health::ready,
        sourcelab_server::handlers::health::diagnostics,
        sourcelab_server::handlers::organisation::list_organisations,
        sourcelab_server::handlers::organisation::create_organisation,
        sourcelab_server::handlers::organisation::get_organisation,
        sourcelab_server::handlers::organisation::update_organisation,
        sourcelab_server::handlers::organisation::delete_organisation,
        sourcelab_server::handlers::membership::list_memberships,
        sourcelab_server::handlers::membership::add_membership,
        sourcelab_server::handlers::membership::update_membership_role,
        sourcelab_server::handlers::membership::remove_membership,
        sourcelab_server::handlers::project::list_projects,
        sourcelab_server::handlers::project::create_project,
        sourcelab_server::handlers::project::get_project,
        sourcelab_server::handlers::project::update_project,
        sourcelab_server::handlers::project::delete_project,
        sourcelab_server::handlers::project::list_user_projects,
        sourcelab_server::handlers::project::get_or_create_default_project,
        sourcelab_server::handlers::repository::list_repositories,
        sourcelab_server::handlers::repository::list_user_repositories,
        sourcelab_server::handlers::repository::create_repository,
        sourcelab_server::handlers::repository::get_repository,
        sourcelab_server::handlers::repository::update_repository,
        sourcelab_server::handlers::repository::delete_repository,
        sourcelab_server::handlers::issue::list_issues,
        sourcelab_server::handlers::issue::create_issue,
        sourcelab_server::handlers::issue::get_issue,
        sourcelab_server::handlers::issue::update_issue,
        sourcelab_server::handlers::issue::close_issue,
        sourcelab_server::handlers::issue::delete_issue,
        sourcelab_server::handlers::comment::list_comments,
        sourcelab_server::handlers::comment::create_comment,
        sourcelab_server::handlers::comment::get_comment,
        sourcelab_server::handlers::comment::update_comment,
        sourcelab_server::handlers::comment::delete_comment,
        sourcelab_server::handlers::pull_request::list_user_pull_requests,
        sourcelab_server::handlers::lore::get_tree,
        sourcelab_server::handlers::lore::get_file,
        sourcelab_server::handlers::lore::get_history,
        sourcelab_server::handlers::lore::get_readme,
        sourcelab_server::handlers::lore::commit_files,
    ),
    components(schemas(
        sourcelab_server::handlers::auth::AuthRegisterRequest,
        sourcelab_server::handlers::auth::AuthLoginRequest,
        sourcelab_server::handlers::auth::AuthResponse,
        sourcelab_server::handlers::auth::AuthUserResponse,
        sourcelab_domain::health::HealthResponse,
        sourcelab_domain::health::HealthStatus,
        sourcelab_domain::health::ReadinessResponse,
        sourcelab_domain::health::ComponentHealth,
        sourcelab_domain::health::ComponentStatus,
        sourcelab_domain::health::DiagnosticsResponse,
        sourcelab_domain::health::DatabaseDiagnostics,
        sourcelab_domain::health::LoreDiagnostics,
        sourcelab_domain::health::LoreStatus,
        sourcelab_server::handlers::organisation::CreateOrganisationRequest,
        sourcelab_server::handlers::organisation::UpdateOrganisationRequest,
        sourcelab_server::handlers::organisation::OrganisationResponse,
        sourcelab_server::handlers::membership::AddMembershipRequest,
        sourcelab_server::handlers::membership::UpdateMembershipRequest,
        sourcelab_server::handlers::membership::MembershipResponse,
        sourcelab_domain::MembershipRole,
        sourcelab_server::handlers::project::CreateProjectRequest,
        sourcelab_server::handlers::project::UpdateProjectRequest,
        sourcelab_server::handlers::project::ProjectResponse,
        sourcelab_server::handlers::repository::CreateRepositoryRequest,
        sourcelab_server::handlers::repository::UpdateRepositoryRequest,
        sourcelab_server::handlers::repository::RepositoryResponse,
        sourcelab_domain::access::RepositoryVisibility,
        sourcelab_server::handlers::issue::CreateIssueRequest,
        sourcelab_server::handlers::issue::UpdateIssueRequest,
        sourcelab_server::handlers::issue::IssueResponse,
        sourcelab_domain::issues::IssueState,
        sourcelab_server::handlers::comment::CreateCommentRequest,
        sourcelab_server::handlers::comment::UpdateCommentRequest,
        sourcelab_server::handlers::comment::CommentResponse,
        sourcelab_server::handlers::comment::UpdateCommentRequest,
        sourcelab_server::handlers::comment::CommentResponse,
        sourcelab_server::handlers::pull_request::PullRequestResponse,
        sourcelab_domain::pull_requests::PullRequestState,
        sourcelab_server::handlers::lore::TreeEntryResponse,
        sourcelab_server::handlers::lore::TreeResponse,
        sourcelab_server::handlers::lore::FileResponse,
        sourcelab_server::handlers::lore::HistoryEntryResponse,
        sourcelab_server::handlers::lore::HistoryResponse,
        sourcelab_server::handlers::lore::ReadmeResponse,
        sourcelab_server::handlers::lore::CommitRequest,
        sourcelab_server::handlers::lore::CommitResponse,
    )),
    tags(
        (name = "auth", description = "Authentication endpoints"),
        (name = "health", description = "Health and readiness endpoints"),
        (name = "diagnostics", description = "System diagnostics"),
        (name = "organisations", description = "Organisation management"),
        (name = "memberships", description = "Membership management"),
        (name = "projects", description = "Project management"),
        (name = "repositories", description = "Repository management"),
        (name = "issues", description = "Issue tracking"),
        (name = "comments", description = "Issue comments"),
        (name = "pull_requests", description = "Pull request management")
    )
)]
struct ApiDoc;

#[tokio::main]
async fn main() -> Result<(), Box<dyn std::error::Error>> {
    // Load .env file if present
    let _ = dotenvy::dotenv();

    // Initialize structured tracing
    tracing_subscriber::fmt()
        .with_env_filter(
            tracing_subscriber::EnvFilter::try_from_default_env()
                .unwrap_or_else(|_| tracing_subscriber::EnvFilter::new("info")),
        )
        .with_target(true)
        .with_thread_ids(true)
        .init();

    let args: Vec<String> = std::env::args().collect();
    let command = args.get(1).map(|s| s.as_str()).unwrap_or("serve");

    match command {
        "serve" => cmd_serve().await,
        "migrate" => cmd_migrate().await,
        "healthcheck" => cmd_healthcheck().await,
        _ => {
            eprintln!("Usage: sourcelab <serve|migrate|healthcheck>");
            std::process::exit(1);
        }
    }
}

async fn cmd_serve() -> Result<(), Box<dyn std::error::Error>> {
    let db_config = DatabaseConfig::from_env();
    let server_config = sourcelab_server::ServerConfig::from_env();
    let lore_config = sourcelab_server::LoreConfig::from_env();

    let database = Database::new(db_config).await?;

    // Apply SQLite pragmas
    database.apply_sqlite_pragmas().await?;

    // Run migrations
    info!("applying database migrations");
    sourcelab_migration::run_migrations(database.connection()).await?;
    info!("migrations complete");

    // Spawn lore process — mandatory when enabled
    let lore_manager = if lore_config.enabled {
        let mut manager = sourcelab_server::LoreProcessManager::new(lore_config.clone());
        manager.start().await.map_err(|e| {
            tracing::error!(error = %e, "failed to start loreserver");
            format!("Lore is enabled but loreserver failed to start: {e}")
        })?;
        Some(std::sync::Arc::new(tokio::sync::Mutex::new(manager)))
    } else {
        None
    };

    // Construct Lore CLI adapter — mandatory when enabled
    let lore_adapter = if lore_config.enabled {
        let cli_binary = tokio::fs::canonicalize(&lore_config.cli_binary)
            .await
            .unwrap_or_else(|_| lore_config.cli_binary.clone());
        let workspace_root = tokio::fs::canonicalize(lore_config.data_root.join("workspaces"))
            .await
            .unwrap_or_else(|_| lore_config.data_root.join("workspaces"));
        let mut adapter_config =
            sourcelab_lore_integration::LoreCliConfig::new(cli_binary);
        adapter_config.workspace_root = workspace_root;
        adapter_config.server_host = lore_config.bind_host.clone();
        adapter_config.server_port = lore_config.lore_port;
        let adapter = sourcelab_lore_integration::LoreCliAdapter::new(adapter_config)
            .await
            .map_err(|e| {
                tracing::error!(error = %e, "failed to initialize Lore CLI adapter");
                format!("Lore is enabled but CLI adapter initialization failed: {e}")
            })?;
        info!("Lore CLI adapter initialized");
        Some(std::sync::Arc::new(adapter))
    } else {
        None
    };

    let state = sourcelab_server::AppState::new(
        database,
        server_config.clone(),
        lore_manager.clone(),
        lore_adapter,
    );

    info!(address = %server_config.bind_address, "starting sourcelab server");

    let static_path = server_config.static_assets_path.clone();
    let openapi_json = ApiDoc::openapi().to_json().unwrap_or_default();

    HttpServer::new(move || {
        let mut app = App::new()
            .wrap(actix_web::middleware::Logger::default())
            .app_data(web::Data::new(state.clone()));

        // OpenAPI JSON endpoint
        let json = openapi_json.clone();
        app = app.route(
            "/api-docs/openapi.json",
            web::get().to(move || {
                let json = json.clone();
                async move {
                    actix_web::HttpResponse::Ok()
                        .content_type("application/json")
                        .body(json)
                }
            }),
        );

        // Swagger UI
        app = app.service(
            SwaggerUi::new("/api-docs/ui/{_:.*}").url("/api-docs/openapi.json", ApiDoc::openapi()),
        );

        // Application routes
        app = app.configure(sourcelab_server::routes::configure);

        // Serve static frontend assets if the directory exists
        // MUST be registered AFTER API routes to avoid intercepting /health, /ready, etc.
        if let Some(ref path) = static_path
            && std::path::Path::new(path).exists()
        {
            app = app.service(
                actix_files::Files::new("/", path)
                    .index_file("index.html")
                    .default_handler(
                        actix_files::NamedFile::open(format!("{path}/index.html"))
                            .expect("index.html must exist"),
                    ),
            );
        }
        app
    })
    .bind(&server_config.bind_address)?
    .run()
    .await?;

    // Gracefully shutdown lore process after Actix stops
    if let Some(lore) = lore_manager {
        let mut manager = lore.lock().await;
        manager.shutdown().await;
    }

    Ok(())
}

async fn cmd_migrate() -> Result<(), Box<dyn std::error::Error>> {
    let db_config = DatabaseConfig::from_env();
    let database = Database::new(db_config).await?;

    database.apply_sqlite_pragmas().await?;

    info!("applying database migrations");
    sourcelab_migration::run_migrations(database.connection()).await?;
    info!("migrations complete");

    Ok(())
}

async fn cmd_healthcheck() -> Result<(), Box<dyn std::error::Error>> {
    let config = sourcelab_server::ServerConfig::from_env();
    let url = format!("http://{}/health", config.bind_address);

    match reqwest::get(&url).await {
        Ok(resp) if resp.status().is_success() => {
            println!("healthy");
            Ok(())
        }
        Ok(resp) => {
            eprintln!("unhealthy: status {}", resp.status());
            std::process::exit(1);
        }
        Err(e) => {
            eprintln!("unhealthy: {e}");
            std::process::exit(1);
        }
    }
}
