//! Create repository_collaborators table.
//!
//! Ties a user with a CollaboratorRole (Read, Write, Admin) to a repository.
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
                    .table(RepositoryCollaborators::Table)
                    .if_not_exists()
                    .col(
                        ColumnDef::new(RepositoryCollaborators::Id)
                            .string_len(36)
                            .not_null()
                            .primary_key(),
                    )
                    .col(
                        ColumnDef::new(RepositoryCollaborators::RepositoryId)
                            .string_len(36)
                            .not_null(),
                    )
                    .col(
                        ColumnDef::new(RepositoryCollaborators::UserId)
                            .string_len(36)
                            .not_null(),
                    )
                    .col(
                        ColumnDef::new(RepositoryCollaborators::Role)
                            .string_len(32)
                            .not_null(),
                    )
                    .col(
                        ColumnDef::new(RepositoryCollaborators::CreatedAt)
                            .timestamp()
                            .not_null(),
                    )
                    .foreign_key(
                        ForeignKey::create()
                            .name("fk_collaborators_repository_id")
                            .from(
                                RepositoryCollaborators::Table,
                                RepositoryCollaborators::RepositoryId,
                            )
                            .to(Repositories::Table, Repositories::Id)
                            .on_delete(ForeignKeyAction::Cascade),
                    )
                    .foreign_key(
                        ForeignKey::create()
                            .name("fk_collaborators_user_id")
                            .from(
                                RepositoryCollaborators::Table,
                                RepositoryCollaborators::UserId,
                            )
                            .to(Users::Table, Users::Id)
                            .on_delete(ForeignKeyAction::Cascade),
                    )
                    .to_owned(),
            )
            .await?;

        manager
            .create_index(
                Index::create()
                    .name("idx_collaborators_repository_user")
                    .table(RepositoryCollaborators::Table)
                    .col(RepositoryCollaborators::RepositoryId)
                    .col(RepositoryCollaborators::UserId)
                    .unique()
                    .to_owned(),
            )
            .await
    }

    async fn down(&self, manager: &SchemaManager) -> Result<(), DbErr> {
        manager
            .drop_table(
                Table::drop()
                    .table(RepositoryCollaborators::Table)
                    .to_owned(),
            )
            .await
    }
}

#[derive(Iden)]
enum RepositoryCollaborators {
    Table,
    Id,
    RepositoryId,
    UserId,
    Role,
    CreatedAt,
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
