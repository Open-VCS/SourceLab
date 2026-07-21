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
