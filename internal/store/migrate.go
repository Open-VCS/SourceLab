package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// errExistingSchemaWithoutLedger is returned when application tables exist but
// there is no usable SeaORM migration ledger. Running migrations in that state
// could rewrite existing user data, so Migrate refuses instead.
var errExistingSchemaWithoutLedger = errors.New(
	"store: application tables exist but seaql_migrations is missing or empty; refusing to migrate to avoid rewriting existing data",
)

// migration mirrors one ordered SeaORM migration. The version strings must stay
// identical to the Rust migration module names because they are the primary key
// of the seaql_migrations ledger shared with existing SourceLab databases.
type migration struct {
	version string
	// disableForeignKeys requests that SQLite foreign-key enforcement be turned
	// off around this migration. This is needed for the table rebuild that makes
	// repositories.owner_id NOT NULL.
	disableForeignKeys bool
	up                 func(context.Context, *sql.Tx) error
}

var migrations = []migration{
	{version: "m20260721_000001_create_app_metadata", up: createAppMetadata},
	{version: "m20260721_000002_create_schema_version", up: createSchemaVersion},
	{version: "m20260721_000003_create_users", up: createUsers},
	{version: "m20260721_000004_create_sessions", up: createSessions},
	{version: "m20260721_000005_create_organisations", up: createOrganisations},
	{version: "m20260721_000006_create_memberships", up: createMemberships},
	{version: "m20260721_000007_create_projects", up: createProjects},
	{version: "m20260721_000008_create_repositories", up: createRepositories},
	{version: "m20260721_000009_create_issues", up: createIssues},
	{version: "m20260721_000010_create_issue_comments", up: createIssueComments},
	{version: "m20260721_000011_add_auth_columns", up: addAuthColumns},
	{version: "m20260721_000012_add_session_last_rotated_at", up: addSessionLastRotatedAt},
	{version: "m20260721_000013_create_pull_requests", up: createPullRequests},
	{version: "m20260722_000001_add_lore_identity_to_repositories", up: addLoreIdentityToRepositories},
	{
		version:            "m20260725_000001_add_owner_id_to_repositories",
		disableForeignKeys: true,
		up:                 addOwnerIDToRepositories,
	},
	{version: "m20260725_000002_create_repository_collaborators", up: createRepositoryCollaborators},
	{version: "m20260727_000001_create_lore_tokens", up: createLoreTokens},
}

var applicationTables = []string{
	"app_metadata",
	"app_schema_version",
	"users",
	"sessions",
	"organisations",
	"memberships",
	"projects",
	"repositories",
	"issues",
	"issue_comments",
	"pull_requests",
	"repository_collaborators",
	"lore_tokens",
}

// Migrate applies any migrations missing from the SeaORM seaql_migrations
// ledger. Applied versions are never re-run, so existing user data is left
// untouched. Each newly applied migration and its ledger row commit together.
func Migrate(ctx context.Context, db *sql.DB) error {
	conn, err := db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("store: acquire migration connection: %w", err)
	}
	defer conn.Close()

	ledgerExists, err := tableExists(ctx, conn, "seaql_migrations")
	if err != nil {
		return err
	}
	if !ledgerExists {
		hasSchema, err := hasApplicationTables(ctx, conn)
		if err != nil {
			return err
		}
		if hasSchema {
			return errExistingSchemaWithoutLedger
		}
	}

	if err := ensureLedger(ctx, conn); err != nil {
		return err
	}

	applied, err := loadAppliedMigrations(ctx, conn)
	if err != nil {
		return err
	}

	if len(applied) == 0 {
		hasSchema, err := hasApplicationTables(ctx, conn)
		if err != nil {
			return err
		}
		if hasSchema {
			return errExistingSchemaWithoutLedger
		}
	}

	for _, m := range migrations {
		if _, ok := applied[m.version]; ok {
			continue
		}

		apply := func() error { return applyMigration(ctx, conn, m) }
		if m.disableForeignKeys {
			if err := withForeignKeysDisabled(ctx, conn, apply); err != nil {
				return err
			}
			continue
		}
		if err := apply(); err != nil {
			return err
		}
	}

	return nil
}

