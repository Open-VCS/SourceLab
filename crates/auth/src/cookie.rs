//! Cookie handling for session management.
//!
//! Provides HttpOnly, Secure, SameSite cookies for session tokens.

use actix_web::cookie::{Cookie, SameSite};
use chrono::{DateTime, Utc};
use time::Duration;

use crate::Result;

/// Cookie configuration.
#[derive(Debug, Clone)]
pub struct CookieConfig {
    /// Cookie name for session token.
    pub session_cookie_name: String,
    /// Cookie name for CSRF token.
    pub csrf_cookie_name: String,
    /// Cookie domain.
    pub domain: Option<String>,
    /// Cookie path.
    pub path: String,
    /// Whether to use Secure flag.
    pub secure: bool,
    /// SameSite policy.
    pub same_site: SameSite,
    /// Session duration in days (for cookie expiry).
    pub max_age_days: i64,
}

impl Default for CookieConfig {
    fn default() -> Self {
        Self {
            session_cookie_name: "sourcelab_session".to_string(),
            csrf_cookie_name: "sourcelab_csrf".to_string(),
            domain: None,
            path: "/".to_string(),
            secure: true,
            same_site: SameSite::Strict,
            max_age_days: 30,
        }
    }
}

/// Create a session cookie.
pub fn create_session_cookie(
    config: &CookieConfig,
    token: &str,
    expires_at: DateTime<Utc>,
) -> Result<Cookie<'static>> {
    let mut builder = Cookie::build(config.session_cookie_name.clone(), token.to_string())
        .path(config.path.clone())
        .http_only(true)
        .secure(config.secure)
        .same_site(config.same_site);

    if let Some(domain) = &config.domain {
        builder = builder.domain(domain.clone());
    }

    // Set expiry
    let max_age = (expires_at - Utc::now()).num_seconds();
    if max_age > 0 {
        builder = builder.max_age(Duration::seconds(max_age));
    }

    Ok(builder.finish())
}

/// Create a CSRF cookie (for synchronizer token pattern).
pub fn create_csrf_cookie(
    config: &CookieConfig,
    token: &str,
    expires_at: DateTime<Utc>,
) -> Result<Cookie<'static>> {
    let mut builder = Cookie::build(config.csrf_cookie_name.clone(), token.to_string())
        .path(config.path.clone())
        .http_only(false) // CSRF token needs to be readable by JavaScript
        .secure(config.secure)
        .same_site(config.same_site);

    if let Some(domain) = &config.domain {
        builder = builder.domain(domain.clone());
    }

    // Set expiry
    let max_age = (expires_at - Utc::now()).num_seconds();
    if max_age > 0 {
        builder = builder.max_age(Duration::seconds(max_age));
    }

    Ok(builder.finish())
}

/// Create a clear session cookie (for logout).
pub fn clear_session_cookie(config: &CookieConfig) -> Cookie<'static> {
    Cookie::build(config.session_cookie_name.clone(), "")
        .path(config.path.clone())
        .http_only(true)
        .secure(config.secure)
        .same_site(config.same_site)
        .max_age(Duration::seconds(0))
        .finish()
}

