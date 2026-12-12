package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"regexp"
	"time"
)

// A production database must not be served by old and new binaries at the
// same time during this rename. The lock serializes new migrators, not old
// VersionLab processes. Back up the database before upgrading.
type schemaRename struct{ old, new string }

var teamTableRenames = []schemaRename{
	{"organisations", "teams"},
	{"organisation_teams", "access_groups"},
	{"organisation_team_members", "access_group_members"},
	{"organisation_team_repositories", "access_group_repositories"},
	{"organisation_invitations", "team_invitations"},
	{"admin_team_audit", "admin_access_group_audit"},
	{"team_repository_creation_policies", "access_group_repository_creation_policies"},
	{"team_repository_creation_members", "access_group_repository_creation_members"},
	{"team_repository_creation_audit", "access_group_repository_creation_audit"},
	{"team_repository_lineage", "access_group_repository_lineage"},
}

type teamColumnPlan struct {
	table string
	names []schemaRename
}

var teamColumnRenames = []teamColumnPlan{
	{"memberships", []schemaRename{{"organisation_id", "team_id"}}},
	{"projects", []schemaRename{{"organisation_id", "team_id"}}},
	{"access_groups", []schemaRename{{"organisation_id", "team_id"}}},
	{"access_group_members", []schemaRename{{"team_id", "access_group_id"}}},
	{"access_group_repositories", []schemaRename{{"team_id", "access_group_id"}}},
	{"team_invitations", []schemaRename{{"team_id", "access_group_id"}, {"organisation_id", "team_id"}, {"team_scope", "access_group_scope"}}},
	{"admin_access_group_audit", []schemaRename{{"team_id", "access_group_id"}, {"organisation_id", "team_id"}}},
	{"access_group_repository_creation_policies", []schemaRename{{"team_id", "access_group_id"}, {"organisation_id", "team_id"}}},
	{"access_group_repository_lineage", []schemaRename{{"team_id", "access_group_id"}, {"organisation_id", "team_id"}}},
	{"access_group_repository_creation_audit", []schemaRename{{"organisation_id", "team_id"}, {"previous_team", "previous_access_group"}, {"next_team", "next_access_group"}}},
	{"ci_shared_pool_runners", []schemaRename{{"organisation_id", "team_id"}}},
	{"ci_pool_share_grants", []schemaRename{{"team_epoch", "access_group_epoch"}}},
	{"repository_webhooks", []schemaRename{{"organisation_id", "team_id"}}},
	{"repositories", []schemaRename{{"team_grant_generation", "access_group_grant_generation"}}},
	{"repository_creations", []schemaRename{{"governing_team_id", "governing_access_group_id"}, {"governing_org_id", "governing_team_id"}}},
	{"instance_usage_trends", []schemaRename{{"teams", "access_groups"}}},
}

type teamIndexPlan struct {
	table string
	names []schemaRename
}

