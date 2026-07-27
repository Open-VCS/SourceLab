//! Create persistent, revocable Lore access tokens.

use sea_orm_migration::prelude::*;

#[derive(DeriveMigrationName)]
pub struct Migration;

#[async_trait::async_trait]
impl MigrationTrait for Migration {
    async fn up(&self, manager: &SchemaManager) -> Result<(), DbErr> {
        manager
            .create_table(
                Table::create()
                    .table(LoreTokens::Table)
                    .if_not_exists()
                    .col(
                        ColumnDef::new(LoreTokens::Id)
                            .string_len(36)
                            .not_null()
                            .primary_key(),
                    )
                    .col(ColumnDef::new(LoreTokens::UserId).string_len(36).not_null())
                    .col(ColumnDef::new(LoreTokens::Name).string_len(255).not_null())
                    .col(ColumnDef::new(LoreTokens::Jti).string_len(36).not_null())
                    .col(ColumnDef::new(LoreTokens::Scopes).string_len(32).not_null())
                    .col(ColumnDef::new(LoreTokens::CreatedAt).timestamp().not_null())
                    .col(ColumnDef::new(LoreTokens::ExpiresAt).timestamp().not_null())
                    .col(ColumnDef::new(LoreTokens::RevokedAt).timestamp().null())
                    .col(ColumnDef::new(LoreTokens::LastUsedAt).timestamp().null())
                    .foreign_key(
                        ForeignKey::create()
                            .name("fk_lore_tokens_user_id")
                            .from(LoreTokens::Table, LoreTokens::UserId)
                            .to(Users::Table, Users::Id)
                            .on_delete(ForeignKeyAction::Cascade),
                    )
                    .to_owned(),
            )
            .await?;
        manager
            .create_index(
                Index::create()
                    .name("idx_lore_tokens_jti")
                    .table(LoreTokens::Table)
                    .col(LoreTokens::Jti)
                    .unique()
                    .to_owned(),
            )
            .await?;
        manager
            .create_index(
                Index::create()
                    .name("idx_lore_tokens_user_created")
                    .table(LoreTokens::Table)
                    .col(LoreTokens::UserId)
                    .col(LoreTokens::CreatedAt)
                    .to_owned(),
            )
            .await
    }

    async fn down(&self, manager: &SchemaManager) -> Result<(), DbErr> {
        manager
            .drop_table(Table::drop().table(LoreTokens::Table).to_owned())
            .await
    }
}

#[derive(Iden)]
enum LoreTokens {
    Table,
    Id,
    UserId,
    Name,
    Jti,
    Scopes,
    CreatedAt,
    ExpiresAt,
    RevokedAt,
    LastUsedAt,
}

#[derive(Iden)]
enum Users {
    Table,
    Id,
}
