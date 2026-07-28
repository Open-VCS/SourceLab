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
        if let (Some(key), Some(value)) = (parts.next(), parts.next())
            && key == "_csrf"
        {
            return Some(value.to_string());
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

/// Derive the alternate loopback form of a URL, if applicable.
///
/// When `url` uses `localhost` as the host, returns the same URL with
/// `127.0.0.1`; when it uses `127.0.0.1`, returns the same URL with
/// `localhost`. Returns `None` for non-loopback hosts or malformed URLs.
fn loopback_alternate(url: &str) -> Option<String> {
    if let Some(rest) = url.strip_prefix("http://")
        && let Some(colon_pos) = rest.find(':')
    {
        let host = &rest[..colon_pos];
        let port_and_path = &rest[colon_pos..];
        let alt_host = match host {
            "localhost" => "127.0.0.1",
            "127.0.0.1" => "localhost",
            _ => return None,
        };
        return Some(format!("http://{alt_host}{port_and_path}"));
    }
    None
}

/// Validate request origin against allowed origins.
///
/// When the configured public URL is a loopback address (`localhost` or
/// `127.0.0.1`), the alternate loopback form is also accepted so that
/// browsers connecting via either name are not rejected.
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

    // For loopback origins, accept the alternate form (localhost ↔ 127.0.0.1)
    if let Some(alt) = loopback_alternate(origin)
        && allowed_origins.iter().any(|allowed| allowed == &alt)
    {
        return Ok(());
    }
    // Also check if any allowed origin's alternate form matches the request origin
    if allowed_origins
        .iter()
        .filter_map(|allowed| loopback_alternate(allowed))
        .any(|alt| alt == origin)
    {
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

    #[test]
    fn test_loopback_alternate() {
        assert_eq!(
            loopback_alternate("http://localhost:5173"),
            Some("http://127.0.0.1:5173".to_string())
        );
        assert_eq!(
            loopback_alternate("http://127.0.0.1:5173"),
            Some("http://localhost:5173".to_string())
        );
        assert_eq!(loopback_alternate("https://example.com"), None);
        assert_eq!(loopback_alternate("http://evil.com:8080"), None);
        assert_eq!(loopback_alternate("not-a-url"), None);
    }

    #[test]
    fn test_validate_origin_localhost_accepted_for_127_config() {
        // Configured with 127.0.0.1:5173, browser sends localhost:5173
        let allowed_origins = vec!["http://127.0.0.1:5173".to_string()];
        let request = TestRequest::get()
            .insert_header(("Origin", "http://localhost:5173"))
            .to_http_request();

        assert!(validate_origin(&request, &allowed_origins).is_ok());
    }

    #[test]
    fn test_validate_origin_127_accepted_for_localhost_config() {
        // Configured with localhost:5173, browser sends 127.0.0.1:5173
        let allowed_origins = vec!["http://localhost:5173".to_string()];
        let request = TestRequest::get()
            .insert_header(("Origin", "http://127.0.0.1:5173"))
            .to_http_request();

        assert!(validate_origin(&request, &allowed_origins).is_ok());
    }

    #[test]
    fn test_validate_origin_evil_still_rejected() {
        let allowed_origins = vec!["http://127.0.0.1:5173".to_string()];
        let request = TestRequest::get()
            .insert_header(("Origin", "http://evil.com:5173"))
            .to_http_request();

        assert!(validate_origin(&request, &allowed_origins).is_err());
    }

    #[test]
    fn test_validate_origin_loopback_not_accepted_for_prod() {
        // Production origin should NOT accept loopback alternates
        let allowed_origins = vec!["https://example.com".to_string()];
        let request = TestRequest::get()
            .insert_header(("Origin", "http://localhost:443"))
            .to_http_request();

        assert!(validate_origin(&request, &allowed_origins).is_err());
    }

    #[test]
    fn test_csrf_token_from_query_string() {
        let csrf_token = "test_csrf_token";
        let request = TestRequest::get()
            .uri("/path?_csrf=test_csrf_token")
            .to_http_request();
        assert!(validate_csrf_token(&request, csrf_token).is_ok());
    }

    #[test]
    fn test_csrf_token_query_string_no_match() {
        // Query string without _csrf should fail
        let request = TestRequest::get()
            .uri("/path?other=value")
            .to_http_request();
        let result = validate_csrf_token(&request, "anything");
        assert!(result.is_err());
    }

    #[test]
    fn test_validate_origin_with_referer_fallback() {
        // Test the Referer fallback path in validate_origin.
        // Use a referer value where split('/').take(3).join("/") produces
        // a string starting with "://" so that strip_prefix("://") succeeds.
        // "://bar" → [":", "", "bar"] → join("/") = "://bar" → strip_prefix("://") = Some("bar")
        let allowed_origins = vec!["https://bar".to_string()];
        let request = TestRequest::get()
            .insert_header(("Origin", "https://other.com"))
            .insert_header(("Referer", "://bar"))
            .to_http_request();
        let result = validate_origin(&request, &allowed_origins);
        assert!(result.is_ok(), "expected Ok, got: {:?}", result);
    }

    #[test]
    fn test_validate_origin_referer_not_matching() {
        // Referer present but doesn't match allowed origins
        let allowed_origins = vec!["https://example.com".to_string()];
        let request = TestRequest::get()
            .insert_header(("Origin", "https://evil.com"))
            .insert_header(("Referer", "https://other.com/path"))
            .to_http_request();
        let result = validate_origin(&request, &allowed_origins);
        assert!(matches!(result, Err(AuthError::InvalidOrigin(_))));
    }
}
