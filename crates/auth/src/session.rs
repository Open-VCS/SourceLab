//! Session token generation and validation.

use chrono::{DateTime, Duration, Utc};
use uuid::Uuid;

use crate::Result;

/// Session token length in bytes (32 bytes = 256 bits).
const SESSION_TOKEN_BYTES: usize = 32;

/// Generate a cryptographically secure session token.
///
/// Returns a URL-safe base64 encoded string.
pub fn generate_session_token() -> Result<String> {
    use base64::Engine;
    use rand::RngCore;

    let mut token_bytes = [0u8; SESSION_TOKEN_BYTES];
    rand::thread_rng().fill_bytes(&mut token_bytes);

    Ok(base64::engine::general_purpose::URL_SAFE_NO_PAD.encode(token_bytes))
}

/// Generate a CSRF token.
///
/// Returns a URL-safe base64 encoded string.
pub fn generate_csrf_token() -> Result<String> {
    use base64::Engine;
    use rand::RngCore;

    let mut token_bytes = [0u8; 32];
    rand::thread_rng().fill_bytes(&mut token_bytes);

    Ok(base64::engine::general_purpose::URL_SAFE_NO_PAD.encode(token_bytes))
}

/// Session configuration.
#[derive(Debug, Clone)]
pub struct SessionConfig {
    /// Session duration in days.
    pub duration_days: i64,
    /// Whether to rotate session on each request.
    pub rotate_on_request: bool,
    /// Session rotation interval in days.
    pub rotation_interval_days: i64,
}

impl Default for SessionConfig {
    fn default() -> Self {
        Self {
            duration_days: 30,
            rotate_on_request: true,
            rotation_interval_days: 7,
        }
    }
}

/// Session token with metadata.
#[derive(Debug, Clone)]
pub struct SessionToken {
    /// Session ID.
    pub id: Uuid,
    /// User ID.
    pub user_id: Uuid,
    /// Session token.
    pub token: String,
    /// CSRF token.
    pub csrf_token: String,
    /// Creation timestamp.
    pub created_at: DateTime<Utc>,
    /// Expiration timestamp.
    pub expires_at: DateTime<Utc>,
    /// Last rotation timestamp.
    pub last_rotated_at: DateTime<Utc>,
}

impl SessionToken {
    /// Create a new session token.
    pub fn new(user_id: Uuid, config: &SessionConfig) -> Result<Self> {
        let now = Utc::now();
        Ok(Self {
            id: Uuid::new_v4(),
            user_id,
            token: generate_session_token()?,
            csrf_token: generate_csrf_token()?,
            created_at: now,
            expires_at: now + Duration::days(config.duration_days),
            last_rotated_at: now,
        })
    }

    /// Check if the session is expired.
    pub fn is_expired(&self) -> bool {
        Utc::now() > self.expires_at
    }

    /// Check if the session should be rotated.
    pub fn should_rotate(&self, config: &SessionConfig) -> bool {
        if !config.rotate_on_request {
            return false;
        }
        Utc::now() > self.last_rotated_at + Duration::days(config.rotation_interval_days)
    }

    /// Rotate the session token.
    pub fn rotate(&mut self) -> Result<()> {
        self.token = generate_session_token()?;
        self.csrf_token = generate_csrf_token()?;
        self.last_rotated_at = Utc::now();
        Ok(())
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn test_generate_session_token() {
        let token = generate_session_token().unwrap();
        assert!(!token.is_empty());
        // Should be URL-safe base64
        assert!(
            token
                .chars()
                .all(|c| c.is_alphanumeric() || c == '-' || c == '_')
        );
    }

    #[test]
    fn test_generate_csrf_token() {
        let token = generate_csrf_token().unwrap();
        assert!(!token.is_empty());
    }

    #[test]
    fn test_session_token_unique() {
        let token1 = generate_session_token().unwrap();
        let token2 = generate_session_token().unwrap();
        assert_ne!(token1, token2);
    }

    #[test]
    fn test_session_token_new() {
        let user_id = Uuid::new_v4();
        let config = SessionConfig::default();
        let session = SessionToken::new(user_id, &config).unwrap();

        assert_eq!(session.user_id, user_id);
        assert!(!session.token.is_empty());
        assert!(!session.csrf_token.is_empty());
        assert!(!session.is_expired());
    }

    #[test]
    fn test_session_token_not_expired() {
        let user_id = Uuid::new_v4();
        let config = SessionConfig {
            duration_days: 30,
            ..Default::default()
        };
        let session = SessionToken::new(user_id, &config).unwrap();

        assert!(!session.is_expired());
    }

    #[test]
    fn test_session_token_expired() {
        let user_id = Uuid::new_v4();
        let config = SessionConfig {
            duration_days: -1, // Expired yesterday
            ..Default::default()
        };
        let session = SessionToken::new(user_id, &config).unwrap();

        assert!(session.is_expired());
    }

    #[test]
    fn test_session_token_should_rotate() {
        let user_id = Uuid::new_v4();
        let config = SessionConfig {
            rotate_on_request: true,
            rotation_interval_days: 0, // Rotate immediately
            ..Default::default()
        };
        let mut session = SessionToken::new(user_id, &config).unwrap();

        // Should rotate because rotation_interval_days is 0
        assert!(session.should_rotate(&config));
    }

    #[test]
    fn test_session_token_should_not_rotate() {
        let user_id = Uuid::new_v4();
        let config = SessionConfig {
            rotate_on_request: false,
            rotation_interval_days: 0,
            ..Default::default()
        };
        let session = SessionToken::new(user_id, &config).unwrap();

        // Should not rotate because rotate_on_request is false
        assert!(!session.should_rotate(&config));
    }

    #[test]
    fn test_session_token_rotate() {
        let user_id = Uuid::new_v4();
        let config = SessionConfig::default();
        let mut session = SessionToken::new(user_id, &config).unwrap();

        let original_token = session.token.clone();
        let original_csrf = session.csrf_token.clone();

        session.rotate().unwrap();

        assert_ne!(session.token, original_token);
        assert_ne!(session.csrf_token, original_csrf);
    }
}
