//! Create app_schema_version table.
//!
//! Tracks applied migrations for integrity verification.
//!
//! Note: We use `app_schema_version` instead of `schema_version` to avoid
//! conflicts with sea-orm-migration's internal tracking table.

use sea_orm_migration::prelude::*;

#[derive(DeriveMigrationName)]
pub struct Migration;

#[async_trait::async_trait]
impl MigrationTrait for Migration {
    async fn up(&self, manager: &SchemaManager) -> Result<(), DbErr> {
        manager
            .create_table(
                Table::create()
                    .table(AppSchemaVersion::Table)
                    .if_not_exists()
                    .col(
                        ColumnDef::new(AppSchemaVersion::Version)
                            .string_len(255)
                            .not_null()
                            .primary_key(),
                    )
                    .col(
                        ColumnDef::new(AppSchemaVersion::AppliedAt)
                            .timestamp()
                            .not_null(),
                    )
                    .col(
                        ColumnDef::new(AppSchemaVersion::Checksum)
                            .string_len(64)
                            .not_null(),
                    )
                    .to_owned(),
            )
            .await
    }

    async fn down(&self, manager: &SchemaManager) -> Result<(), DbErr> {
        manager
            .drop_table(Table::drop().table(AppSchemaVersion::Table).to_owned())
            .await
    }
}

#[derive(Iden)]
enum AppSchemaVersion {
    Table,
    Version,
    AppliedAt,
    Checksum,
}
