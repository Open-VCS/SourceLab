//! Domain error types.

/// Result type alias for domain operations.
pub type Result<T> = std::result::Result<T, DomainError>;

/// Errors that can occur in domain operations.
#[derive(Debug, thiserror::Error)]
pub enum DomainError {
    /// The requested resource was not found.
    #[error("not found: {0}")]
    NotFound(String),

    /// The resource already exists (e.g., duplicate slug).
    #[error("conflict: {0}")]
    Conflict(String),

    /// The operation is invalid given the current state.
    #[error("invalid operation: {0}")]
    InvalidOperation(String),

    /// The caller lacks permission for this operation.
    #[error("permission denied: {0}")]
    PermissionDenied(String),

    /// A dependency is unavailable.
    #[error("dependency unavailable: {0}")]
    DependencyUnavailable(String),

    /// An internal error occurred.
    #[error("internal error: {0}")]
    Internal(String),

    /// Invalid credentials (wrong email/password).
    #[error("invalid credentials")]
    InvalidCredentials,

    /// User already exists (duplicate email or username).
    #[error("{0}")]
    UserAlreadyExists(String),

    /// Authentication required (no valid session).
    #[error("authentication required")]
    AuthenticationRequired,
}

impl DomainError {
    /// Returns the HTTP status code for this error.
    pub fn status_code(&self) -> u16 {
        match self {
            Self::NotFound(_) => 404,
            Self::Conflict(_) => 409,
            Self::InvalidOperation(_) => 422,
            Self::PermissionDenied(_) => 403,
            Self::DependencyUnavailable(_) => 503,
            Self::Internal(_) => 500,
            Self::InvalidCredentials => 401,
            Self::UserAlreadyExists(_) => 409,
            Self::AuthenticationRequired => 401,
        }
    }
}
