//! Database error types.

/// Result type alias for database operations.
pub type Result<T> = std::result::Result<T, DbError>;

/// Errors that can occur in database operations.
#[derive(Debug, thiserror::Error)]
pub enum DbError {
    /// Database connection error.
    #[error("connection error: {0}")]
    Connection(String),

    /// Migration error.
    #[error("migration error: {0}")]
    Migration(String),

    /// Query error.
    #[error("query error: {0}")]
    Query(String),

    /// Entity not found.
    #[error("not found: {0}")]
    NotFound(String),

    /// State conflict: the entity's current state does not match the expected state.
    #[error("conflict: {0}")]
    Conflict(String),

    /// Internal error.
    #[error("internal error: {0}")]
    Internal(String),
}

impl From<sea_orm::DbErr> for DbError {
    fn from(err: sea_orm::DbErr) -> Self {
        Self::Query(err.to_string())
    }
}

impl From<DbError> for sourcelab_domain::DomainError {
    fn from(err: DbError) -> Self {
        match err {
            DbError::NotFound(msg) => Self::NotFound(msg),
            DbError::Connection(msg) => Self::DependencyUnavailable(format!("database: {msg}")),
            DbError::Migration(msg) => Self::Internal(format!("migration: {msg}")),
            DbError::Query(msg) => Self::Internal(format!("query: {msg}")),
            DbError::Conflict(msg) => Self::InvalidOperation(msg),
            DbError::Internal(msg) => Self::Internal(msg),
        }
    }
}