func applyMigration(ctx context.Context, conn *sql.Conn, m migration) error {
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: begin migration %s: %w", m.version, err)
	}

	if err := m.up(ctx, tx); err != nil {
		_ = tx.Rollback()
		return fmt.Errorf("store: migration %s: %w", m.version, err)
	}

	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO "seaql_migrations" ("version", "applied_at") VALUES (?, ?)`,
		m.version,
		time.Now().Unix(),
	); err != nil {
		_ = tx.Rollback()
		return fmt.Errorf("store: record migration %s: %w", m.version, err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: commit migration %s: %w", m.version, err)
	}
	return nil
}

func withForeignKeysDisabled(ctx context.Context, conn *sql.Conn, fn func() error) error {
	if _, err := conn.ExecContext(ctx, `PRAGMA foreign_keys = OFF`); err != nil {
		return fmt.Errorf("store: disable sqlite foreign keys for rebuild: %w", err)
	}

	applyErr := fn()

	if _, err := conn.ExecContext(ctx, `PRAGMA foreign_keys = ON`); err != nil {
		if applyErr != nil {
			return fmt.Errorf("%w (also failed to restore foreign keys: %v)", applyErr, err)
		}
		return fmt.Errorf("store: restore sqlite foreign keys after rebuild: %w", err)
	}
	return applyErr
}

func ensureLedger(ctx context.Context, conn *sql.Conn) error {
	_, err := conn.ExecContext(ctx, `
		CREATE TABLE IF NOT EXISTS "seaql_migrations" (
			"version" varchar NOT NULL PRIMARY KEY,
			"applied_at" integer NOT NULL
		)`)
	if err != nil {
		return fmt.Errorf("store: create seaql_migrations ledger: %w", err)
	}
	return nil
}

func loadAppliedMigrations(ctx context.Context, conn *sql.Conn) (map[string]struct{}, error) {
	rows, err := conn.QueryContext(ctx, `SELECT "version" FROM "seaql_migrations"`)
	if err != nil {
		return nil, fmt.Errorf("store: read seaql_migrations ledger: %w", err)
	}
	defer rows.Close()

	applied := make(map[string]struct{})
	for rows.Next() {
		var version string
		if err := rows.Scan(&version); err != nil {
			return nil, fmt.Errorf("store: scan seaql_migrations ledger: %w", err)
		}
		applied[version] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate seaql_migrations ledger: %w", err)
	}
	return applied, nil
}

func tableExists(ctx context.Context, conn *sql.Conn, name string) (bool, error) {
	var count int
	err := conn.QueryRowContext(
		ctx,
		`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?`,
		name,
	).Scan(&count)
	if err != nil {
		return false, fmt.Errorf("store: inspect sqlite schema for %q: %w", name, err)
	}
	return count > 0, nil
}

func hasApplicationTables(ctx context.Context, conn *sql.Conn) (bool, error) {
	for _, name := range applicationTables {
		exists, err := tableExists(ctx, conn, name)
		if err != nil {
			return false, err
		}
		if exists {
			return true, nil
		}
	}
	return false, nil
}

func execAll(ctx context.Context, tx *sql.Tx, statements ...string) error {
	for _, statement := range statements {
		if _, err := tx.ExecContext(ctx, statement); err != nil {
			return err
		}
	}
	return nil
}

func createAppMetadata(ctx context.Context, tx *sql.Tx) error {
	return execAll(ctx, tx, `
		CREATE TABLE IF NOT EXISTS "app_metadata" (
			"key" varchar(255) NOT NULL PRIMARY KEY,
			"value" text NOT NULL,
			"updated_at" timestamp_text NOT NULL
		)`)
}

func createSchemaVersion(ctx context.Context, tx *sql.Tx) error {
	return execAll(ctx, tx, `
		CREATE TABLE IF NOT EXISTS "app_schema_version" (
			"version" varchar(255) NOT NULL PRIMARY KEY,
			"applied_at" timestamp_text NOT NULL,
			"checksum" varchar(64) NOT NULL
		)`)
}

func createUsers(ctx context.Context, tx *sql.Tx) error {
	return execAll(ctx, tx,
		`CREATE TABLE IF NOT EXISTS "users" (
			"id" varchar(36) NOT NULL PRIMARY KEY,
			"username" varchar(255) NOT NULL,
			"email" varchar(255) NOT NULL,
			"created_at" timestamp_text NOT NULL
		)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS "idx_users_username" ON "users" ("username")`,
		`CREATE UNIQUE INDEX IF NOT EXISTS "idx_users_email" ON "users" ("email")`,
	)
}

func createSessions(ctx context.Context, tx *sql.Tx) error {
	return execAll(ctx, tx,
		`CREATE TABLE IF NOT EXISTS "sessions" (
			"id" varchar(36) NOT NULL PRIMARY KEY,
			"user_id" varchar(36) NOT NULL,
			"created_at" timestamp_text NOT NULL,
			"expires_at" timestamp_text NOT NULL,
			FOREIGN KEY ("user_id") REFERENCES "users" ("id") ON DELETE CASCADE
		)`,
		`CREATE INDEX IF NOT EXISTS "idx_sessions_user_id" ON "sessions" ("user_id")`,
		`CREATE INDEX IF NOT EXISTS "idx_sessions_expires_at" ON "sessions" ("expires_at")`,
	)
}

func createOrganisations(ctx context.Context, tx *sql.Tx) error {
	return execAll(ctx, tx,
		`CREATE TABLE IF NOT EXISTS "organisations" (
			"id" varchar(36) NOT NULL PRIMARY KEY,
			"slug" varchar(255) NOT NULL,
			"name" varchar(255) NOT NULL,
			"created_at" timestamp_text NOT NULL
		)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS "idx_organisations_slug" ON "organisations" ("slug")`,
	)
}

func createMemberships(ctx context.Context, tx *sql.Tx) error {
	return execAll(ctx, tx,
		`CREATE TABLE IF NOT EXISTS "memberships" (
			"id" varchar(36) NOT NULL PRIMARY KEY,
			"organisation_id" varchar(36) NOT NULL,
			"user_id" varchar(36) NOT NULL,
			"role" varchar(32) NOT NULL,
			"created_at" timestamp_text NOT NULL,
			FOREIGN KEY ("organisation_id") REFERENCES "organisations" ("id") ON DELETE CASCADE,
			FOREIGN KEY ("user_id") REFERENCES "users" ("id") ON DELETE CASCADE
		)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS "idx_memberships_organisation_user" ON "memberships" ("organisation_id", "user_id")`,
		`CREATE INDEX IF NOT EXISTS "idx_memberships_user_id" ON "memberships" ("user_id")`,
	)
}

func createProjects(ctx context.Context, tx *sql.Tx) error {
	return execAll(ctx, tx,
		`CREATE TABLE IF NOT EXISTS "projects" (
			"id" varchar(36) NOT NULL PRIMARY KEY,
			"organisation_id" varchar(36) NOT NULL,
			"slug" varchar(255) NOT NULL,
			"name" varchar(255) NOT NULL,
			"created_at" timestamp_text NOT NULL,
			FOREIGN KEY ("organisation_id") REFERENCES "organisations" ("id") ON DELETE CASCADE
		)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS "idx_projects_organisation_slug" ON "projects" ("organisation_id", "slug")`,
	)
}

func createRepositories(ctx context.Context, tx *sql.Tx) error {
	return execAll(ctx, tx,
		`CREATE TABLE IF NOT EXISTS "repositories" (
			"id" varchar(36) NOT NULL PRIMARY KEY,
			"project_id" varchar(36) NOT NULL,
			"storage_id" varchar(36) NOT NULL,
			"slug" varchar(255) NOT NULL,
			"visibility" varchar(32) NOT NULL,
			"created_at" timestamp_text NOT NULL,
			FOREIGN KEY ("project_id") REFERENCES "projects" ("id") ON DELETE CASCADE
		)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS "idx_repositories_project_slug" ON "repositories" ("project_id", "slug")`,
		`CREATE UNIQUE INDEX IF NOT EXISTS "idx_repositories_storage_id" ON "repositories" ("storage_id")`,
	)
}

func createIssues(ctx context.Context, tx *sql.Tx) error {
	return execAll(ctx, tx,
		`CREATE TABLE IF NOT EXISTS "issues" (
			"id" varchar(36) NOT NULL PRIMARY KEY,
			"repository_id" varchar(36) NOT NULL,
			"author_id" varchar(36) NOT NULL,
			"title" varchar(1024) NOT NULL,
			"body" text NOT NULL,
			"state" varchar(32) NOT NULL,
			"created_at" timestamp_text NOT NULL,
			"closed_at" timestamp_text NULL,
			FOREIGN KEY ("repository_id") REFERENCES "repositories" ("id") ON DELETE CASCADE,
			FOREIGN KEY ("author_id") REFERENCES "users" ("id") ON DELETE RESTRICT
		)`,
		`CREATE INDEX IF NOT EXISTS "idx_issues_repository_state" ON "issues" ("repository_id", "state")`,
		`CREATE INDEX IF NOT EXISTS "idx_issues_created_at" ON "issues" ("created_at")`,
	)
}

func createIssueComments(ctx context.Context, tx *sql.Tx) error {
	return execAll(ctx, tx,
		`CREATE TABLE IF NOT EXISTS "issue_comments" (
			"id" varchar(36) NOT NULL PRIMARY KEY,
			"issue_id" varchar(36) NOT NULL,
			"author_id" varchar(36) NOT NULL,
			"body" text NOT NULL,
			"created_at" timestamp_text NOT NULL,
			FOREIGN KEY ("issue_id") REFERENCES "issues" ("id") ON DELETE CASCADE,
			FOREIGN KEY ("author_id") REFERENCES "users" ("id") ON DELETE RESTRICT
		)`,
		`CREATE INDEX IF NOT EXISTS "idx_issue_comments_issue_id" ON "issue_comments" ("issue_id")`,
		`CREATE INDEX IF NOT EXISTS "idx_issue_comments_created_at" ON "issue_comments" ("created_at")`,
	)
}

func addAuthColumns(ctx context.Context, tx *sql.Tx) error {
	return execAll(ctx, tx,
		`ALTER TABLE "users" ADD COLUMN "password_hash" varchar(255) NOT NULL DEFAULT ''`,
		`ALTER TABLE "sessions" ADD COLUMN "session_token" varchar(255) NOT NULL DEFAULT ''`,
		`ALTER TABLE "sessions" ADD COLUMN "csrf_token" varchar(255) NOT NULL DEFAULT ''`,
		`CREATE UNIQUE INDEX IF NOT EXISTS "idx_sessions_session_token" ON "sessions" ("session_token")`,
	)
}

func addSessionLastRotatedAt(ctx context.Context, tx *sql.Tx) error {
	return execAll(ctx, tx,
		`ALTER TABLE "sessions" ADD COLUMN "last_rotated_at" timestamp_text NOT NULL DEFAULT (CURRENT_TIMESTAMP)`,
	)
}

func createPullRequests(ctx context.Context, tx *sql.Tx) error {
	return execAll(ctx, tx,
		`CREATE TABLE IF NOT EXISTS "pull_requests" (
			"id" varchar(36) NOT NULL PRIMARY KEY,
			"repository_id" varchar(36) NOT NULL,
			"author_id" varchar(36) NOT NULL,
			"title" varchar(255) NOT NULL,
			"description" text NOT NULL,
			"state" varchar(20) NOT NULL,
			"source_branch" varchar(255) NOT NULL,
			"target_branch" varchar(255) NOT NULL,
			"created_at" timestamp_text NOT NULL,
			"updated_at" timestamp_text NOT NULL,
			FOREIGN KEY ("repository_id") REFERENCES "repositories" ("id") ON DELETE CASCADE,
			FOREIGN KEY ("author_id") REFERENCES "users" ("id") ON DELETE RESTRICT
		)`,
		`CREATE INDEX IF NOT EXISTS "idx_pull_requests_repository_state" ON "pull_requests" ("repository_id", "state")`,
		`CREATE INDEX IF NOT EXISTS "idx_pull_requests_created_at" ON "pull_requests" ("created_at")`,
	)
}

func addLoreIdentityToRepositories(ctx context.Context, tx *sql.Tx) error {
	if err := execAll(ctx, tx,
		`ALTER TABLE "repositories" ADD COLUMN "lore_repository_id" text NULL`,
		`ALTER TABLE "repositories" ADD COLUMN "provisioning_state" text NOT NULL DEFAULT 'failed'`,
		`ALTER TABLE "repositories" ADD COLUMN "lore_remote_name" text NOT NULL DEFAULT ''`,
	); err != nil {
		return err
	}

	rows, err := tx.QueryContext(ctx, `SELECT "id", "storage_id" FROM "repositories" WHERE "lore_remote_name" = ''`)
	if err != nil {
		return err
	}
	type repository struct {
		id        string
		storageID string
	}
	var repositories []repository
	for rows.Next() {
		var r repository
		if err := rows.Scan(&r.id, &r.storageID); err != nil {
			rows.Close()
			return err
		}
		repositories = append(repositories, r)
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if err := rows.Err(); err != nil {
		return err
	}

	for _, r := range repositories {
		if _, err := tx.ExecContext(
			ctx,
			`UPDATE "repositories" SET "lore_remote_name" = ? WHERE "id" = ?`,
			"sl-"+r.storageID,
			r.id,
		); err != nil {
			return err
		}
	}

	return execAll(ctx, tx,
		`CREATE UNIQUE INDEX IF NOT EXISTS "idx_repositories_lore_remote_name" ON "repositories" ("lore_remote_name")`,
	)
}

func addOwnerIDToRepositories(ctx context.Context, tx *sql.Tx) error {
	if _, err := tx.ExecContext(ctx, `ALTER TABLE "repositories" ADD COLUMN "owner_id" varchar(36) NULL`); err != nil {
		return err
	}

	rows, err := tx.QueryContext(ctx, `SELECT "id", "lore_remote_name" FROM "repositories" WHERE "owner_id" IS NULL`)
	if err != nil {
		return err
	}
	type repository struct {
		id         string
		remoteName string
	}
	var repositories []repository
	for rows.Next() {
		var r repository
		if err := rows.Scan(&r.id, &r.remoteName); err != nil {
			rows.Close()
			return err
		}
		repositories = append(repositories, r)
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if err := rows.Err(); err != nil {
		return err
	}

	for _, r := range repositories {
		username, _, ok := splitRemoteName(r.remoteName)
		if !ok {
			return fmt.Errorf(
				"cannot backfill owner_id for repository %s: lore_remote_name %q is not username/reponame",
				r.id,
				r.remoteName,
			)
		}
		if strings.HasPrefix(username, "sl-") {
			return fmt.Errorf(
				"cannot backfill owner_id for repository %s: malformed lore_remote_name %q",
				r.id,
				r.remoteName,
			)
		}

		var userID string
		err := tx.QueryRowContext(
			ctx,
			`SELECT "id" FROM "users" WHERE "username" = ?`,
			username,
		).Scan(&userID)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			return fmt.Errorf(
				"cannot backfill owner_id for repository %s: no user found with username %q (extracted from lore_remote_name %q)",
				r.id,
				username,
				r.remoteName,
			)
		case err != nil:
			return err
		}

		if _, err := tx.ExecContext(
			ctx,
			`UPDATE "repositories" SET "owner_id" = ? WHERE "id" = ?`,
			userID,
			r.id,
		); err != nil {
			return err
		}
	}

	return rebuildRepositories(ctx, tx)
}

func splitRemoteName(remoteName string) (username, repositoryName string, ok bool) {
	username, repositoryName, ok = strings.Cut(remoteName, "/")
	if !ok || username == "" || repositoryName == "" || strings.Contains(repositoryName, "/") {
		return "", "", false
	}
	return username, repositoryName, true
}

func rebuildRepositories(ctx context.Context, tx *sql.Tx) error {
	if err := execAll(ctx, tx,
		`CREATE TABLE "repositories__new" (
			"id" varchar(36) NOT NULL PRIMARY KEY,
			"project_id" varchar(36) NOT NULL,
			"storage_id" varchar(36) NOT NULL,
			"owner_id" varchar(36) NOT NULL,
			"slug" varchar(255) NOT NULL,
			"visibility" varchar(32) NOT NULL,
			"lore_repository_id" text NULL,
			"lore_remote_name" text NOT NULL,
			"provisioning_state" text NOT NULL,
			"created_at" timestamp_text NOT NULL,
			FOREIGN KEY ("project_id") REFERENCES "projects" ("id") ON DELETE CASCADE
		)`,
		`INSERT INTO "repositories__new" (
			"id", "project_id", "storage_id", "owner_id", "slug", "visibility",
			"lore_repository_id", "lore_remote_name", "provisioning_state", "created_at"
		)
		SELECT
			"id", "project_id", "storage_id", "owner_id", "slug", "visibility",
			"lore_repository_id", "lore_remote_name", "provisioning_state", "created_at"
		FROM "repositories"`,
		`DROP TABLE "repositories"`,
		`ALTER TABLE "repositories__new" RENAME TO "repositories"`,
	); err != nil {
		return err
	}

	return execAll(ctx, tx,
		`CREATE UNIQUE INDEX "idx_repositories_project_slug" ON "repositories" ("project_id", "slug")`,
		`CREATE UNIQUE INDEX "idx_repositories_storage_id" ON "repositories" ("storage_id")`,
		`CREATE UNIQUE INDEX "idx_repositories_lore_remote_name" ON "repositories" ("lore_remote_name")`,
	)
}

func createRepositoryCollaborators(ctx context.Context, tx *sql.Tx) error {
	return execAll(ctx, tx,
		`CREATE TABLE IF NOT EXISTS "repository_collaborators" (
			"id" varchar(36) NOT NULL PRIMARY KEY,
			"repository_id" varchar(36) NOT NULL,
			"user_id" varchar(36) NOT NULL,
			"role" varchar(32) NOT NULL,
			"created_at" timestamp_text NOT NULL,
			FOREIGN KEY ("repository_id") REFERENCES "repositories" ("id") ON DELETE CASCADE,
			FOREIGN KEY ("user_id") REFERENCES "users" ("id") ON DELETE CASCADE
		)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS "idx_collaborators_repository_user" ON "repository_collaborators" ("repository_id", "user_id")`,
	)
}

func createLoreTokens(ctx context.Context, tx *sql.Tx) error {
	return execAll(ctx, tx,
		`CREATE TABLE IF NOT EXISTS "lore_tokens" (
			"id" varchar(36) NOT NULL PRIMARY KEY,
			"user_id" varchar(36) NOT NULL,
			"name" varchar(255) NOT NULL,
			"jti" varchar(36) NOT NULL,
			"scopes" varchar(32) NOT NULL,
			"created_at" timestamp_text NOT NULL,
			"expires_at" timestamp_text NOT NULL,
			"revoked_at" timestamp_text NULL,
			"last_used_at" timestamp_text NULL,
			FOREIGN KEY ("user_id") REFERENCES "users" ("id") ON DELETE CASCADE
		)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS "idx_lore_tokens_jti" ON "lore_tokens" ("jti")`,
		`CREATE INDEX IF NOT EXISTS "idx_lore_tokens_user_created" ON "lore_tokens" ("user_id", "created_at")`,
	)
}
