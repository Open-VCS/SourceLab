package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// applicationTables is the set of tables VersionLab creates on a fresh install.
// It is kept as an explicit list for startup checks and tests so a schema
// regression is caught without walking GORM internals.
var applicationTables = []string{
	"app_metadata",
	"instance_announcements",
	"app_schema_version",
	"users",
	"sessions",
	"web_totp",
	"web_policy_acceptances",
	"web_passkeys",
	"web_passkey_challenges",
	"web_oidc_identities",
	"web_oidc_flows",
	"teams",
	"memberships",
	"access_groups",
	"access_group_members",
	"access_group_repositories",
	"admin_access_group_audit",
	"projects",
	"repositories",
	"repository_reports",
	"instance_registration_invites",
	"repository_audit_events",
	"revision_status_credentials",
	"repository_metadata_tokens",
	"revision_status_reports",
	"required_revision_checks",
	"revision_status_service_identities",
	"repository_icons",
	"repository_creations",
	"access_group_repository_creation_policies",
	"access_group_repository_creation_members",
	"access_group_repository_lineage",
	"access_group_repository_creation_audit",
	"issues",
	"issue_boards",
	"issue_board_cards",
	"issue_comments",
	"labels",
	"instance_default_labels",
	"milestones",
	"issue_labels",
	"issue_milestones",
	"issue_assignees",
	"pull_requests",
	"pull_comparison_versions",
	"pull_request_people",
	"pull_request_discussion",
	"pull_review_threads",
	"pull_review_drafts",
	"pull_review_replies",
	"pull_review_suggestions",
	"pull_reviewed_files",
	"user_work_visits",
	"user_work_stars",
	"repository_watches",
	"repository_notification_reads",
	"user_work_todos",
	"work_lore_revisions",
	"work_lore_native_cursors",
	"repository_collaborators",
	"repository_releases",
	"repository_webhooks",
	"repository_webhook_branch_subscriptions",
	"web_merge_jobs",
	"instance_usage_trends",
	"repository_webhook_deliveries",
	"repository_packages",
	"repository_package_blobs",
	"repository_package_remote_writes",
	"lore_tokens",
	"repository_lore_tokens",
	"lore_device_codes",
}

// Migrate creates or updates the application schema with GORM's portable
// AutoMigrate after migrating existing Team and access-group identifiers.
// Fresh installations are built from the current GORM models, so the same code path
// runs on SQLite, PostgreSQL, MySQL, and MariaDB.
//
// AutoMigrate is additive. It adds missing tables, columns, and indexes while
// leaving existing rows untouched, which also makes repeated calls safe.
func Migrate(ctx context.Context, db *sql.DB) error {
	if db == nil {
		return errors.New("store: nil database handle")
	}

	dialect, _ := DialectOf(db)
	if err := migrateTeamSchema(ctx, db, dialect); err != nil {
		return fmt.Errorf("store: migrate Team schema: %w", err)
	}
	gormDB, err := gorm.Open(dialectorFor(dialect, db), &gorm.Config{
		DisableForeignKeyConstraintWhenMigrating: true,
		Logger:                                   logger.Default.LogMode(logger.Warn),
	})
	if err != nil {
		return fmt.Errorf("store: initialize gorm %s for migration: %w", dialect, err)
	}

	if err := gormDB.WithContext(ctx).AutoMigrate(schemaModels()...); err != nil {
		return fmt.Errorf("store: auto-migrate %s schema: %w", dialect, err)
	}
	if err := migrateSessionDigests(ctx, db, dialect); err != nil {
		return err
	}
	if err := backfillPullComparisonVersions(gormDB.WithContext(ctx)); err != nil {
		return fmt.Errorf("store: record existing pull request comparison pins: %w", err)
	}
	return nil
}

// SchemaStatus reports how many application tables exist out of the total that
// a fresh installation should have. It backs operator diagnostics.
func SchemaStatus(ctx context.Context, db *sql.DB) (present, total int, err error) {
	if db == nil {
		return 0, 0, errors.New("store: nil database handle")
	}
	dialect, _ := DialectOf(db)
	for _, name := range applicationTables {
		exists, err := tableExistsDB(ctx, db, dialect, name)
		if err != nil {
			return present, len(applicationTables), err
		}
		if exists {
			present++
		}
	}
	return present, len(applicationTables), nil
}

// tableExistsDB reports whether a table exists on the given backend. It keeps
// engine-specific catalog queries behind one helper for tests and health checks.
func tableExistsDB(ctx context.Context, db *sql.DB, dialect Dialect, name string) (bool, error) {
	var query string
	switch dialect {
	case DialectPostgres:
		query = `SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = current_schema() AND table_name = ?`
	case DialectMySQL:
		query = `SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = DATABASE() AND table_name = ?`
	default:
		query = `SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?`
	}

	var count int
	if err := db.QueryRowContext(ctx, query, name).Scan(&count); err != nil {
		return false, fmt.Errorf("store: inspect %s schema for %q: %w", dialect, name, err)
	}
	return count > 0, nil
}
