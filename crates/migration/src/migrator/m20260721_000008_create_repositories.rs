//! Create repositories table.
//!
//! Uses portable SeaQuery syntax for SQLite, PostgreSQL, and MySQL.
//! FK to projects table. Unique constraint on (project_id, slug).
//! Unique constraint on storage_id.

use sea_orm_migration::prelude::*;

#[derive(DeriveMigrationName)]
pub struct Migration;

#[async_trait::async_trait]
impl MigrationTrait for Migration {
    async fn up(&self, manager: &SchemaManager) -> Result<(), DbErr> {
        manager
            .create_table(
                Table::create()
                    .table(Repositories::Table)
                    .if_not_exists()
                    .col(
                        ColumnDef::new(Repositories::Id)
                            .string_len(36)
                            .not_null()
                            .primary_key(),
                    )
                    .col(
                        ColumnDef::new(Repositories::ProjectId)
                            .string_len(36)
                            .not_null(),
                    )
                    .col(
                        ColumnDef::new(Repositories::StorageId)
                            .string_len(36)
                            .not_null(),
                    )
                    .col(
                        ColumnDef::new(Repositories::Slug)
                            .string_len(255)
                            .not_null(),
                    )
                    .col(
                        ColumnDef::new(Repositories::Visibility)
                            .string_len(32)
                            .not_null(),
                    )
                    .col(
                        ColumnDef::new(Repositories::CreatedAt)
                            .timestamp()
                            .not_null(),
                    )
                    .foreign_key(
                        ForeignKey::create()
                            .name("fk_repositories_project_id")
                            .from(Repositories::Table, Repositories::ProjectId)
                            .to(Projects::Table, Projects::Id)
                            .on_delete(ForeignKeyAction::Cascade),
                    )
                    .to_owned(),
            )
            .await?;

        manager
            .create_index(
                Index::create()
                    .name("idx_repositories_project_slug")
                    .table(Repositories::Table)
                    .col(Repositories::ProjectId)
                    .col(Repositories::Slug)
                    .unique()
                    .to_owned(),
            )
            .await?;

        manager
            .create_index(
                Index::create()
                    .name("idx_repositories_storage_id")
                    .table(Repositories::Table)
                    .col(Repositories::StorageId)
                    .unique()
                    .to_owned(),
            )
            .await
    }

    async fn down(&self, manager: &SchemaManager) -> Result<(), DbErr> {
        manager
            .drop_table(Table::drop().table(Repositories::Table).to_owned())
            .await
    }
}

#[derive(Iden)]
enum Repositories {
    Table,
    Id,
    ProjectId,
    StorageId,
    Slug,
    Visibility,
    CreatedAt,
}

#[derive(Iden)]
enum Projects {
    Table,
    Id,
}
