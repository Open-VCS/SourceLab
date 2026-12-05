package repoapi

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
)

func TestCleanupIncompleteRepositories(t *testing.T) {
	db := newTestDB(t)
	seed := seedBase(t, db)
	activeID, activeStorage := insertRepositoryWithSlug(t, db, seed, "active-repo", "public")
	failedID, failedStorage := insertRepositoryWithSlug(t, db, seed, "failed-repo", "public")
	provisioningID, provisioningStorage := insertRepositoryWithSlug(t, db, seed, "pending-repo", "private")
	if _, err := db.Exec(`UPDATE repositories SET provisioning_state = 'failed' WHERE id = ?`, failedID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE repositories SET provisioning_state = 'provisioning' WHERE id = ?`, provisioningID); err != nil {
		t.Fatal(err)
	}

	root := t.TempDir()
	for _, storageID := range []string{activeStorage, failedStorage, provisioningStorage} {
		if err := os.MkdirAll(filepath.Join(root, storageID), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`INSERT INTO repository_collaborators (id, repository_id, user_id, role, created_at)
		VALUES (?, ?, ?, 'read', ?)`, uuid.NewString(), failedID, seed.OutsiderID, nowTimestamp()); err != nil {
		t.Fatal(err)
	}

	removed, err := CleanupIncompleteRepositories(context.Background(), db, root)
	if err != nil {
		t.Fatalf("CleanupIncompleteRepositories: %v", err)
	}
	if removed != 2 {
		t.Fatalf("removed = %d, want 2", removed)
	}

	var count int
	for _, query := range []struct {
		sql string
		arg string
	}{
		{`SELECT COUNT(*) FROM repositories WHERE id = ?`, failedID},
		{`SELECT COUNT(*) FROM repositories WHERE id = ?`, provisioningID},
		{`SELECT COUNT(*) FROM repository_collaborators WHERE repository_id = ?`, failedID},
		{`SELECT COUNT(*) FROM repositories WHERE id = ?`, activeID},
	} {
		if err := db.QueryRow(query.sql, query.arg).Scan(&count); err != nil {
			t.Fatal(err)
		}
		want := 0
		if query.arg == activeID {
			want = 1
		}
		if count != want {
			t.Fatalf("%q for %s = %d, want %d", query.sql, query.arg, count, want)
		}
	}
	for _, storageID := range []string{failedStorage, provisioningStorage} {
		if _, err := os.Stat(filepath.Join(root, storageID)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("incomplete workspace %s still exists: %v", storageID, err)
		}
	}
	if _, err := os.Stat(filepath.Join(root, activeStorage)); err != nil {
		t.Fatalf("active workspace removed: %v", err)
	}
}
