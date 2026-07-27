//! Health and readiness types.

use serde::{Deserialize, Serialize};
use utoipa::ToSchema;

/// Overall health status.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq, Eq, ToSchema)]
#[serde(rename_all = "snake_case")]
pub enum HealthStatus {
    Healthy,
    Degraded,
    Unhealthy,
}

impl std::fmt::Display for HealthStatus {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        match self {
            Self::Healthy => write!(f, "healthy"),
            Self::Degraded => write!(f, "degraded"),
            Self::Unhealthy => write!(f, "unhealthy"),
        }
    }
}

/// Health check response.
#[derive(Debug, Clone, Serialize, Deserialize, ToSchema)]
pub struct HealthResponse {
    pub status: HealthStatus,
    pub version: String,
}

/// Readiness status for a single component.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq, Eq, ToSchema)]
#[serde(rename_all = "snake_case")]
pub enum ComponentStatus {
    Ready,
    NotReady,
}

/// Readiness check response.
#[derive(Debug, Clone, Serialize, Deserialize, ToSchema)]
pub struct ReadinessResponse {
    pub status: HealthStatus,
    pub version: String,
    pub components: Vec<ComponentHealth>,
}

/// Health status of a single component.
#[derive(Debug, Clone, Serialize, Deserialize, ToSchema)]
pub struct ComponentHealth {
    pub name: String,
    pub status: ComponentStatus,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub message: Option<String>,
}

/// Diagnostics response with detailed system information.
#[derive(Debug, Clone, Serialize, Deserialize, ToSchema)]
pub struct DiagnosticsResponse {
    pub version: String,
    pub database: DatabaseDiagnostics,
    pub lore_integration: LoreDiagnostics,
}

/// Database diagnostics.
#[derive(Debug, Clone, Serialize, Deserialize, ToSchema)]
pub struct DatabaseDiagnostics {
    pub backend: String,
    pub migration_state: String,
    pub pool_size: Option<u32>,
}

/// Lore integration diagnostics.
#[derive(Debug, Clone, Serialize, Deserialize, ToSchema)]
pub struct LoreDiagnostics {
    pub status: LoreStatus,
    pub message: String,
}

/// Lore integration status.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq, Eq, ToSchema)]
#[serde(rename_all = "snake_case")]
pub enum LoreStatus {
    /// Lore integration is available and functional.
    Available,
    /// Lore integration is blocked pending crate extraction.
    Blocked,
    /// Lore integration is not configured.
    NotConfigured,
}

impl std::fmt::Display for LoreStatus {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        match self {
            Self::Available => write!(f, "available"),
            Self::Blocked => write!(f, "blocked"),
            Self::NotConfigured => write!(f, "not_configured"),
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn health_status_display_healthy() {
        assert_eq!(HealthStatus::Healthy.to_string(), "healthy");
    }

    #[test]
    fn health_status_display_degraded() {
        assert_eq!(HealthStatus::Degraded.to_string(), "degraded");
    }

    #[test]
    fn health_status_display_unhealthy() {
        assert_eq!(HealthStatus::Unhealthy.to_string(), "unhealthy");
    }

    #[test]
    fn component_status_display() {
        assert_eq!(format!("{:?}", ComponentStatus::Ready), "Ready");
        assert_eq!(format!("{:?}", ComponentStatus::NotReady), "NotReady");
    }

    #[test]
    fn lore_status_display() {
        assert_eq!(LoreStatus::Available.to_string(), "available");
        assert_eq!(LoreStatus::Blocked.to_string(), "blocked");
        assert_eq!(LoreStatus::NotConfigured.to_string(), "not_configured");
    }

    #[test]
    fn health_response_construction() {
        let resp = HealthResponse {
            status: HealthStatus::Healthy,
            version: "1.0.0".to_string(),
        };
        assert_eq!(resp.status, HealthStatus::Healthy);
        assert_eq!(resp.version, "1.0.0");
    }

    #[test]
    fn component_health_construction() {
        let ch = ComponentHealth {
            name: "database".to_string(),
            status: ComponentStatus::Ready,
            message: None,
        };
        assert_eq!(ch.name, "database");
        assert_eq!(ch.status, ComponentStatus::Ready);
        assert!(ch.message.is_none());

        let ch_with_msg = ComponentHealth {
            name: "lore".to_string(),
            status: ComponentStatus::NotReady,
            message: Some("not configured".to_string()),
        };
        assert_eq!(ch_with_msg.message.unwrap(), "not configured");
    }

    #[test]
    fn readiness_response_construction() {
        let resp = ReadinessResponse {
            status: HealthStatus::Degraded,
            version: "1.0.0".to_string(),
            components: vec![
                ComponentHealth {
                    name: "db".to_string(),
                    status: ComponentStatus::Ready,
                    message: None,
                },
            ],
        };
        assert_eq!(resp.status, HealthStatus::Degraded);
        assert_eq!(resp.components.len(), 1);
    }

    #[test]
    fn diagnostics_response_construction() {
        let resp = DiagnosticsResponse {
            version: "1.0.0".to_string(),
            database: DatabaseDiagnostics {
                backend: "sqlite".to_string(),
                migration_state: "up-to-date".to_string(),
                pool_size: Some(5),
            },
            lore_integration: LoreDiagnostics {
                status: LoreStatus::Blocked,
                message: "pending extraction".to_string(),
            },
        };
        assert_eq!(resp.version, "1.0.0");
        assert_eq!(resp.database.backend, "sqlite");
        assert_eq!(resp.database.pool_size, Some(5));
        assert_eq!(resp.lore_integration.status, LoreStatus::Blocked);
    }

    #[test]
    fn database_diagnostics_no_pool_size() {
        let dd = DatabaseDiagnostics {
            backend: "postgres".to_string(),
            migration_state: "pending".to_string(),
            pool_size: None,
        };
        assert_eq!(dd.backend, "postgres");
        assert!(dd.pool_size.is_none());
    }
}
