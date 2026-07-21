//! SourceLab server binary.
//!
//! Provides CLI commands for running the server and managing migrations.
//!
//! # Commands
//!
//! - `sourcelab serve` - Start the HTTP server
//! - `sourcelab migrate` - Apply database migrations
//! - `sourcelab healthcheck` - Check if the server is running

use std::sync::Arc;

use actix_web::{web, App, HttpServer, middleware::TracingLogger};
use sourcelab_database::{Database, DatabaseConfig};
use sourcelab_migration::Migrator;
use sea_orm_migration::MigratorTrait;
use tracing::info;
use utoipa::OpenApi;
use utoipa_actix_web::AppExt;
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
        sourcelab_server::handlers::health,
        sourcelab_server::handlers::ready,
        sourcelab_server::handlers::diagnostics,
    ),
    components(schemas(
        sourcelab_domain::health::HealthResponse,
        sourcelab_domain::health::HealthStatus,
        sourcelab_domain::health::ReadinessResponse,
        sourcelab_domain::health::ComponentHealth,
        sourcelab_domain::health::ComponentStatus,
        sourcelab_domain::health::DiagnosticsResponse,
        sourcelab_domain::health::DatabaseDiagnostics,
        sourcelab_domain::health::LoreDiagnostics,
        sourcelab_domain::health::LoreStatus,
    )),
    tags(
        (name = "health", description = "Health and readiness endpoints"),
        (name = "diagnostics", description = "System diagnostics")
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

    let database = Database::new(db_config).await?;

    // Apply SQLite pragmas
    database.apply_sqlite_pragmas().await?;

    // Run migrations
    info!("applying database migrations");
    sourcelab_migration::run_migrations(database.connection()).await?;
    info!("migrations complete");

    let state = sourcelab_server::AppState::new(database, server_config.clone());

    info!(address = %server_config.bind_address, "starting sourcelab server");

    let static_path = server_config.static_assets_path.clone();

    HttpServer::new(move || {
        let mut app = App::new()
            .wrap(TracingLogger::default())
            .app_data(web::Data::new(state.clone()));

        // Serve static frontend assets if the directory exists
        if let Some(ref path) = static_path {
            if std::path::Path::new(path).exists() {
                app = app.service(
                    actix_files::Files::new("/", path)
                        .index_file("index.html")
                        .default_handler(
                            actix_files::NamedFile::open(format!("{path}/index.html"))
                                .expect("index.html must exist"),
                        ),
                );
            }
        }

        // OpenAPI and Swagger UI
        let openapi = ApiDoc::openapi();
        app = app
            .openapi("/api-docs/openapi.json".to_string(), ApiDoc::openapi())
            .service(SwaggerUi::new("/api-docs/ui/{_:.*}").url("/api-docs/openapi.json", openapi));

        // Application routes
        app.configure(sourcelab_server::routes::configure)
            .into_utoipa_app()
            .openapi_service(|api| utoipa_actix_web::scope("/").service(api))
            .into_app()
    })
    .bind(&server_config.bind_address)?
    .run()
    .await?;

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
