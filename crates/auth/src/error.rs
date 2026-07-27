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

#[cfg(test)]
mod tests {
    use super::*;
    use sourcelab_domain::DomainError;

    // ── AuthError → DomainError conversions ──

    #[test]
    fn invalid_credentials_to_domain() {
        let err = AuthError::InvalidCredentials;
        let domain: DomainError = err.into();
        assert_eq!(domain.to_string(), "invalid credentials");
        assert_eq!(domain.status_code(), 401);
    }

    #[test]
    fn user_already_exists_to_domain() {
        let err = AuthError::UserAlreadyExists;
        let domain: DomainError = err.into();
        assert_eq!(domain.to_string(), "user already exists");
        assert_eq!(domain.status_code(), 409);
    }

    #[test]
    fn user_not_found_to_domain() {
        let err = AuthError::UserNotFound;
        let domain: DomainError = err.into();
        assert_eq!(domain.to_string(), "invalid credentials");
        assert_eq!(domain.status_code(), 401);
    }

    #[test]
    fn session_not_found_to_domain() {
        let err = AuthError::SessionNotFound;
        let domain: DomainError = err.into();
        assert_eq!(domain.to_string(), "authentication required");
        assert_eq!(domain.status_code(), 401);
    }

    #[test]
    fn invalid_session_token_to_domain() {
        let err = AuthError::InvalidSessionToken;
        let domain: DomainError = err.into();
        assert_eq!(domain.to_string(), "invalid credentials");
        assert_eq!(domain.status_code(), 401);
    }

    #[test]
    fn password_hashing_to_domain() {
        let err = AuthError::PasswordHashing("bcrypt failed".into());
        let domain: DomainError = err.into();
        assert_eq!(domain.to_string(), "internal error: password hashing: bcrypt failed");
        assert_eq!(domain.status_code(), 500);
    }

    #[test]
    fn csrf_validation_failed_to_domain() {
        let err = AuthError::CsrfValidationFailed;
        let domain: DomainError = err.into();
        assert_eq!(domain.to_string(), "permission denied: CSRF token validation failed");
        assert_eq!(domain.status_code(), 403);
    }

    #[test]
    fn invalid_origin_to_domain() {
        let err = AuthError::InvalidOrigin("bad-host".into());
        let domain: DomainError = err.into();
        assert_eq!(domain.to_string(), "permission denied: bad-host");
        assert_eq!(domain.status_code(), 403);
    }

    #[test]
    fn internal_to_domain() {
        let err = AuthError::Internal("disk full".into());
        let domain: DomainError = err.into();
        assert_eq!(domain.to_string(), "internal error: disk full");
        assert_eq!(domain.status_code(), 500);
    }

    // ── AuthError Display impls ──

    #[test]
    fn display_invalid_credentials() {
        assert_eq!(AuthError::InvalidCredentials.to_string(), "invalid credentials");
    }

    #[test]
    fn display_user_already_exists() {
        assert_eq!(AuthError::UserAlreadyExists.to_string(), "user already exists");
    }

    #[test]
    fn display_user_not_found() {
        assert_eq!(AuthError::UserNotFound.to_string(), "user not found");
    }

    #[test]
    fn display_session_not_found() {
        assert_eq!(AuthError::SessionNotFound.to_string(), "session not found or expired");
    }

    #[test]
    fn display_invalid_session_token() {
        assert_eq!(AuthError::InvalidSessionToken.to_string(), "invalid session token");
    }

    #[test]
    fn display_password_hashing() {
        assert_eq!(
            AuthError::PasswordHashing("argon2 error".into()).to_string(),
            "password hashing error: argon2 error"
        );
    }

    #[test]
    fn display_csrf_validation_failed() {
        assert_eq!(
            AuthError::CsrfValidationFailed.to_string(),
            "CSRF token validation failed"
        );
    }

    #[test]
    fn display_invalid_origin() {
        assert_eq!(
            AuthError::InvalidOrigin("unknown".into()).to_string(),
            "invalid origin: unknown"
        );
    }

    #[test]
    fn display_internal() {
        assert_eq!(
            AuthError::Internal("oops".into()).to_string(),
            "internal error: oops"
        );
    }

    // ── Result type alias ──

    #[test]
    fn result_type_alias_ok() {
        let ok: Result<i32> = Ok(42);
        assert_eq!(ok.unwrap(), 42);
    }

    #[test]
    fn result_type_alias_err() {
        let err: Result<i32> = Err(AuthError::Internal("fail".into()));
        assert!(err.is_err());
        assert_eq!(err.unwrap_err().to_string(), "internal error: fail");
    }
}
