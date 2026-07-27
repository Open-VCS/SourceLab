//! Migration orchestrator.

use sea_orm_migration::prelude::*;

mod m20260721_000001_create_app_metadata;
mod m20260721_000002_create_schema_version;
mod m20260721_000003_create_users;
mod m20260721_000004_create_sessions;
mod m20260721_000005_create_organisations;
mod m20260721_000006_create_memberships;
mod m20260721_000007_create_projects;
mod m20260721_000008_create_repositories;
mod m20260721_000009_create_issues;
mod m20260721_000010_create_issue_comments;
mod m20260721_000011_add_auth_columns;
mod m20260721_000012_add_session_last_rotated_at;
mod m20260721_000013_create_pull_requests;
mod m20260722_000001_add_lore_identity_to_repositories;
mod m20260725_000001_add_owner_id_to_repositories;
#[cfg(test)]
mod m20260725_000001_add_owner_id_to_repositories_dialect_tests;
mod m20260725_000002_create_repository_collaborators;
mod m20260727_000001_create_lore_tokens;

pub struct Migrator;

#[async_trait::async_trait]
impl MigratorTrait for Migrator {
    fn migrations() -> Vec<Box<dyn MigrationTrait>> {
        vec![
            Box::new(m20260721_000001_create_app_metadata::Migration),
            Box::new(m20260721_000002_create_schema_version::Migration),
            Box::new(m20260721_000003_create_users::Migration),
            Box::new(m20260721_000004_create_sessions::Migration),
            Box::new(m20260721_000005_create_organisations::Migration),
            Box::new(m20260721_000006_create_memberships::Migration),
            Box::new(m20260721_000007_create_projects::Migration),
            Box::new(m20260721_000008_create_repositories::Migration),
            Box::new(m20260721_000009_create_issues::Migration),
            Box::new(m20260721_000010_create_issue_comments::Migration),
            Box::new(m20260721_000011_add_auth_columns::Migration),
            Box::new(m20260721_000012_add_session_last_rotated_at::Migration),
            Box::new(m20260721_000013_create_pull_requests::Migration),
            Box::new(m20260722_000001_add_lore_identity_to_repositories::Migration),
            Box::new(m20260725_000001_add_owner_id_to_repositories::Migration),
            Box::new(m20260725_000002_create_repository_collaborators::Migration),
            Box::new(m20260727_000001_create_lore_tokens::Migration),
        ]
    }
}
