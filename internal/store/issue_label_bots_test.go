package store

import "testing"

func TestLabelBotAuditMigrationPreservesLegacyEvents(t *testing.T) {
	ctx := t.Context()
	db, err := Open(ctx, "sqlite::memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.ExecContext(ctx, `CREATE TABLE repository_audit_events (
		id VARCHAR(36) PRIMARY KEY, repository_id VARCHAR(36) NOT NULL,
		actor_id VARCHAR(36) NOT NULL, action VARCHAR(40) NOT NULL, occurred_at VARCHAR(35) NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO repository_audit_events(id, repository_id, actor_id, action, occurred_at)
		VALUES('legacy-event','repo','legacy-actor','archive','2026-12-17T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := Migrate(ctx, db); err != nil {
			t.Fatal(err)
		}
	}
	var kind, actor, action string
	if err := db.QueryRowContext(ctx, `SELECT actor_kind, actor_id, action FROM repository_audit_events WHERE id='legacy-event'`).
		Scan(&kind, &actor, &action); err != nil || kind != "user" || actor != "legacy-actor" || action != "archive" {
		t.Fatalf("legacy record not preserved: kind=%q actor=%q action=%q, error=%v", kind, actor, action, err)
	}
}
