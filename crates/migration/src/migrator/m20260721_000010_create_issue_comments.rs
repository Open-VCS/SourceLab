//! Create issue_comments table.
//!
//! Uses portable SeaQuery syntax for SQLite, PostgreSQL, and MySQL.
//! FKs to issues and users tables. Indexed for listing by issue.

use sea_orm_migration::prelude::*;

#[derive(DeriveMigrationName)]
pub struct Migration;

#[async_trait::async_trait]
impl MigrationTrait for Migration {
    async fn up(&self, manager: &SchemaManager) -> Result<(), DbErr> {
        manager
            .create_table(
                Table::create()
                    .table(IssueComments::Table)
                    .if_not_exists()
                    .col(
                        ColumnDef::new(IssueComments::Id)
                            .string_len(36)
                            .not_null()
                            .primary_key(),
                    )
                    .col(
                        ColumnDef::new(IssueComments::IssueId)
                            .string_len(36)
                            .not_null(),
                    )
                    .col(
                        ColumnDef::new(IssueComments::AuthorId)
                            .string_len(36)
                            .not_null(),
                    )
                    .col(ColumnDef::new(IssueComments::Body).text().not_null())
                    .col(
                        ColumnDef::new(IssueComments::CreatedAt)
                            .timestamp()
                            .not_null(),
                    )
                    .foreign_key(
                        ForeignKey::create()
                            .name("fk_issue_comments_issue_id")
                            .from(IssueComments::Table, IssueComments::IssueId)
                            .to(Issues::Table, Issues::Id)
                            .on_delete(ForeignKeyAction::Cascade),
                    )
                    .foreign_key(
                        ForeignKey::create()
                            .name("fk_issue_comments_author_id")
                            .from(IssueComments::Table, IssueComments::AuthorId)
                            .to(Users::Table, Users::Id)
                            .on_delete(ForeignKeyAction::Restrict),
                    )
                    .to_owned(),
            )
            .await?;

        manager
            .create_index(
                Index::create()
                    .name("idx_issue_comments_issue_id")
                    .table(IssueComments::Table)
                    .col(IssueComments::IssueId)
                    .to_owned(),
            )
            .await?;

        manager
            .create_index(
                Index::create()
                    .name("idx_issue_comments_created_at")
                    .table(IssueComments::Table)
                    .col(IssueComments::CreatedAt)
                    .to_owned(),
            )
            .await
    }

    async fn down(&self, manager: &SchemaManager) -> Result<(), DbErr> {
        manager
            .drop_table(Table::drop().table(IssueComments::Table).to_owned())
            .await
    }
}

#[derive(Iden)]
enum IssueComments {
    Table,
    Id,
    IssueId,
    AuthorId,
    Body,
    CreatedAt,
}

#[derive(Iden)]
enum Issues {
    Table,
    Id,
}

#[derive(Iden)]
enum Users {
    Table,
    Id,
}
