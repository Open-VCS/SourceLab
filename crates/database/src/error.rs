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

impl From<DbError> for sourcelab_primitives::DomainError {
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

#[cfg(test)]
mod tests {
    use super::*;
    use sourcelab_primitives::DomainError;

    #[test]
    fn test_display_connection() {
        let err = DbError::Connection("conn failed".to_string());
        assert_eq!(err.to_string(), "connection error: conn failed");
    }

    #[test]
    fn test_display_migration() {
        let err = DbError::Migration("bad migration".to_string());
        assert_eq!(err.to_string(), "migration error: bad migration");
    }

    #[test]
    fn test_display_query() {
        let err = DbError::Query("bad query".to_string());
        assert_eq!(err.to_string(), "query error: bad query");
    }

    #[test]
    fn test_display_not_found() {
        let err = DbError::NotFound("user".to_string());
        assert_eq!(err.to_string(), "not found: user");
    }

    #[test]
    fn test_display_conflict() {
        let err = DbError::Conflict("duplicate".to_string());
        assert_eq!(err.to_string(), "conflict: duplicate");
    }

    #[test]
    fn test_display_internal() {
        let err = DbError::Internal("internal".to_string());
        assert_eq!(err.to_string(), "internal error: internal");
    }

    #[test]
    fn test_from_seaorm_dberr() {
        let sea_err = sea_orm::DbErr::Exec(sea_orm::RuntimeErr::Internal("err".to_string()));
        let db_err: DbError = sea_err.into();
        assert!(matches!(db_err, DbError::Query(_)));
        assert!(db_err.to_string().contains("err"));
    }

    #[test]
    fn test_to_domain_not_found() {
        let db_err = DbError::NotFound("user".to_string());
        let domain: DomainError = db_err.into();
        assert!(matches!(domain, DomainError::NotFound(_)));
        assert_eq!(domain.to_string(), "not found: user");
    }

    #[test]
    fn test_to_domain_connection() {
        let db_err = DbError::Connection("timeout".to_string());
        let domain: DomainError = db_err.into();
        assert!(matches!(domain, DomainError::DependencyUnavailable(_)));
        assert!(domain.to_string().contains("timeout"));
    }

    #[test]
    fn test_to_domain_migration() {
        let db_err = DbError::Migration("fail".to_string());
        let domain: DomainError = db_err.into();
        assert!(matches!(domain, DomainError::Internal(_)));
        assert!(domain.to_string().contains("migration"));
    }

    #[test]
    fn test_to_domain_query() {
        let db_err = DbError::Query("bad".to_string());
        let domain: DomainError = db_err.into();
        assert!(matches!(domain, DomainError::Internal(_)));
    }

    #[test]
    fn test_to_domain_conflict() {
        let db_err = DbError::Conflict("dup".to_string());
        let domain: DomainError = db_err.into();
        assert!(matches!(domain, DomainError::InvalidOperation(_)));
    }

    #[test]
    fn test_to_domain_internal() {
        let db_err = DbError::Internal("oops".to_string());
        let domain: DomainError = db_err.into();
        assert!(matches!(domain, DomainError::Internal(_)));
        assert_eq!(domain.to_string(), "internal error: oops");
    }
}
