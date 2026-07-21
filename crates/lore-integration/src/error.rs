//! Error types for the Lore adapter layer.

use sourcelab_domain::lore::LoreIntegrationError;

/// Errors specific to the Lore adapter implementation.
#[derive(Debug, thiserror::Error)]
pub enum LoreAdapterError {
    /// The operation was cancelled.
    #[error("operation cancelled")]
    Cancelled,

    /// The operation timed out.
    #[error("operation timed out after {0:?}")]
    Timeout(std::time::Duration),

    /// Lore version is incompatible with this adapter.
    #[error("Lore version incompatibility: {0}")]
    VersionIncompatibility(String),

    /// The repository is busy and cannot accept the operation.
    #[error("repository is busy")]
    RepositoryBusy,

    /// An internal error occurred in the Lore engine.
    #[error("Lore internal error: {0}")]
    LoreInternal(String),

    /// Failed to initialize the Lore runtime.
    #[error("failed to initialize Lore runtime: {0}")]
    RuntimeInitFailed(String),

    /// The repository path is invalid.
    #[error("invalid repository path: {0}")]
    InvalidPath(String),

    /// A required Lore crate is missing or failed to load.
    #[error("Lore crate dependency error: {0}")]
    DependencyError(String),
}

impl From<LoreAdapterError> for LoreIntegrationError {
    fn from(err: LoreAdapterError) -> Self {
        match err {
            LoreAdapterError::Cancelled => LoreIntegrationError::Internal,
            LoreAdapterError::Timeout(_) => LoreIntegrationError::RepositoryBusy,
            LoreAdapterError::VersionIncompatibility(_) => LoreIntegrationError::IncompatibleVersion,
            LoreAdapterError::RepositoryBusy => LoreIntegrationError::RepositoryBusy,
            LoreAdapterError::LoreInternal(_) => LoreIntegrationError::Internal,
            LoreAdapterError::RuntimeInitFailed(_) => LoreIntegrationError::Internal,
            LoreAdapterError::InvalidPath(_) => LoreIntegrationError::InvalidRepositoryPath,
            LoreAdapterError::DependencyError(_) => LoreIntegrationError::Internal,
        }
    }
}

impl From<i32> for LoreAdapterError {
    fn from(code: i32) -> Self {
        match code {
            0 => unreachable!("success code cannot be an error"),
            1 => LoreAdapterError::LoreInternal("invalid arguments".to_string()),
            2 => LoreAdapterError::LoreInternal("address not found".to_string()),
            3 => LoreAdapterError::LoreInternal("file not found".to_string()),
            4 => LoreAdapterError::LoreInternal("payload not found".to_string()),
            5 => LoreAdapterError::LoreInternal("store overloaded, retry later".to_string()),
            26 => LoreAdapterError::LoreInternal("payload oversized".to_string()),
            101 => LoreAdapterError::LoreInternal("not found".to_string()),
            102 => LoreAdapterError::LoreInternal("already exists".to_string()),
            103 => LoreAdapterError::LoreInternal("connection error".to_string()),
            -1 => LoreAdapterError::LoreInternal("internal error".to_string()),
            other => LoreAdapterError::LoreInternal(format!("unknown error code: {other}")),
        }
    }
}

impl LoreAdapterError {
    /// Returns true if this error indicates the operation was cancelled.
    #[must_use]
    pub fn is_cancelled(&self) -> bool {
        matches!(self, Self::Cancelled)
    }

    /// Returns true if this error indicates a timeout.
    #[must_use]
    pub fn is_timeout(&self) -> bool {
        matches!(self, Self::Timeout(_))
    }
}
