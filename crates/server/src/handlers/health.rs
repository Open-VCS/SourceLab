use actix_web::{HttpResponse, get, web};
use sourcelab_domain::health::{
    ComponentHealth, ComponentStatus, DatabaseDiagnostics, DiagnosticsResponse, HealthResponse,
    HealthStatus, LoreDiagnostics, LoreStatus, ReadinessResponse,
};

use crate::error::AppError;
use crate::state::AppState;

#[utoipa::path(
    get,
    path = "/health",
    tag = "health",
    responses(
        (status = 200, description = "Process is running", body = HealthResponse)
    )
)]
#[get("/health")]
pub async fn health(_state: web::Data<AppState>) -> HttpResponse {
    let response = HealthResponse {
        status: HealthStatus::Healthy,
        version: env!("CARGO_PKG_VERSION").to_string(),
    };
    HttpResponse::Ok().json(response)
}

#[utoipa::path(
    get,
    path = "/ready",
    tag = "health",
    responses(
        (status = 200, description = "System is ready", body = ReadinessResponse),
        (status = 503, description = "System is not ready", body = ReadinessResponse)
    )
)]
#[get("/ready")]
pub async fn ready(state: web::Data<AppState>) -> Result<HttpResponse, AppError> {
    let db_health = state
        .database
        .health_check()
        .await
        .map_err(|e| sourcelab_domain::DomainError::Internal(e.to_string()))?;

    let mut components = vec![ComponentHealth {
        name: "database".to_string(),
        status: if db_health.connected {
            ComponentStatus::Ready
        } else {
            ComponentStatus::NotReady
        },
        message: Some(format!("backend={}", db_health.backend)),
    }];

    if state.lore_adapter.is_some() {
        components.push(ComponentHealth {
            name: "lore".to_string(),
            status: ComponentStatus::Ready,
            message: Some("lore adapter initialized".to_string()),
        });
    }

    let overall_status = if components
        .iter()
        .all(|c| c.status == ComponentStatus::Ready)
    {
        HealthStatus::Healthy
    } else {
        HealthStatus::Unhealthy
    };

    let response = ReadinessResponse {
        status: overall_status.clone(),
        version: env!("CARGO_PKG_VERSION").to_string(),
        components,
    };

    if overall_status == HealthStatus::Healthy {
        Ok(HttpResponse::Ok().json(response))
    } else {
        Ok(HttpResponse::ServiceUnavailable().json(response))
    }
}

#[utoipa::path(
    get,
    path = "/api/v1/diagnostics",
    tag = "diagnostics",
    responses(
        (status = 200, description = "System diagnostics", body = DiagnosticsResponse)
    )
)]
#[get("/api/v1/diagnostics")]
pub async fn diagnostics(state: web::Data<AppState>) -> Result<HttpResponse, AppError> {
    let db_health = state
        .database
        .health_check()
        .await
        .map_err(|e| sourcelab_domain::DomainError::Internal(e.to_string()))?;

    let lore_diagnostics = if state.lore_adapter.is_some() {
        LoreDiagnostics {
            status: LoreStatus::Available,
            message: "Lore adapter initialized".to_string(),
        }
    } else {
        LoreDiagnostics {
            status: LoreStatus::NotConfigured,
            message: "Lore integration not configured".to_string(),
        }
    };

    let response = DiagnosticsResponse {
        version: env!("CARGO_PKG_VERSION").to_string(),
        database: DatabaseDiagnostics {
            backend: db_health.backend,
            migration_state: db_health.migration_state,
            pool_size: db_health.pool_size,
        },
        lore_integration: lore_diagnostics,
    };

    Ok(HttpResponse::Ok().json(response))
}
