//! User and authenticated-session contracts.

use chrono::{DateTime, Utc};
use serde::{Deserialize, Serialize};

use sourcelab_primitives::{SessionId, UserId};

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct User {
    pub id: UserId,
    pub username: String,
    pub email: String,
    pub created_at: DateTime<Utc>,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct Session {
    pub id: SessionId,
    pub user_id: UserId,
    pub csrf_token: String,
    pub created_at: DateTime<Utc>,
    pub expires_at: DateTime<Utc>,
    pub last_rotated_at: DateTime<Utc>,
}

#[cfg(test)]
mod tests {
    use super::*;
    use sourcelab_primitives::{SessionId, UserId};

    #[test]
    fn user_construction() {
        let id = UserId::new();
        let user = User {
            id,
            username: "alice".to_string(),
            email: "alice@example.com".to_string(),
            created_at: Utc::now(),
        };
        assert_eq!(user.id, id);
        assert_eq!(user.username, "alice");
        assert_eq!(user.email, "alice@example.com");
    }

    #[test]
    fn session_construction() {
        let now = Utc::now();
        let session = Session {
            id: SessionId::new(),
            user_id: UserId::new(),
            csrf_token: "token123".to_string(),
            created_at: now,
            expires_at: now,
            last_rotated_at: now,
        };
        assert_eq!(session.csrf_token, "token123");
        assert!(session.expires_at > now - chrono::Duration::seconds(1));
    }
}
