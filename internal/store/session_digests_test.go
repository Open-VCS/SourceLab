package store

import (
	"context"
	"strings"
	"testing"
)

func TestSessionDigestMigrationRollsBackBeforeAnyPartialChange(t *testing.T) {
	ctx := context.Background()
	db, err := Open(ctx, "sqlite::memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	rawOne, rawTwo, csrf := strings.Repeat("A", 43), strings.Repeat("B", 42)+"A", strings.Repeat("C", 42)+"A"
	for i, row := range []string{rawOne, rawTwo} {
		if _, err := db.Exec(`INSERT INTO sessions (id,user_id,session_token,csrf_token,created_at,expires_at,last_rotated_at) VALUES (?, 'test-only', ?, ?, '', '', '')`,
			i+1, row, csrf); err != nil {
			t.Fatal("could not seed disposable legacy sessions")
		}
	}
	if _, err := db.Exec(`CREATE TRIGGER rollback_test BEFORE UPDATE OF session_token ON sessions
		WHEN OLD.id = '2' BEGIN SELECT RAISE(ABORT, 'test-only internal driver detail'); END`); err != nil {
		t.Fatal(err)
	}
	err = migrateSessionDigests(ctx, db, DialectSQLite)
	if err == nil || err.Error() != "store: save web session credential digests" {
		t.Fatal("expected a safe failure message")
	}
	var same int
	if err := db.QueryRow(`SELECT COUNT(*) FROM sessions WHERE session_token IN (?, ?) AND csrf_token = ?`, rawOne, rawTwo, csrf).
		Scan(&same); err != nil || same != 2 {
		t.Fatal("failed migration partially committed")
	}
}