/// Create a clear CSRF cookie (for logout).
pub fn clear_csrf_cookie(config: &CookieConfig) -> Cookie<'static> {
    Cookie::build(config.csrf_cookie_name.clone(), "")
        .path(config.path.clone())
        .http_only(false)
        .secure(config.secure)
        .same_site(config.same_site)
        .max_age(Duration::seconds(0))
        .finish()
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn test_create_session_cookie() {
        let config = CookieConfig::default();
        let token = "test_session_token";
        let expires_at = Utc::now() + chrono::Duration::days(30);

        let cookie = create_session_cookie(&config, token, expires_at).unwrap();

        assert_eq!(cookie.name(), config.session_cookie_name);
        assert_eq!(cookie.value(), token);
        assert_eq!(cookie.http_only(), Some(true));
        assert_eq!(cookie.secure(), Some(true));
        assert_eq!(cookie.same_site(), Some(SameSite::Strict));
    }

    #[test]
    fn test_create_csrf_cookie() {
        let config = CookieConfig::default();
        let token = "test_csrf_token";
        let expires_at = Utc::now() + chrono::Duration::days(30);

        let cookie = create_csrf_cookie(&config, token, expires_at).unwrap();

        assert_eq!(cookie.name(), config.csrf_cookie_name);
        assert_eq!(cookie.value(), token);
        assert_eq!(cookie.http_only(), Some(false)); // CSRF needs to be readable by JS
        assert_eq!(cookie.secure(), Some(true));
    }

    #[test]
    fn test_clear_session_cookie() {
        let config = CookieConfig::default();
        let cookie = clear_session_cookie(&config);

        assert_eq!(cookie.name(), config.session_cookie_name);
        assert_eq!(cookie.value(), "");
        assert!(cookie.max_age().unwrap().whole_seconds() == 0);
    }

    #[test]
    fn test_clear_csrf_cookie() {
        let config = CookieConfig::default();
        let cookie = clear_csrf_cookie(&config);

        assert_eq!(cookie.name(), config.csrf_cookie_name);
        assert_eq!(cookie.value(), "");
    }

    #[test]
    fn test_cookie_with_domain() {
        let config = CookieConfig {
            domain: Some("example.com".to_string()),
            ..Default::default()
        };
        let token = "test_token";
        let expires_at = Utc::now() + chrono::Duration::days(30);

        let cookie = create_session_cookie(&config, token, expires_at).unwrap();

        assert_eq!(cookie.domain(), Some("example.com"));
    }

    #[test]
    fn test_cookie_with_custom_path() {
        let config = CookieConfig {
            path: "/api".to_string(),
            ..Default::default()
        };
        let token = "test_token";
        let expires_at = Utc::now() + chrono::Duration::days(30);

        let cookie = create_session_cookie(&config, token, expires_at).unwrap();

        assert_eq!(cookie.path(), Some("/api"));
    }

    #[test]
    fn test_csrf_cookie_with_domain() {
        let config = CookieConfig {
            domain: Some("example.com".to_string()),
            ..Default::default()
        };
        let token = "test_csrf_token";
        let expires_at = Utc::now() + chrono::Duration::days(30);

        let cookie = create_csrf_cookie(&config, token, expires_at).unwrap();

        assert_eq!(cookie.name(), config.csrf_cookie_name);
        assert_eq!(cookie.value(), token);
        assert_eq!(cookie.domain(), Some("example.com"));
        assert_eq!(cookie.http_only(), Some(false));
        assert_eq!(cookie.secure(), Some(true));
    }

    #[test]
    fn test_csrf_cookie_with_custom_path() {
        let config = CookieConfig {
            path: "/api".to_string(),
            ..Default::default()
        };
        let token = "test_csrf_token";
        let expires_at = Utc::now() + chrono::Duration::days(30);

        let cookie = create_csrf_cookie(&config, token, expires_at).unwrap();

        assert_eq!(cookie.path(), Some("/api"));
        assert_eq!(cookie.http_only(), Some(false));
    }

    #[test]
    fn test_clear_csrf_cookie_thorough() {
        let config = CookieConfig {
            domain: Some("example.com".to_string()),
            ..Default::default()
        };
        let cookie = clear_csrf_cookie(&config);

        assert_eq!(cookie.name(), config.csrf_cookie_name);
        assert_eq!(cookie.value(), "");
        assert_eq!(cookie.http_only(), Some(false));
        assert_eq!(cookie.secure(), Some(true));
        assert!(cookie.max_age().is_some_and(|m| m.whole_seconds() == 0));
    }

    #[test]
    fn test_clear_session_cookie_thorough() {
        let config = CookieConfig {
            domain: Some("example.com".to_string()),
            ..Default::default()
        };
        let cookie = clear_session_cookie(&config);

        assert_eq!(cookie.name(), config.session_cookie_name);
        assert_eq!(cookie.value(), "");
        assert_eq!(cookie.http_only(), Some(true));
        assert_eq!(cookie.secure(), Some(true));
        assert!(cookie.max_age().is_some_and(|m| m.whole_seconds() == 0));
    }
}
