//! Create projects table.
//!
//! Uses portable SeaQuery syntax for SQLite, PostgreSQL, and MySQL.
//! FK to organisations table. Unique constraint on (organisation_id, slug).

use sea_orm_migration::prelude::*;

#[derive(DeriveMigrationName)]
pub struct Migration;

#[async_trait::async_trait]
impl MigrationTrait for Migration {
    async fn up(&self, manager: &SchemaManager) -> Result<(), DbErr> {
        manager
            .create_table(
                Table::create()
                    .table(Projects::Table)
                    .if_not_exists()
                    .col(
                        ColumnDef::new(Projects::Id)
                            .string_len(36)
                            .not_null()
                            .primary_key(),
                    )
                    .col(
                        ColumnDef::new(Projects::OrganisationId)
                            .string_len(36)
                            .not_null(),
                    )
                    .col(ColumnDef::new(Projects::Slug).string_len(255).not_null())
                    .col(ColumnDef::new(Projects::Name).string_len(255).not_null())
                    .col(ColumnDef::new(Projects::CreatedAt).timestamp().not_null())
                    .foreign_key(
                        ForeignKey::create()
                            .name("fk_projects_organisation_id")
                            .from(Projects::Table, Projects::OrganisationId)
                            .to(Organisations::Table, Organisations::Id)
                            .on_delete(ForeignKeyAction::Cascade),
                    )
                    .to_owned(),
            )
            .await?;

        manager
            .create_index(
                Index::create()
                    .name("idx_projects_organisation_slug")
                    .table(Projects::Table)
                    .col(Projects::OrganisationId)
                    .col(Projects::Slug)
                    .unique()
                    .to_owned(),
            )
            .await
    }

    async fn down(&self, manager: &SchemaManager) -> Result<(), DbErr> {
        manager
            .drop_table(Table::drop().table(Projects::Table).to_owned())
            .await
    }
}

#[derive(Iden)]
enum Projects {
    Table,
    Id,
    OrganisationId,
    Slug,
    Name,
    CreatedAt,
}

#[derive(Iden)]
enum Organisations {
    Table,
    Id,
}
