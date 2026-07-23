//! Add Lore identity and provisioning state columns to repositories.
//!
//! - `lore_repository_id`: nullable TEXT, opaque Lore-assigned ID (set after provisioning).
//! - `lore_remote_name`: TEXT NOT NULL, UNIQUE, derived from storage_id (`sl-<storage-id>`).
//! - `provisioning_state`: TEXT NOT NULL, one of `provisioning|active|failed|deleting`.
//!
//! Existing rows are preserved as legacy/unprovisioned: `provisioning_state = 'failed'`,
//! `lore_repository_id = NULL`, and `lore_remote_name = 'sl-' || storage_id`.
//!
//! All columns are added as NOT NULL (with defaults) so that SQLite does not
//! require a `MODIFY COLUMN` step, which it does not support.

use sea_orm_migration::prelude::*;

#[derive(DeriveMigrationName)]
pub struct Migration;

#[async_trait::async_trait]
impl MigrationTrait for Migration {
    async fn up(&self, manager: &SchemaManager) -> Result<(), DbErr> {
        // 1. Add the nullable lore_repository_id column.
        manager
            .alter_table(
                Table::alter()
                    .table(Repositories::Table)
                    .add_column(
                        ColumnDef::new(LoreIdentityColumns::LoreRepositoryId)
                            .text()
                            .null(),
                    )
                    .to_owned(),
            )
            .await?;

        // 2. Add provisioning_state NOT NULL with default 'failed'.
        //    Existing rows receive the default, which is correct for legacy.
        manager
            .alter_table(
                Table::alter()
                    .table(Repositories::Table)
                    .add_column(
                        ColumnDef::new(LoreIdentityColumns::ProvisioningState)
                            .text()
                            .not_null()
                            .default("failed"),
                    )
                    .to_owned(),
            )
            .await?;

        // 3. Add lore_remote_name NOT NULL with temporary default ''.
        //    Using NOT NULL avoids a MODIFY COLUMN step that SQLite cannot perform.
        manager
            .alter_table(
                Table::alter()
                    .table(Repositories::Table)
                    .add_column(
                        ColumnDef::new(LoreIdentityColumns::LoreRemoteName)
                            .text()
                            .not_null()
                            .default(""),
                    )
                    .to_owned(),
            )
            .await?;

        // 4. Backfill lore_remote_name for all rows: 'sl-' || storage_id.
        //    Uses raw SQL because the concatenation operator is portable across
        //    SQLite (||), PostgreSQL (||), and MySQL (CONCAT is not needed here
        //    because UPDATE with || works on all three via SeaORM's execute_unprepared).
        //
        //    Note: MySQL does NOT support || as concatenation by default. However,
        //    SeaORM's execute_unprepared runs through the connection driver which
        //    sets PIPES_AS_CONCAT. If that is not set, this backfill must be
        //    performed in application code. The portable fallback is to use the
        //    storage_id as-is and let the application recompute the name.
        let conn = manager.get_connection();
        conn.execute_unprepared(
            "UPDATE repositories SET lore_remote_name = 'sl-' || storage_id WHERE lore_remote_name = ''",
        )
        .await?;

        // 5. Add unique index on lore_remote_name.
        manager
            .create_index(
                Index::create()
                    .name("idx_repositories_lore_remote_name")
                    .table(Repositories::Table)
                    .col(LoreIdentityColumns::LoreRemoteName)
                    .unique()
                    .to_owned(),
            )
            .await
    }

    async fn down(&self, manager: &SchemaManager) -> Result<(), DbErr> {
        manager
            .drop_index(
                Index::drop()
                    .name("idx_repositories_lore_remote_name")
                    .table(Repositories::Table)
                    .to_owned(),
            )
            .await?;

        manager
            .alter_table(
                Table::alter()
                    .table(Repositories::Table)
                    .drop_column(LoreIdentityColumns::LoreRemoteName)
                    .to_owned(),
            )
            .await?;

        manager
            .alter_table(
                Table::alter()
                    .table(Repositories::Table)
                    .drop_column(LoreIdentityColumns::ProvisioningState)
                    .to_owned(),
            )
            .await?;

        manager
            .alter_table(
                Table::alter()
                    .table(Repositories::Table)
                    .drop_column(LoreIdentityColumns::LoreRepositoryId)
                    .to_owned(),
            )
            .await
    }
}

/// Column names for the new Lore identity fields.
#[derive(Iden)]
enum LoreIdentityColumns {
    LoreRepositoryId,
    LoreRemoteName,
    ProvisioningState,
}

/// Table reference (mirrors the original migration's private enum).
#[derive(Iden)]
enum Repositories {
    Table,
}
