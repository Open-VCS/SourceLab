//! User identity management.
//!
//! Provides registration, login, logout, and current user operations.

use async_trait::async_trait;
use chrono::{DateTime, Utc};
use uuid::Uuid;

use crate::{AuthError, Result};

/// User registration request.
#[derive(Debug, Clone)]
pub struct RegisterRequest {
    pub username: String,
    pub email: String,
    pub password: String,
}

/// User login request.
#[derive(Debug, Clone)]
pub struct LoginRequest {
    pub email: String,
    pub password: String,
}

/// Authentication response.
#[derive(Debug, Clone)]
pub struct AuthResponse {
    pub user: UserProfile,
    pub session_token: String,
    pub csrf_token: String,
    pub expires_at: DateTime<Utc>,
}

/// User profile (safe to expose).
#[derive(Debug, Clone, serde::Serialize, serde::Deserialize)]
pub struct UserProfile {
    pub id: Uuid,
    pub username: String,
    pub email: String,
    pub created_at: DateTime<Utc>,
}

/// Repository trait for user persistence.
#[async_trait]
pub trait UserRepository: Send + Sync {
    /// Find a user by email.
    async fn find_by_email(&self, email: &str) -> Result<Option<UserProfile>>;

    /// Find a user by ID.
    async fn find_by_id(&self, id: Uuid) -> Result<Option<UserProfile>>;

    /// Create a new user.
    async fn create(&self, username: &str, email: &str, password_hash: &str)
    -> Result<UserProfile>;

    /// Check if email already exists.
    async fn email_exists(&self, email: &str) -> Result<bool>;

    /// Check if username already exists.
    async fn username_exists(&self, username: &str) -> Result<bool>;

    /// Get password hash by email.
    async fn get_password_hash_by_email(&self, email: &str) -> Result<Option<String>>;
}

/// Repository trait for session persistence.
#[async_trait]
pub trait SessionRepository: Send + Sync {
    /// Create a new session.
    async fn create(
        &self,
        user_id: Uuid,
        session_token: &str,
        csrf_token: &str,
        expires_at: DateTime<Utc>,
    ) -> Result<SessionInfo>;

    /// Find a session by token.
    async fn find_by_token(&self, token: &str) -> Result<Option<SessionInfo>>;

    /// Update session token (rotation).
    async fn update_token(
        &self,
        session_id: Uuid,
        new_token: &str,
        new_csrf_token: &str,
        new_expires_at: DateTime<Utc>,
    ) -> Result<()>;

    /// Delete a session.
    async fn delete(&self, session_id: Uuid) -> Result<()>;

    /// Delete all sessions for a user.
    async fn delete_all_for_user(&self, user_id: Uuid) -> Result<()>;

    /// Delete expired sessions.
    async fn delete_expired(&self) -> Result<u64>;
}

/// Session information.
#[derive(Debug, Clone)]
pub struct SessionInfo {
    pub id: Uuid,
    pub user_id: Uuid,
    pub session_token: String,
    pub csrf_token: String,
    pub created_at: DateTime<Utc>,
    pub expires_at: DateTime<Utc>,
}

/// Authentication service.
pub struct AuthService {
    user_repo: Box<dyn UserRepository>,
    session_repo: Box<dyn SessionRepository>,
}

impl AuthService {
    /// Create a new authentication service.
    pub fn new(
        user_repo: Box<dyn UserRepository>,
        session_repo: Box<dyn SessionRepository>,
    ) -> Self {
        Self {
            user_repo,
            session_repo,
        }
    }

    /// Register a new user.
    pub async fn register(&self, request: RegisterRequest) -> Result<AuthResponse> {
        // Validate input
        if request.username.is_empty() || request.email.is_empty() || request.password.is_empty() {
            return Err(AuthError::InvalidCredentials);
        }

        // Check if email already exists
        if self.user_repo.email_exists(&request.email).await? {
            return Err(AuthError::UserAlreadyExists);
        }

        // Check if username already exists
        if self.user_repo.username_exists(&request.username).await? {
            return Err(AuthError::UserAlreadyExists);
        }

        // Hash password
        let password_hash = crate::password::hash_password(&request.password)?;

        // Create user
        let user = self
            .user_repo
            .create(&request.username, &request.email, &password_hash)
            .await?;

        // Create session
        let session_config = crate::session::SessionConfig::default();
        let session_token = crate::session::SessionToken::new(user.id, &session_config)?;

        let session_info = self
            .session_repo
            .create(
                user.id,
                &session_token.token,
                &session_token.csrf_token,
                session_token.expires_at,
            )
            .await?;

        Ok(AuthResponse {
            user,
            session_token: session_info.session_token,
            csrf_token: session_info.csrf_token,
            expires_at: session_info.expires_at,
        })
    }

