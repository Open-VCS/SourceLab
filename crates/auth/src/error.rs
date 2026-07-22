//! Authentication error types.

/// Result type alias for authentication operations.
pub type Result<T> = std::result::Result<T, AuthError>;

/// Errors that can occur in authentication operations.
#[derive(Debug, thiserror::Error)]
pub enum AuthError {
    /// Invalid credentials.
    #[error("invalid credentials")]
    InvalidCredentials,

    /// User already exists.
    #[error("user already exists")]
    UserAlreadyExists,

    /// User not found.
    #[error("user not found")]
    UserNotFound,

    /// Session not found or expired.
    #[error("session not found or expired")]
    SessionNotFound,

    /// Invalid session token.
    #[error("invalid session token")]
    InvalidSessionToken,

    /// Password hashing error.
    #[error("password hashing error: {0}")]
    PasswordHashing(String),

    /// CSRF token validation failed.
    #[error("CSRF token validation failed")]
    CsrfValidationFailed,

    /// Invalid origin.
    #[error("invalid origin: {0}")]
    InvalidOrigin(String),

    /// Internal error.
    #[error("internal error: {0}")]
    Internal(String),
}

impl From<AuthError> for sourcelab_domain::DomainError {
    fn from(err: AuthError) -> Self {
        match err {
            AuthError::InvalidCredentials => Self::InvalidCredentials,
            AuthError::UserAlreadyExists => {
                Self::UserAlreadyExists("user already exists".to_string())
            }
            AuthError::UserNotFound => Self::InvalidCredentials,
            AuthError::SessionNotFound => Self::AuthenticationRequired,
            AuthError::InvalidSessionToken => Self::InvalidCredentials,
            AuthError::PasswordHashing(msg) => Self::Internal(format!("password hashing: {msg}")),
            AuthError::CsrfValidationFailed => {
                Self::PermissionDenied("CSRF token validation failed".to_string())
            }
            AuthError::InvalidOrigin(msg) => Self::PermissionDenied(msg),
            AuthError::Internal(msg) => Self::Internal(msg),
        }
    }
}
