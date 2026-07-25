//! Add a required repository owner with deterministic legacy backfill.
//!
//! SQLite has no SeaQuery representation for `PRAGMA foreign_keys`; the rebuild
//! scopes this sole raw backend control statement around SeaQuery DDL/DML and
//! restores enforcement after either result.

use sea_orm::{ConnectionTrait, DatabaseBackend};
use sea_orm_migration::prelude::*;
use sea_query::{Alias, Expr, ExprTrait, Query};

#[derive(DeriveMigrationName)]
pub struct Migration;

#[async_trait::async_trait]
impl MigrationTrait for Migration {
    async fn up(&self, manager: &SchemaManager) -> Result<(), DbErr> {
        manager
            .alter_table(
                Table::alter()
                    .table(Repositories::Table)
                    .add_column(ColumnDef::new(Repositories::OwnerId).string_len(36).null())
                    .to_owned(),
            )
            .await?;

        let conn = manager.get_connection();

        let select = Query::select()
            .column(Alias::new("id"))
            .column(Alias::new("lore_remote_name"))
            .from(Alias::new("repositories"))
            .and_where(Expr::col(Alias::new("owner_id")).is_null())
            .to_owned();

        let rows = conn.query_all(&select).await?;

        for row in &rows {
            let id: String = row.try_get("", "id")?;
            let remote_name: String = row.try_get("", "lore_remote_name")?;

            let Some((username, repository_name)) = remote_name.split_once('/') else {
                return Err(DbErr::Migration(format!(
                    "Cannot backfill owner_id for repository {id}: lore_remote_name '{remote_name}' is not username/reponame"
                )));
            };
            if username.is_empty()
                || repository_name.is_empty()
                || repository_name.contains('/')
                || username.starts_with("sl-")
            {
                return Err(DbErr::Migration(format!(
                    "Cannot backfill owner_id for repository {id}: malformed lore_remote_name '{remote_name}'"
                )));
            };

            let user_select = Query::select()
                .column(Alias::new("id"))
                .from(Alias::new("users"))
                .and_where(Expr::col(Alias::new("username")).equals(username.to_owned()))
                .to_owned();

            let user_rows = conn.query_all(&user_select).await?;

            let user_id: String = match user_rows.len() {
                0 => {
                    return Err(DbErr::Migration(format!(
                        "Cannot backfill owner_id for repository {id}: \
                         no user found with username '{username}' \
                         (extracted from lore_remote_name '{remote_name}')"
                    )));
                }
                1 => user_rows[0].try_get("", "id")?,
                _ => {
                    return Err(DbErr::Migration(format!(
                        "Cannot backfill owner_id for repository {id}: \
                         multiple users found with username '{username}' \
                         (extracted from lore_remote_name '{remote_name}')"
                    )));
                }
            };

            let update = Query::update()
                .table(Alias::new("repositories"))
                .value(Alias::new("owner_id"), user_id)
                .and_where(Expr::col(Alias::new("id")).equals(id))
                .to_owned();

            conn.execute(&update).await?;
        }

        match manager.get_database_backend() {
            DatabaseBackend::Sqlite => rebuild_sqlite_repositories(manager).await,
            DatabaseBackend::Postgres | DatabaseBackend::MySql => {
                manager
                    .alter_table(
                        Table::alter()
                            .table(Repositories::Table)
                            .modify_column(
                                ColumnDef::new(Repositories::OwnerId)
                                    .string_len(36)
                                    .not_null(),
                            )
                            .to_owned(),
                    )
                    .await
            }
            _ => Err(DbErr::Migration("unsupported database backend".to_owned())),
        }
    }

    async fn down(&self, manager: &SchemaManager) -> Result<(), DbErr> {
        manager
            .alter_table(
                Table::alter()
                    .table(Repositories::Table)
                    .drop_column(Repositories::OwnerId)
                    .to_owned(),
            )
            .await
    }
}

async fn rebuild_sqlite_repositories(manager: &SchemaManager<'_>) -> Result<(), DbErr> {
    let conn = manager.get_connection();
    conn.execute_unprepared("PRAGMA foreign_keys = OFF").await?;

    let result = async {
        manager
            .create_table(repository_table(Repositories::Replacement).to_owned())
            .await?;

        let source = Query::select()
            .columns([
                Repositories::Id,
                Repositories::ProjectId,
                Repositories::StorageId,
                Repositories::OwnerId,
                Repositories::Slug,
                Repositories::Visibility,
                Repositories::LoreRepositoryId,
                Repositories::LoreRemoteName,
                Repositories::ProvisioningState,
                Repositories::CreatedAt,
            ])
            .from(Repositories::Table)
            .to_owned();
        let copy = Query::insert()
            .into_table(Repositories::Replacement)
            .columns([
                Repositories::Id,
                Repositories::ProjectId,
                Repositories::StorageId,
                Repositories::OwnerId,
                Repositories::Slug,
                Repositories::Visibility,
                Repositories::LoreRepositoryId,
                Repositories::LoreRemoteName,
                Repositories::ProvisioningState,
                Repositories::CreatedAt,
            ])
            .select_from(source)
            .map_err(|error| DbErr::Migration(error.to_string()))?
            .to_owned();
        conn.execute(&copy).await?;

        manager
            .drop_table(Table::drop().table(Repositories::Table).to_owned())
            .await?;
        manager
            .rename_table(
                Table::rename()
                    .table(Repositories::Replacement, Repositories::Table)
                    .to_owned(),
            )
            .await?;
        create_repository_indexes(manager).await
    }
    .await;

    let foreign_keys = conn.execute_unprepared("PRAGMA foreign_keys = ON").await;
    result.and(foreign_keys.map(|_| ()))
}

fn repository_table(table: Repositories) -> TableCreateStatement {
    Table::create()
        .table(table)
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
            ColumnDef::new(Repositories::OwnerId)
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
        .col(ColumnDef::new(Repositories::LoreRepositoryId).text().null())
        .col(
            ColumnDef::new(Repositories::LoreRemoteName)
                .text()
                .not_null(),
        )
        .col(
            ColumnDef::new(Repositories::ProvisioningState)
                .text()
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
                .from(table, Repositories::ProjectId)
                .to(Projects::Table, Projects::Id)
                .on_delete(ForeignKeyAction::Cascade),
        )
        .to_owned()
}

async fn create_repository_indexes(manager: &SchemaManager<'_>) -> Result<(), DbErr> {
    for index in [
        Index::create()
            .name("idx_repositories_project_slug")
            .table(Repositories::Table)
            .col(Repositories::ProjectId)
            .col(Repositories::Slug)
            .unique()
            .to_owned(),
        Index::create()
            .name("idx_repositories_storage_id")
            .table(Repositories::Table)
            .col(Repositories::StorageId)
            .unique()
            .to_owned(),
        Index::create()
            .name("idx_repositories_lore_remote_name")
            .table(Repositories::Table)
            .col(Repositories::LoreRemoteName)
            .unique()
            .to_owned(),
    ] {
        manager.create_index(index).await?;
    }
    Ok(())
}

#[derive(Iden, Copy, Clone)]
enum Repositories {
    Table,
    Replacement,
    Id,
    ProjectId,
    StorageId,
    OwnerId,
    Slug,
    Visibility,
    LoreRepositoryId,
    LoreRemoteName,
    ProvisioningState,
    CreatedAt,
}

#[derive(Iden)]
enum Projects {
    Table,
    Id,
}