var teamIndexRenames = []teamIndexPlan{
	{"teams", []schemaRename{{"idx_organisations_slug", "idx_teams_slug"}}},
	{"memberships", []schemaRename{{"idx_memberships_organisation_user", "idx_memberships_team_user"}}},
	{"projects", []schemaRename{{"idx_projects_organisation_slug", "idx_projects_team_slug"}}},
	{"access_groups", []schemaRename{
		{"idx_org_team_name", "idx_access_group_name"},
		{"idx_organisation_teams_owner_membership_id", "idx_access_groups_owner_membership_id"},
	}},
	{"access_group_members", []schemaRename{{"idx_organisation_team_members_membership_id", "idx_access_group_members_membership_id"}}},
	{"access_group_repositories", []schemaRename{{"idx_organisation_team_repositories_repository_id", "idx_access_group_repositories_repository_id"}}},
	{"team_invitations", []schemaRename{
		{"idx_org_invite_recipient", "idx_team_invite_recipient"},
		{"idx_organisation_invitations_recipient_id", "idx_team_invitations_recipient_id"},
		{"idx_organisation_invitations_inviter_membership_id", "idx_team_invitations_inviter_membership_id"},
		{"idx_organisation_invitations_existing_membership_id", "idx_team_invitations_existing_membership_id"},
		{"idx_organisation_invitations_expires_at", "idx_team_invitations_expires_at"},
	}},
	{"admin_access_group_audit", []schemaRename{
		{"idx_admin_team_audit_team_id", "idx_admin_access_group_audit_access_group_id"},
		{"idx_admin_team_audit_organisation_id", "idx_admin_access_group_audit_team_id"},
	}},
	{"access_group_repository_creation_policies", []schemaRename{
		{"idx_team_repository_creation_policies_team_id", "idx_access_group_repository_creation_policies_access_group_id"},
		{"idx_team_repository_creation_policies_organisation_id", "idx_access_group_repository_creation_policies_team_id"},
	}},
	{"access_group_repository_creation_members", []schemaRename{{"idx_team_repository_creation_members_membership_id", "idx_access_group_repository_creation_members_membership_id"}}},
	{"access_group_repository_lineage", []schemaRename{
		{"idx_team_repository_lineage_team_id", "idx_access_group_repository_lineage_access_group_id"},
		{"idx_team_repository_lineage_organisation_id", "idx_access_group_repository_lineage_team_id"},
		{"idx_team_repository_lineage_project_id", "idx_access_group_repository_lineage_project_id"},
	}},
	{"access_group_repository_creation_audit", []schemaRename{
		{"idx_team_repository_creation_audit_organisation_id", "idx_access_group_repository_creation_audit_team_id"},
		{"idx_team_repository_creation_audit_project_id", "idx_access_group_repository_creation_audit_project_id"},
	}},
	{"repository_webhooks", []schemaRename{{"idx_repository_webhooks_organisation_id", "idx_repository_webhooks_team_id"}}},
	{"repository_creations", []schemaRename{
		{"idx_repository_creations_governing_team_id", "idx_repository_creations_governing_access_group_id"},
		{"idx_repository_creations_governing_org_id", "idx_repository_creations_governing_team_id"},
	}},
}

// migrateTeamSchema must run before AutoMigrate creates the canonical tables.
// Native DDL keeps existing rows, keys, relationships, and ACL assignment
// epochs. SQLite/PostgreSQL can roll back the whole operation. MySQL/MariaDB
// commit DDL individually; their catalog state doubles as a restart cursor.
func migrateTeamSchema(ctx context.Context, db *sql.DB, dialect Dialect) error {
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()

	exec := func(q string) error {
		if _, err := conn.ExecContext(ctx, q); err != nil {
			return fmt.Errorf("%s: %w", q, err)
		}
		return nil
	}
	// Use a connection-scoped named lock on engines with implicit DDL commits.
	// SQLite serializes even the initial catalogue read via BEGIN IMMEDIATE.
	switch dialect {
	case DialectMySQL:
		var key string
		if err := conn.QueryRowContext(ctx, "SELECT SHA2(CONCAT(DATABASE(), ':versionlab-team-schema-v1'),256)").Scan(&key); err != nil {
			return err
		}
		var locked sql.NullInt64
		if err := conn.QueryRowContext(ctx, "SELECT GET_LOCK(?, 30)", key).Scan(&locked); err != nil {
			return err
		}
		if !locked.Valid || locked.Int64 != 1 {
			return fmt.Errorf("could not acquire VersionLab team schema migration lock")
		}
		defer func() {
			release, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			// Never return a session with a possibly-held advisory lock to the pool.
			if _, err := conn.ExecContext(release, "SELECT RELEASE_LOCK(?)", key); err != nil {
				_ = conn.Raw(func(any) error { return driver.ErrBadConn })
			}
		}()
	default:
		begin := "BEGIN IMMEDIATE"
		if dialect == DialectPostgres {
			begin = "BEGIN"
		}
		if err := exec(begin); err != nil {
			return err
		}
		defer func() {
			release, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_, _ = conn.ExecContext(release, "ROLLBACK")
		}()
		if dialect == DialectPostgres {
			if err := exec("SELECT pg_advisory_xact_lock(hashtext(current_database()), hashtext(current_schema() || ':versionlab-team-schema-v1'))"); err != nil {
				return err
			}
		}
	}

	steps, err := planTeamSchema(ctx, conn, dialect)
	if err != nil {
		return err
	}
	for _, step := range steps {
		if err := exec(step); err != nil {
			return err
		}
	}
	if err := migrateTeamIndexes(ctx, conn, dialect, exec); err != nil {
		return err
	}
	if dialect != DialectMySQL {
		return exec("COMMIT")
	}
	return nil
}

