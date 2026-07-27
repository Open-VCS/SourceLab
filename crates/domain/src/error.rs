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

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn not_found_display_and_status() {
        let err = DomainError::NotFound("user".to_string());
        assert_eq!(err.to_string(), "not found: user");
        assert_eq!(err.status_code(), 404);
    }

    #[test]
    fn conflict_display_and_status() {
        let err = DomainError::Conflict("slug exists".to_string());
        assert_eq!(err.to_string(), "conflict: slug exists");
        assert_eq!(err.status_code(), 409);
    }

    #[test]
    fn invalid_operation_display_and_status() {
        let err = DomainError::InvalidOperation("bad state".to_string());
        assert_eq!(err.to_string(), "invalid operation: bad state");
        assert_eq!(err.status_code(), 422);
    }

    #[test]
    fn permission_denied_display_and_status() {
        let err = DomainError::PermissionDenied("no access".to_string());
        assert_eq!(err.to_string(), "permission denied: no access");
        assert_eq!(err.status_code(), 403);
    }

    #[test]
    fn dependency_unavailable_display_and_status() {
        let err = DomainError::DependencyUnavailable("db down".to_string());
        assert_eq!(err.to_string(), "dependency unavailable: db down");
        assert_eq!(err.status_code(), 503);
    }

    #[test]
    fn internal_display_and_status() {
        let err = DomainError::Internal("oops".to_string());
        assert_eq!(err.to_string(), "internal error: oops");
        assert_eq!(err.status_code(), 500);
    }

    #[test]
    fn invalid_credentials_display_and_status() {
        let err = DomainError::InvalidCredentials;
        assert_eq!(err.to_string(), "invalid credentials");
        assert_eq!(err.status_code(), 401);
    }

    #[test]
    fn user_already_exists_display_and_status() {
        let err = DomainError::UserAlreadyExists("email taken".to_string());
        assert_eq!(err.to_string(), "email taken");
        assert_eq!(err.status_code(), 409);
    }

    #[test]
    fn authentication_required_display_and_status() {
        let err = DomainError::AuthenticationRequired;
        assert_eq!(err.to_string(), "authentication required");
        assert_eq!(err.status_code(), 401);
    }

    #[test]
    fn result_type_alias_works() {
        let _ok: Result<i32> = Ok(42);
        let err: Result<i32> = Err(DomainError::Internal("fail".to_string()));
        assert!(err.is_err());
    }
}
