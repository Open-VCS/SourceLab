//! Migration orchestrator.

use sea_orm_migration::prelude::*;

mod m20260721_000001_create_app_metadata;
mod m20260721_000002_create_schema_version;

pub struct Migrator;

#[async_trait::async_trait]
impl MigratorTrait for Migrator {
    fn migrations() -> Vec<Box<dyn MigrationTrait>> {
        vec![
            Box::new(m20260721_000001_create_app_metadata::Migration),
            Box::new(m20260721_000002_create_schema_version::Migration),
        ]
    }
}
