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
            "error": {
                "code": status.as_u16(),
                "message": self.0.to_string(),
            }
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
