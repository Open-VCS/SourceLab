//! HTTP error types for the server.

use actix_web::HttpResponse;
use serde_json::json;

/// Application error for HTTP responses.
#[derive(Debug)]
pub struct AppError(pub sourcelab_domain::DomainError);

impl std::fmt::Display for AppError {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        write!(f, "{}", self.0)
    }
}

impl actix_web::ResponseError for AppError {
    fn error_response(&self) -> HttpResponse {
        let status = actix_web::http::StatusCode::from_u16(self.0.status_code())
            .unwrap_or(actix_web::http::StatusCode::INTERNAL_SERVER_ERROR);
        let body = json!({
            "error": self.0.to_string(),
        });
        HttpResponse::build(status).json(body)
    }

    fn status_code(&self) -> actix_web::http::StatusCode {
        actix_web::http::StatusCode::from_u16(self.0.status_code())
            .unwrap_or(actix_web::http::StatusCode::INTERNAL_SERVER_ERROR)
    }
}

impl From<sourcelab_domain::DomainError> for AppError {
    fn from(err: sourcelab_domain::DomainError) -> Self {
        Self(err)
    }
}
#[cfg(test)]
mod tests {
    use super::*;
    use actix_web::ResponseError;

    #[test]
    fn test_app_error_display() {
        let err = AppError(sourcelab_domain::DomainError::NotFound("test resource".to_string()));
        assert_eq!(format!("{err}"), "not found: test resource");
    }

    #[test]
    fn test_status_code_not_found() {
        let err = AppError(sourcelab_domain::DomainError::NotFound("x".into()));
        assert_eq!(err.status_code(), 404);
    }

    #[test]
    fn test_status_code_permission_denied() {
        let err = AppError(sourcelab_domain::DomainError::PermissionDenied("x".into()));
        assert_eq!(err.status_code(), 403);
    }

    #[test]
    fn test_status_code_authentication_required() {
        let err = AppError(sourcelab_domain::DomainError::AuthenticationRequired);
        assert_eq!(err.status_code(), 401);
    }

    #[test]
    fn test_status_code_conflict() {
        let err = AppError(sourcelab_domain::DomainError::Conflict("x".into()));
        assert_eq!(err.status_code(), 409);
    }

    #[test]
    fn test_status_code_invalid_operation() {
        let err = AppError(sourcelab_domain::DomainError::InvalidOperation("x".into()));
        assert_eq!(err.status_code(), 422);
    }

    #[test]
    fn test_status_code_internal() {
        let err = AppError(sourcelab_domain::DomainError::Internal("x".into()));
        assert_eq!(err.status_code(), 500);
    }

    #[test]
    fn test_from_domain_error() {
        let domain_err: sourcelab_domain::DomainError =
            sourcelab_domain::DomainError::NotFound("resource".to_string());
        let app_err: AppError = domain_err.into();
        assert_eq!(format!("{}", app_err.0), "not found: resource");
    }

    #[test]
    fn test_debug_format() {
        let err = AppError(sourcelab_domain::DomainError::NotFound("x".into()));
        let debug = format!("{:?}", err);
        assert!(debug.contains("x"));
        assert!(debug.contains("AppError"));
    }
}