// planTeamSchema preflights collisions and builds a deterministic DDL plan
// against the recorded state. Never merge two concurrently existing tables
// or columns: one could be an interrupted manual migration.
func planTeamSchema(ctx context.Context, conn *sql.Conn, dialect Dialect) ([]string, error) {
	var plan []string
	physical := make(map[string]string)
	q := func(ident string) string { return quoteIdent(dialect, ident) }
	for _, item := range teamTableRenames {
		old, err := teamSchemaTableExists(ctx, conn, dialect, item.old)
		if err != nil {
			return nil, err
		}
		current, err := teamSchemaTableExists(ctx, conn, dialect, item.new)
		if err != nil {
			return nil, err
		}
		if old && current {
			return nil, fmt.Errorf("legacy %s and current %s tables both exist; stop and resolve the schema conflict from a backup", item.old, item.new)
		}
		if old {
			physical[item.new] = item.old
			plan = append(plan, fmt.Sprintf("ALTER TABLE %s RENAME TO %s", q(item.old), q(item.new)))
		}
	}

	for _, group := range teamColumnRenames {
		table := group.table
		read := table
		if old, exists := physical[table]; exists {
			read = old
		}
		cols, err := teamSchemaColumns(ctx, conn, dialect, read)
		if err != nil {
			return nil, err
		}
		if len(cols) == 0 {
			continue // A fresh or older installation will get this table from AutoMigrate.
		}
		for i, item := range group.names {
			if i == 0 && len(group.names) > 1 && item.old == group.names[1].new {
				ownerOld := group.names[1].old
				if !cols[ownerOld] {
					if cols[item.old] && !cols[item.new] {
						return nil, fmt.Errorf("%s.%s has ambiguous ownership without %s or %s", table, item.old, ownerOld, item.new)
					}
					continue // Completed pair: item.old now names the owning Team.
				}
			}
			if !cols[item.old] {
				continue
			}
			if cols[item.new] {
				return nil, fmt.Errorf("legacy %s.%s and current %s columns both exist; stop and review the schema conflict", table, item.old, item.new)
			}
			plan = append(plan, fmt.Sprintf("ALTER TABLE %s RENAME COLUMN %s TO %s", q(table), q(item.old), q(item.new)))
			delete(cols, item.old)
			cols[item.new] = true
		}
	}

	for _, table := range []string{"ci_shared_pool_runners", "ci_pool_share_grants"} {
		cols, err := teamSchemaColumns(ctx, conn, dialect, table)
		if err != nil {
			return nil, err
		}
		if cols["scope"] {
			plan = append(plan, fmt.Sprintf("UPDATE %s SET scope='access_group' WHERE scope='team'", q(table)))
		}
	}
	return plan, nil
}

func teamSchemaTableExists(ctx context.Context, conn *sql.Conn, dialect Dialect, table string) (bool, error) {
	sqlText := "SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?"
	switch dialect {
	case DialectPostgres:
		sqlText = "SELECT COUNT(*) FROM information_schema.tables WHERE table_schema=current_schema() AND table_name=?"
	case DialectMySQL:
		sqlText = "SELECT COUNT(*) FROM information_schema.tables WHERE table_schema=DATABASE() AND table_name=?"
	}
	var count int
	err := conn.QueryRowContext(ctx, sqlText, table).Scan(&count)
	return count > 0, err
}

func teamSchemaColumns(ctx context.Context, conn *sql.Conn, dialect Dialect, table string) (map[string]bool, error) {
	sqlText := "SELECT name FROM pragma_table_info(?)"
	switch dialect {
	case DialectPostgres:
		sqlText = "SELECT column_name FROM information_schema.columns WHERE table_schema=current_schema() AND table_name=?"
	case DialectMySQL:
		sqlText = "SELECT column_name FROM information_schema.columns WHERE table_schema=DATABASE() AND table_name=?"
	}
	rows, err := conn.QueryContext(ctx, sqlText, table)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cols := make(map[string]bool)
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		cols[name] = true
	}
	return cols, rows.Err()
}