    /// Login a user.
    pub async fn login(&self, request: LoginRequest) -> Result<AuthResponse> {
        // Find user by email
        let user = self
            .user_repo
            .find_by_email(&request.email)
            .await?
            .ok_or(AuthError::InvalidCredentials)?;

        // Get password hash
        let password_hash = self
            .user_repo
            .get_password_hash_by_email(&request.email)
            .await?
            .ok_or(AuthError::InvalidCredentials)?;

        // Verify password
        if !crate::password::verify_password(&request.password, &password_hash)? {
            return Err(AuthError::InvalidCredentials);
        }

        // Create session
        let session_config = crate::session::SessionConfig::default();
        let session_token = crate::session::SessionToken::new(user.id, &session_config)?;

        let session_info = self
            .session_repo
            .create(
                user.id,
                &session_token.token,
                &session_token.csrf_token,
                session_token.expires_at,
            )
            .await?;

        Ok(AuthResponse {
            user,
            session_token: session_info.session_token,
            csrf_token: session_info.csrf_token,
            expires_at: session_info.expires_at,
        })
    }

    /// Logout a user (delete session).
    pub async fn logout(&self, session_token: &str) -> Result<()> {
        let session = self
            .session_repo
            .find_by_token(session_token)
            .await?
            .ok_or(AuthError::SessionNotFound)?;

        self.session_repo.delete(session.id).await?;
        Ok(())
    }

    /// Get current user from session token.
    pub async fn current_user(&self, session_token: &str) -> Result<UserProfile> {
        let session = self
            .session_repo
            .find_by_token(session_token)
            .await?
            .ok_or(AuthError::SessionNotFound)?;

        // Check if session is expired
        if Utc::now() > session.expires_at {
            self.session_repo.delete(session.id).await?;
            return Err(AuthError::SessionNotFound);
        }

        self.user_repo
            .find_by_id(session.user_id)
            .await?
            .ok_or(AuthError::UserNotFound)
    }

