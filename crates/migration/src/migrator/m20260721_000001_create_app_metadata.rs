//! Create app_metadata table.
//!
//! Uses portable SeaQuery syntax for SQLite, PostgreSQL, and MySQL.

use sea_orm_migration::prelude::*;

#[derive(DeriveMigrationName)]
pub struct Migration;

#[async_trait::async_trait]
impl MigrationTrait for Migration {
    async fn up(&self, manager: &SchemaManager) -> Result<(), DbErr> {
        manager
            .create_table(
                Table::create()
                    .table(AppMetadata::Table)
                    .if_not_exists()
                    .col(
                        ColumnDef::new(AppMetadata::Key)
                            .string_len(255)
                            .not_null()
                            .primary_key(),
                    )
                    .col(
                        ColumnDef::new(AppMetadata::Value)
                            .text()
                            .not_null(),
                    )
                    .col(
                        ColumnDef::new(AppMetadata::UpdatedAt)
                            .timestamp()
                            .not_null(),
                    )
                    .to_owned(),
            )
            .await
    }

    async fn down(&self, manager: &SchemaManager) -> Result<(), DbErr> {
        manager
            .drop_table(Table::drop().table(AppMetadata::Table).to_owned())
            .await
    }
}

#[derive(Iden)]
enum AppMetadata {
    Table,
    Key,
    Value,
    UpdatedAt,
}
