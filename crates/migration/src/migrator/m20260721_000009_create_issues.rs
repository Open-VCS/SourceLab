//! Create issues table.
//!
//! Uses portable SeaQuery syntax for SQLite, PostgreSQL, and MySQL.
//! FKs to repositories and users tables. Indexed for listing by repository.

use sea_orm_migration::prelude::*;

#[derive(DeriveMigrationName)]
pub struct Migration;

#[async_trait::async_trait]
impl MigrationTrait for Migration {
    async fn up(&self, manager: &SchemaManager) -> Result<(), DbErr> {
        manager
            .create_table(
                Table::create()
                    .table(Issues::Table)
                    .if_not_exists()
                    .col(
                        ColumnDef::new(Issues::Id)
                            .string_len(36)
                            .not_null()
                            .primary_key(),
                    )
                    .col(
                        ColumnDef::new(Issues::RepositoryId)
                            .string_len(36)
                            .not_null(),
                    )
                    .col(ColumnDef::new(Issues::AuthorId).string_len(36).not_null())
                    .col(ColumnDef::new(Issues::Title).string_len(1024).not_null())
                    .col(ColumnDef::new(Issues::Body).text().not_null())
                    .col(ColumnDef::new(Issues::State).string_len(32).not_null())
                    .col(ColumnDef::new(Issues::CreatedAt).timestamp().not_null())
                    .col(ColumnDef::new(Issues::ClosedAt).timestamp().null())
                    .foreign_key(
                        ForeignKey::create()
                            .name("fk_issues_repository_id")
                            .from(Issues::Table, Issues::RepositoryId)
                            .to(Repositories::Table, Repositories::Id)
                            .on_delete(ForeignKeyAction::Cascade),
                    )
                    .foreign_key(
                        ForeignKey::create()
                            .name("fk_issues_author_id")
                            .from(Issues::Table, Issues::AuthorId)
                            .to(Users::Table, Users::Id)
                            .on_delete(ForeignKeyAction::Restrict),
                    )
                    .to_owned(),
            )
            .await?;

        manager
            .create_index(
                Index::create()
                    .name("idx_issues_repository_state")
                    .table(Issues::Table)
                    .col(Issues::RepositoryId)
                    .col(Issues::State)
                    .to_owned(),
            )
            .await?;

        manager
            .create_index(
                Index::create()
                    .name("idx_issues_created_at")
                    .table(Issues::Table)
                    .col(Issues::CreatedAt)
                    .to_owned(),
            )
            .await
    }

    async fn down(&self, manager: &SchemaManager) -> Result<(), DbErr> {
        manager
            .drop_table(Table::drop().table(Issues::Table).to_owned())
            .await
    }
}

#[derive(Iden)]
enum Issues {
    Table,
    Id,
    RepositoryId,
    AuthorId,
    Title,
    Body,
    State,
    CreatedAt,
    ClosedAt,
}

#[derive(Iden)]
enum Repositories {
    Table,
    Id,
}

#[derive(Iden)]
enum Users {
    Table,
    Id,
}
