//! SourceLab database migrations.
//!
//! Use portable SeaQuery schema definitions. Raw SQL is acceptable only when
//! the operation cannot be represented safely and portably.

pub mod migrator;

pub use migrator::Migrator;

use sea_orm_migration::prelude::*;

/// Run all pending migrations against the given database connection.
pub async fn run_migrations(db: &sea_orm::DatabaseConnection) -> Result<(), sea_orm::DbErr> {
    Migrator::up(db, None).await
}

/// Rollback the last migration.
pub async fn rollback_last(db: &sea_orm::DatabaseConnection) -> Result<(), sea_orm::DbErr> {
    Migrator::down(db, Some(1)).await
}
