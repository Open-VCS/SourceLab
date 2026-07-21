//! Add authentication columns to users and sessions tables.
//!
//! Adds password_hash to users and session_token, csrf_token to sessions.
//! Uses portable SeaQuery syntax for SQLite, PostgreSQL, and MySQL.

use sea_orm_migration::prelude::*;

#[derive(DeriveMigrationName)]
pub struct Migration;

#[async_trait::async_trait]
impl MigrationTrait for Migration {
    async fn up(&self, manager: &SchemaManager) -> Result<(), DbErr> {
        // Add password_hash to users table
        manager
            .alter_table(
                Table::alter()
                    .table(Users::Table)
                    .add_column(
                        ColumnDef::new(Users::PasswordHash)
                            .string_len(255)
                            .not_null()
                            .default(""),
                    )
                    .to_owned(),
            )
            .await?;

        // Add session_token and csrf_token to sessions table
        manager
            .alter_table(
                Table::alter()
                    .table(Sessions::Table)
                    .add_column(
                        ColumnDef::new(Sessions::SessionToken)
                            .string_len(255)
                            .not_null()
                            .default(""),
                    )
                    .to_owned(),
            )
            .await?;

        manager
            .alter_table(
                Table::alter()
                    .table(Sessions::Table)
                    .add_column(
                        ColumnDef::new(Sessions::CsrfToken)
                            .string_len(255)
                            .not_null()
                            .default(""),
                    )
                    .to_owned(),
            )
            .await?;

        // Add unique index on session_token
        manager
            .create_index(
                Index::create()
                    .name("idx_sessions_session_token")
                    .table(Sessions::Table)
                    .col(Sessions::SessionToken)
                    .unique()
                    .to_owned(),
            )
            .await
    }

    async fn down(&self, manager: &SchemaManager) -> Result<(), DbErr> {
        // Remove password_hash from users table
        manager
            .alter_table(
                Table::alter()
                    .table(Users::Table)
                    .drop_column(Users::PasswordHash)
                    .to_owned(),
            )
            .await?;

        // Remove session_token and csrf_token from sessions table
        manager
            .alter_table(
                Table::alter()
                    .table(Sessions::Table)
                    .drop_column(Sessions::SessionToken)
                    .to_owned(),
            )
            .await?;

        manager
            .alter_table(
                Table::alter()
                    .table(Sessions::Table)
                    .drop_column(Sessions::CsrfToken)
                    .to_owned(),
            )
            .await?;

        // Drop the unique index
        manager
            .drop_index(
                Index::drop()
                    .name("idx_sessions_session_token")
                    .table(Sessions::Table)
                    .to_owned(),
            )
            .await
    }
}

#[derive(Iden)]
enum Users {
    Table,
    PasswordHash,
}

#[derive(Iden)]
enum Sessions {
    Table,
    SessionToken,
    CsrfToken,
}
