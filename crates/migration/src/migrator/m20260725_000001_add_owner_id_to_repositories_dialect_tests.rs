use sea_orm_migration::prelude::*;
use sea_query::{MysqlQueryBuilder, PostgresQueryBuilder};

#[derive(Iden)]
enum Repositories {
    Table,
    OwnerId,
}

#[test]
fn owner_id_nullability_sql_when_generated_for_server_backends_is_required() {
    let statement = Table::alter()
        .table(Repositories::Table)
        .modify_column(
            ColumnDef::new(Repositories::OwnerId)
                .string_len(36)
                .not_null(),
        )
        .to_owned();

    for sql in [
        statement.to_string(PostgresQueryBuilder),
        statement.to_string(MysqlQueryBuilder),
    ] {
        assert!(sql.contains("owner_id"));
        assert!(sql.contains("NOT NULL"));
    }
}