var sqliteIndexPrefix = regexp.MustCompile("(?i)^CREATE\\s+(UNIQUE\\s+)?INDEX\\s+[^[:space:]]+\\s+ON\\s+")

func migrateTeamIndexes(ctx context.Context, conn *sql.Conn, dialect Dialect, exec func(string) error) error {
	q := func(ident string) string { return quoteIdent(dialect, ident) }
	for _, group := range teamIndexRenames {
		table := group.table
		indexes, err := teamSchemaIndexes(ctx, conn, dialect, table)
		if err != nil {
			return err
		}
		for i, item := range group.names {
			oldSQL, exists := indexes[item.old]
			if !exists {
				continue
			}
			// The creation receipt's old nested index spelling becomes the
			// current owning Team index spelling when its companion was moved.
			if i == 0 && len(group.names) > 1 && item.old == group.names[1].new {
				if _, oldParent := indexes[group.names[1].old]; !oldParent {
					if _, currentGroup := indexes[item.new]; currentGroup {
						continue
					}
				}
			}
			if _, collision := indexes[item.new]; collision {
				return fmt.Errorf("legacy %s and current %s indexes both exist on %s; stop and review the schema conflict", item.old, item.new, table)
			}
			switch dialect {
			case DialectPostgres:
				err = exec(fmt.Sprintf("ALTER INDEX %s RENAME TO %s", q(item.old), q(item.new)))
			case DialectMySQL:
				err = exec(fmt.Sprintf("ALTER TABLE %s RENAME INDEX %s TO %s", q(table), q(item.old), q(item.new)))
			default:
				// SQLite cannot rename an index. Recreate using its complete
				// stored definition (same uniqueness, columns, predicate,
				// collations, etc.) before dropping the old index.
				prefix := sqliteIndexPrefix.FindStringSubmatch(oldSQL)
				if len(prefix) != 2 {
					return fmt.Errorf("unrecognized SQLite index definition for %s.%s", table, item.old)
				}
				err = exec("CREATE " + prefix[1] + "INDEX " + q(item.new) + " ON " + oldSQL[len(prefix[0]):])
				if err == nil {
					err = exec("DROP INDEX " + q(item.old))
				}
			}
			if err != nil {
				return err
			}
			delete(indexes, item.old)
			indexes[item.new] = oldSQL
		}
	}
	if dialect == DialectPostgres {
		for _, item := range teamTableRenames {
			const constraint = "SELECT COUNT(*) FROM information_schema.table_constraints WHERE table_schema=current_schema() AND table_name=? AND constraint_name=? AND constraint_type='PRIMARY KEY'"
			var old int
			if err := conn.QueryRowContext(ctx, constraint, item.new, item.old+"_pkey").Scan(&old); err != nil {
				return err
			}
			if old != 0 {
				if err := exec(fmt.Sprintf("ALTER TABLE %s RENAME CONSTRAINT %s TO %s", q(item.new), q(item.old+"_pkey"), q(item.new+"_pkey"))); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func teamSchemaIndexes(ctx context.Context, conn *sql.Conn, dialect Dialect, table string) (map[string]string, error) {
	sqlText := "SELECT name, sql FROM sqlite_master WHERE type='index' AND tbl_name=? AND sql IS NOT NULL"
	switch dialect {
	case DialectPostgres:
		sqlText = "SELECT indexname, indexdef FROM pg_indexes WHERE schemaname=current_schema() AND tablename=?"
	case DialectMySQL:
		sqlText = "SELECT DISTINCT index_name, '' FROM information_schema.statistics WHERE table_schema=DATABASE() AND table_name=?"
	}
	rows, err := conn.QueryContext(ctx, sqlText, table)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	indexes := make(map[string]string)
	for rows.Next() {
		var name, definition string
		if err := rows.Scan(&name, &definition); err != nil {
			return nil, err
		}
		indexes[name] = definition
	}
	return indexes, rows.Err()
}
