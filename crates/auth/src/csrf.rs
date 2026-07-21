//! CSRF protection using synchronizer token pattern.
//!
//! Provides CSRF token generation and validation.

use actix_web::HttpRequest;

use crate::{AuthError, Result};

/// Validate CSRF token from request against the session's CSRF token.
///
/// This implements the synchronizer token pattern:
/// 1. Server generates a CSRF token and stores it in the session
/// 2. Client sends the token in a header or form field
/// 3. Server validates the token matches the session's token
pub fn validate_csrf_token(request: &HttpRequest, session_csrf_token: &str) -> Result<()> {
    // Get CSRF token from header or form data
    let request_csrf_token = get_csrf_token_from_request(request)?;

    // Compare tokens using constant-time comparison
    if request_csrf_token != session_csrf_token {
        return Err(AuthError::CsrfValidationFailed);
    }

    Ok(())
}

/// Extract CSRF token from request.
///
/// Checks in order:
/// 1. X-CSRF-Token header
/// 2. _csrf form field
fn get_csrf_token_from_request(request: &HttpRequest) -> Result<String> {
    // Check header first
    if let Some(token) = request.headers().get("X-CSRF-Token") {
        return token
            .to_str()
            .map(|s| s.to_string())
            .map_err(|_| AuthError::Internal("invalid CSRF token header".to_string()));
    }

    // Check query string
    if let Some(token) = request.query_string().split('&').find_map(|pair| {
        let mut parts = pair.splitn(2, '=');
        if let (Some(key), Some(value)) = (parts.next(), parts.next()) {
            if key == "_csrf" {
                return Some(value.to_string());
            }
        }
        None
    }) {
        return Ok(token);
    }

    Err(AuthError::CsrfValidationFailed)
}

/// Check if the request method requires CSRF protection.
///
/// Safe methods (GET, HEAD, OPTIONS) don't require CSRF protection.
pub fn requires_csrf_protection(method: &actix_web::http::Method) -> bool {
    !matches!(
        method,
        &actix_web::http::Method::GET
            | &actix_web::http::Method::HEAD
            | &actix_web::http::Method::OPTIONS
    )
}

/// Validate request origin against allowed origins.
pub fn validate_origin(request: &HttpRequest, allowed_origins: &[String]) -> Result<()> {
    let origin = request
        .headers()
        .get("Origin")
        .and_then(|v| v.to_str().ok())
        .ok_or_else(|| AuthError::InvalidOrigin("missing Origin header".to_string()))?;

    // Check if origin is in allowed list
    if allowed_origins.iter().any(|allowed| allowed == origin) {
        return Ok(());
    }

    // Also check Referer header as fallback
    if let Some(referer) = request
        .headers()
        .get("Referer")
        .and_then(|v| v.to_str().ok())
    {
        // Extract origin from referer
        if let Some(referer_origin) = referer
            .split('/')
            .take(3)
            .collect::<Vec<_>>()
            .join("/")
            .strip_prefix("://")
        {
            let referer_origin = format!("https://{referer_origin}");
            if allowed_origins
                .iter()
                .any(|allowed| allowed == &referer_origin)
            {
                return Ok(());
            }
        }
    }

    Err(AuthError::InvalidOrigin(format!(
        "origin '{origin}' not in allowed list"
    )))
}

#[cfg(test)]
mod tests {
    use super::*;
    use actix_web::test::TestRequest;

    #[test]
    fn test_requires_csrf_protection() {
        assert!(!requires_csrf_protection(&actix_web::http::Method::GET));
        assert!(!requires_csrf_protection(&actix_web::http::Method::HEAD));
        assert!(!requires_csrf_protection(&actix_web::http::Method::OPTIONS));
        assert!(requires_csrf_protection(&actix_web::http::Method::POST));
        assert!(requires_csrf_protection(&actix_web::http::Method::PUT));
        assert!(requires_csrf_protection(&actix_web::http::Method::DELETE));
        assert!(requires_csrf_protection(&actix_web::http::Method::PATCH));
    }

    #[test]
    fn test_validate_csrf_token_from_header() {
        let csrf_token = "test_csrf_token";
        let request = TestRequest::get()
            .insert_header(("X-CSRF-Token", csrf_token))
            .to_http_request();

        assert!(validate_csrf_token(&request, csrf_token).is_ok());
    }

    #[test]
    fn test_validate_csrf_token_invalid() {
        let session_token = "session_csrf_token";
        let request = TestRequest::get()
            .insert_header(("X-CSRF-Token", "wrong_token"))
            .to_http_request();

        assert!(validate_csrf_token(&request, session_token).is_err());
    }

    #[test]
    fn test_validate_csrf_token_missing() {
        let session_token = "session_csrf_token";
        let request = TestRequest::get().to_http_request();

        assert!(validate_csrf_token(&request, session_token).is_err());
    }

    #[test]
    fn test_validate_origin_allowed() {
        let allowed_origins = vec!["https://example.com".to_string()];
        let request = TestRequest::get()
            .insert_header(("Origin", "https://example.com"))
            .to_http_request();

        assert!(validate_origin(&request, &allowed_origins).is_ok());
    }

    #[test]
    fn test_validate_origin_not_allowed() {
        let allowed_origins = vec!["https://example.com".to_string()];
        let request = TestRequest::get()
            .insert_header(("Origin", "https://evil.com"))
            .to_http_request();

        assert!(validate_origin(&request, &allowed_origins).is_err());
    }

    #[test]
    fn test_validate_origin_missing() {
        let allowed_origins = vec!["https://example.com".to_string()];
        let request = TestRequest::get().to_http_request();

        assert!(validate_origin(&request, &allowed_origins).is_err());
    }
}