    /// Rotate session token.
    pub async fn rotate_session(&self, session_token: &str) -> Result<AuthResponse> {
        let session = self
            .session_repo
            .find_by_token(session_token)
            .await?
            .ok_or(AuthError::SessionNotFound)?;

        // Check if session is expired
        if Utc::now() > session.expires_at {
            self.session_repo.delete(session.id).await?;
            return Err(AuthError::SessionNotFound);
        }

        // Generate new tokens
        let new_token = crate::session::generate_session_token()?;
        let new_csrf_token = crate::session::generate_csrf_token()?;
        let session_config = crate::session::SessionConfig::default();
        let new_expires_at = Utc::now() + chrono::Duration::days(session_config.duration_days);

        // Update session
        self.session_repo
            .update_token(session.id, &new_token, &new_csrf_token, new_expires_at)
            .await?;

        // Get user
        let user = self
            .user_repo
            .find_by_id(session.user_id)
            .await?
            .ok_or(AuthError::UserNotFound)?;

        Ok(AuthResponse {
            user,
            session_token: new_token,
            csrf_token: new_csrf_token,
            expires_at: new_expires_at,
        })
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::collections::HashMap;
    use std::sync::Arc;
    use tokio::sync::Mutex;

    /// In-memory user repository for testing.
    struct MockUserRepository {
        users: Arc<Mutex<HashMap<String, UserProfile>>>,
        password_hashes: Arc<Mutex<HashMap<String, String>>>,
    }

    impl MockUserRepository {
        fn new() -> Self {
            Self {
                users: Arc::new(Mutex::new(HashMap::new())),
                password_hashes: Arc::new(Mutex::new(HashMap::new())),
            }
        }
    }

    #[async_trait]
    impl UserRepository for MockUserRepository {
        async fn find_by_email(&self, email: &str) -> Result<Option<UserProfile>> {
            let users = self.users.lock().await;
            Ok(users.values().find(|u| u.email == email).cloned())
        }

        async fn find_by_id(&self, id: Uuid) -> Result<Option<UserProfile>> {
            let users = self.users.lock().await;
            Ok(users.values().find(|u| u.id == id).cloned())
        }

        async fn create(
            &self,
            username: &str,
            email: &str,
            password_hash: &str,
        ) -> Result<UserProfile> {
            let user = UserProfile {
                id: Uuid::new_v4(),
                username: username.to_string(),
                email: email.to_string(),
                created_at: Utc::now(),
            };

            let mut users = self.users.lock().await;
            users.insert(user.id.to_string(), user.clone());

            let mut hashes = self.password_hashes.lock().await;
            hashes.insert(email.to_string(), password_hash.to_string());

            Ok(user)
        }

        async fn email_exists(&self, email: &str) -> Result<bool> {
            let users = self.users.lock().await;
            Ok(users.values().any(|u| u.email == email))
        }

        async fn username_exists(&self, username: &str) -> Result<bool> {
            let users = self.users.lock().await;
            Ok(users.values().any(|u| u.username == username))
        }

        async fn get_password_hash_by_email(&self, email: &str) -> Result<Option<String>> {
            let hashes = self.password_hashes.lock().await;
            Ok(hashes.get(email).cloned())
        }
    }

    /// In-memory session repository for testing.
    struct MockSessionRepository {
        sessions: Arc<Mutex<HashMap<String, SessionInfo>>>,
    }

    impl MockSessionRepository {
        fn new() -> Self {
            Self {
                sessions: Arc::new(Mutex::new(HashMap::new())),
            }
        }
    }

    #[async_trait]
    impl SessionRepository for MockSessionRepository {
        async fn create(
            &self,
            user_id: Uuid,
            session_token: &str,
            csrf_token: &str,
            expires_at: DateTime<Utc>,
        ) -> Result<SessionInfo> {
            let session = SessionInfo {
                id: Uuid::new_v4(),
                user_id,
                session_token: session_token.to_string(),
                csrf_token: csrf_token.to_string(),
                created_at: Utc::now(),
                expires_at,
            };

            let mut sessions = self.sessions.lock().await;
            sessions.insert(session.session_token.clone(), session.clone());

            Ok(session)
        }

        async fn find_by_token(&self, token: &str) -> Result<Option<SessionInfo>> {
            let sessions = self.sessions.lock().await;
            Ok(sessions.get(token).cloned())
        }

        async fn update_token(
            &self,
            session_id: Uuid,
            new_token: &str,
            new_csrf_token: &str,
            new_expires_at: DateTime<Utc>,
        ) -> Result<()> {
            let mut sessions = self.sessions.lock().await;

            // Find and remove old session
            let old_token = sessions
                .values()
                .find(|s| s.id == session_id)
                .map(|s| s.session_token.clone())
                .ok_or(AuthError::SessionNotFound)?;

            if let Some(mut session) = sessions.remove(&old_token) {
                session.session_token = new_token.to_string();
                session.csrf_token = new_csrf_token.to_string();
                session.expires_at = new_expires_at;
                sessions.insert(new_token.to_string(), session);
            }

            Ok(())
        }

        async fn delete(&self, session_id: Uuid) -> Result<()> {
            let mut sessions = self.sessions.lock().await;
            sessions.retain(|_, s| s.id != session_id);
            Ok(())
        }

        async fn delete_all_for_user(&self, _user_id: Uuid) -> Result<()> {
            // Simplified for testing
            Ok(())
        }

        async fn delete_expired(&self) -> Result<u64> {
            let mut sessions = self.sessions.lock().await;
            let now = Utc::now();
            let before = sessions.len();
            sessions.retain(|_, s| s.expires_at > now);
            Ok((before - sessions.len()) as u64)
        }
    }

    #[tokio::test]
    async fn test_register_success() {
        let user_repo = Box::new(MockUserRepository::new());
        let session_repo = Box::new(MockSessionRepository::new());
        let service = AuthService::new(user_repo, session_repo);

        let request = RegisterRequest {
            username: "testuser".to_string(),
            email: "test@example.com".to_string(),
            password: "secure_password".to_string(),
        };

        let response = service.register(request).await.unwrap();

        assert_eq!(response.user.username, "testuser");
        assert_eq!(response.user.email, "test@example.com");
        assert!(!response.session_token.is_empty());
        assert!(!response.csrf_token.is_empty());
    }

    #[tokio::test]
    async fn test_register_duplicate_email() {
        let user_repo = Box::new(MockUserRepository::new());
        let session_repo = Box::new(MockSessionRepository::new());
        let service = AuthService::new(user_repo, session_repo);

        let request1 = RegisterRequest {
            username: "user1".to_string(),
            email: "test@example.com".to_string(),
            password: "password1".to_string(),
        };

        let request2 = RegisterRequest {
            username: "user2".to_string(),
            email: "test@example.com".to_string(),
            password: "password2".to_string(),
        };

        service.register(request1).await.unwrap();
        let result = service.register(request2).await;

        assert!(matches!(result, Err(AuthError::UserAlreadyExists)));
    }

    #[tokio::test]
    async fn test_login_success() {
        let user_repo = Box::new(MockUserRepository::new());
        let session_repo = Box::new(MockSessionRepository::new());
        let service = AuthService::new(user_repo, session_repo);

        // Register first
        let register_request = RegisterRequest {
            username: "testuser".to_string(),
            email: "test@example.com".to_string(),
            password: "secure_password".to_string(),
        };

        service.register(register_request).await.unwrap();

        // Login
        let login_request = LoginRequest {
            email: "test@example.com".to_string(),
            password: "secure_password".to_string(),
        };

        let response = service.login(login_request).await.unwrap();

        assert_eq!(response.user.email, "test@example.com");
        assert!(!response.session_token.is_empty());
    }

    #[tokio::test]
    async fn test_login_invalid_email() {
        let user_repo = Box::new(MockUserRepository::new());
        let session_repo = Box::new(MockSessionRepository::new());
        let service = AuthService::new(user_repo, session_repo);

        let login_request = LoginRequest {
            email: "nonexistent@example.com".to_string(),
            password: "password".to_string(),
        };

        let result = service.login(login_request).await;

        assert!(matches!(result, Err(AuthError::InvalidCredentials)));
    }

    #[tokio::test]
    async fn test_logout_success() {
        let user_repo = Box::new(MockUserRepository::new());
        let session_repo = Box::new(MockSessionRepository::new());
        let service = AuthService::new(user_repo, session_repo);

        // Register
        let register_request = RegisterRequest {
            username: "testuser".to_string(),
            email: "test@example.com".to_string(),
            password: "secure_password".to_string(),
        };

        let response = service.register(register_request).await.unwrap();

        // Logout
        let result = service.logout(&response.session_token).await;
        assert!(result.is_ok());

        // Try to use the session again
        let result = service.current_user(&response.session_token).await;
        assert!(matches!(result, Err(AuthError::SessionNotFound)));
    }

    #[tokio::test]
    async fn test_current_user_success() {
        let user_repo = Box::new(MockUserRepository::new());
        let session_repo = Box::new(MockSessionRepository::new());
        let service = AuthService::new(user_repo, session_repo);

        // Register
        let register_request = RegisterRequest {
            username: "testuser".to_string(),
            email: "test@example.com".to_string(),
            password: "secure_password".to_string(),
        };

        let response = service.register(register_request).await.unwrap();

        // Get current user
        let user = service.current_user(&response.session_token).await.unwrap();

        assert_eq!(user.username, "testuser");
        assert_eq!(user.email, "test@example.com");
    }

    #[tokio::test]
    async fn test_current_user_invalid_token() {
        let user_repo = Box::new(MockUserRepository::new());
        let session_repo = Box::new(MockSessionRepository::new());
        let service = AuthService::new(user_repo, session_repo);

        let result = service.current_user("invalid_token").await;

        assert!(matches!(result, Err(AuthError::SessionNotFound)));
    }
    // ── Register edge cases ──

    #[tokio::test]
    async fn test_register_empty_username() {
        let user_repo = Box::new(MockUserRepository::new());
        let session_repo = Box::new(MockSessionRepository::new());
        let service = AuthService::new(user_repo, session_repo);

        let request = RegisterRequest {
            username: String::new(),
            email: "test@example.com".to_string(),
            password: "secure_password".to_string(),
        };
        let result = service.register(request).await;
        assert!(matches!(result, Err(AuthError::InvalidCredentials)));
    }

    #[tokio::test]
    async fn test_register_empty_email() {
        let user_repo = Box::new(MockUserRepository::new());
        let session_repo = Box::new(MockSessionRepository::new());
        let service = AuthService::new(user_repo, session_repo);

        let request = RegisterRequest {
            username: "testuser".to_string(),
            email: String::new(),
            password: "secure_password".to_string(),
        };
        let result = service.register(request).await;
        assert!(matches!(result, Err(AuthError::InvalidCredentials)));
    }

    #[tokio::test]
    async fn test_register_empty_password() {
        let user_repo = Box::new(MockUserRepository::new());
        let session_repo = Box::new(MockSessionRepository::new());
        let service = AuthService::new(user_repo, session_repo);

        let request = RegisterRequest {
            username: "testuser".to_string(),
            email: "test@example.com".to_string(),
            password: String::new(),
        };
        let result = service.register(request).await;
        assert!(matches!(result, Err(AuthError::InvalidCredentials)));
    }

    #[tokio::test]
    async fn test_register_duplicate_username() {
        let user_repo = Box::new(MockUserRepository::new());
        let session_repo = Box::new(MockSessionRepository::new());
        let service = AuthService::new(user_repo, session_repo);

        let request1 = RegisterRequest {
            username: "sameuser".to_string(),
            email: "user1@example.com".to_string(),
            password: "password1".to_string(),
        };
        let request2 = RegisterRequest {
            username: "sameuser".to_string(),
            email: "user2@example.com".to_string(),
            password: "password2".to_string(),
        };
        service.register(request1).await.unwrap();
        let result = service.register(request2).await;
        assert!(matches!(result, Err(AuthError::UserAlreadyExists)));
    }

    // ── Login edge cases ──

    #[tokio::test]
    async fn test_login_wrong_password() {
        let user_repo = Box::new(MockUserRepository::new());
        let session_repo = Box::new(MockSessionRepository::new());
        let service = AuthService::new(user_repo, session_repo);

        let reg_request = RegisterRequest {
            username: "testuser".to_string(),
            email: "test@example.com".to_string(),
            password: "correct_password".to_string(),
        };
        service.register(reg_request).await.unwrap();

        let login_request = LoginRequest {
            email: "test@example.com".to_string(),
            password: "wrong_password".to_string(),
        };
        let result = service.login(login_request).await;
        assert!(matches!(result, Err(AuthError::InvalidCredentials)));
    }

    // ── Current user edge cases ──

    #[tokio::test]
    async fn test_current_user_expired_session() {
        let repo = MockSessionRepository::new();
        let sessions = repo.sessions.clone();
        let session_repo = Box::new(repo);
        let user_repo = Box::new(MockUserRepository::new());
        let service = AuthService::new(user_repo, session_repo);

        // Register a user to get a valid user_id
        let reg_request = RegisterRequest {
            username: "testuser".to_string(),
            email: "test@example.com".to_string(),
            password: "password".to_string(),
        };
        let response = service.register(reg_request).await.unwrap();

        // Build an expired session from scratch with the registered user's id
        let expired = SessionInfo {
            id: Uuid::new_v4(),
            user_id: response.user.id,
            session_token: "expired_token".to_string(),
            csrf_token: "csrf".to_string(),
            created_at: Utc::now() - chrono::Duration::hours(2),
            expires_at: Utc::now() - chrono::Duration::hours(1),
        };
        sessions.lock().await.insert(
            expired.session_token.clone(),
            expired.clone(),
        );

        let result = service.current_user("expired_token").await;
        assert!(matches!(result, Err(AuthError::SessionNotFound)));
    }
    #[tokio::test]
    async fn test_current_user_deleted_user() {
        let user_repo_raw = MockUserRepository::new();
        let users = user_repo_raw.users.clone();
        let hashes = user_repo_raw.password_hashes.clone();
        let user_repo = Box::new(user_repo_raw);
        let session_repo = Box::new(MockSessionRepository::new());
        let service = AuthService::new(user_repo, session_repo);

        let reg_request = RegisterRequest {
            username: "testuser".to_string(),
            email: "test@example.com".to_string(),
            password: "password".to_string(),
        };
        let response = service.register(reg_request).await.unwrap();

        // Remove user from mock
        users.lock().await.clear();
        hashes.lock().await.clear();

        let result = service.current_user(&response.session_token).await;
        assert!(matches!(result, Err(AuthError::UserNotFound)));
    }

    // ── Rotate session ──

    #[tokio::test]
    async fn test_rotate_session_success() {
        let user_repo = Box::new(MockUserRepository::new());
        let session_repo = Box::new(MockSessionRepository::new());
        let service = AuthService::new(user_repo, session_repo);

        let reg_request = RegisterRequest {
            username: "testuser".to_string(),
            email: "test@example.com".to_string(),
            password: "password".to_string(),
        };
        let response = service.register(reg_request).await.unwrap();
        let old_token = response.session_token.clone();

        let rotated = service.rotate_session(&old_token).await.unwrap();
        assert_ne!(rotated.session_token, old_token);
        assert!(!rotated.csrf_token.is_empty());
        assert_eq!(rotated.user.email, "test@example.com");
    }

    #[tokio::test]
    async fn test_rotate_session_invalid_token() {
        let user_repo = Box::new(MockUserRepository::new());
        let session_repo = Box::new(MockSessionRepository::new());
        let service = AuthService::new(user_repo, session_repo);

        let result = service.rotate_session("invalid_token").await;
        assert!(matches!(result, Err(AuthError::SessionNotFound)));
    }

    #[tokio::test]
    async fn test_rotate_session_expired() {
        let repo = MockSessionRepository::new();
        let sessions = repo.sessions.clone();
        let session_repo = Box::new(repo);
        let user_repo = Box::new(MockUserRepository::new());
        let service = AuthService::new(user_repo, session_repo);

        // Register a user
        let reg_request = RegisterRequest {
            username: "testuser".to_string(),
            email: "test@example.com".to_string(),
            password: "password".to_string(),
        };
        let response = service.register(reg_request).await.unwrap();

        // Build an expired session from scratch
        let expired = SessionInfo {
            id: Uuid::new_v4(),
            user_id: response.user.id,
            session_token: "expired_rotate_token".to_string(),
            csrf_token: "csrf".to_string(),
            created_at: Utc::now() - chrono::Duration::hours(2),
            expires_at: Utc::now() - chrono::Duration::hours(1),
        };
        sessions.lock().await.insert(
            expired.session_token.clone(),
            expired.clone(),
        );

        let result = service.rotate_session("expired_rotate_token").await;
        assert!(matches!(result, Err(AuthError::SessionNotFound)));
    }

    #[tokio::test]
    async fn test_rotate_session_user_deleted() {
        let user_repo_raw = MockUserRepository::new();
        let users = user_repo_raw.users.clone();
        let hashes = user_repo_raw.password_hashes.clone();
        let user_repo = Box::new(user_repo_raw);
        let session_repo = Box::new(MockSessionRepository::new());
        let service = AuthService::new(user_repo, session_repo);

        let reg_request = RegisterRequest {
            username: "testuser".to_string(),
            email: "test@example.com".to_string(),
            password: "password".to_string(),
        };
        let response = service.register(reg_request).await.unwrap();

        // Remove user from mock
        users.lock().await.clear();
        hashes.lock().await.clear();

        let result = service.rotate_session(&response.session_token).await;
        assert!(matches!(result, Err(AuthError::UserNotFound)));
    }

    // ── Logout edge cases ──

    #[tokio::test]
    async fn test_logout_invalid_token() {
        let user_repo = Box::new(MockUserRepository::new());
        let session_repo = Box::new(MockSessionRepository::new());
        let service = AuthService::new(user_repo, session_repo);

        let result = service.logout("invalid_token").await;
        assert!(matches!(result, Err(AuthError::SessionNotFound)));
    }

    // ── Session repository edge cases ──

    #[tokio::test]
    async fn test_session_repository_delete_all_for_user() {
        let repo = MockSessionRepository::new();
        repo.sessions.lock().await.insert(
            "token1".to_string(),
            SessionInfo {
                id: Uuid::new_v4(),
                user_id: Uuid::new_v4(),
                session_token: "token1".to_string(),
                csrf_token: "csrf1".to_string(),
                created_at: Utc::now(),
                expires_at: Utc::now() + chrono::Duration::days(30),
            },
        );

        let result = repo.delete_all_for_user(Uuid::new_v4()).await;
        assert!(result.is_ok());
    }

    #[tokio::test]
    async fn test_session_repository_delete_expired() {
        let repo = MockSessionRepository::new();
        let sessions = repo.sessions.clone();

        sessions.lock().await.insert(
            "expired_token".to_string(),
            SessionInfo {
                id: Uuid::new_v4(),
                user_id: Uuid::new_v4(),
                session_token: "expired_token".to_string(),
                csrf_token: "csrf".to_string(),
                created_at: Utc::now() - chrono::Duration::days(60),
                expires_at: Utc::now() - chrono::Duration::days(30),
            },
        );
        sessions.lock().await.insert(
            "active_token".to_string(),
            SessionInfo {
                id: Uuid::new_v4(),
                user_id: Uuid::new_v4(),
                session_token: "active_token".to_string(),
                csrf_token: "csrf".to_string(),
                created_at: Utc::now(),
                expires_at: Utc::now() + chrono::Duration::days(30),
            },
        );

        let deleted = repo.delete_expired().await.unwrap();
        assert_eq!(deleted, 1);
    }
}
