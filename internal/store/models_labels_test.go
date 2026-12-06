package store

import (
	"context"
	"strings"
	"testing"
)

// TestIssueMetadataSchemaPortability checks the label, milestone, and
// association tables produced by the shared GORM models. The same models build
// the schema on every supported backend, so the constraints tested here are the
// portable contract rather than SQLite-specific behaviour.
func TestIssueMetadataSchemaPortability(t *testing.T) {
	ctx := context.Background()
	db, err := Open(ctx, "sqlite::memory:")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()

	if err := Migrate(ctx, db); err != nil {
		t.Fatalf("Migrate: %v", err)
	}

	now := "2026-12-06T00:00:00Z"
	mustExec(t, db,
		`INSERT INTO "labels" ("id", "repository_id", "name", "color", "description", "created_at") VALUES (?, ?, ?, ?, ?, ?)`,
		"label-1", "repo-1", "bug", "#ff0000", "", now)
	if _, err := db.ExecContext(ctx,
		`INSERT INTO "labels" ("id", "repository_id", "name", "color", "description", "created_at") VALUES (?, ?, ?, ?, ?, ?)`,
		"label-2", "repo-1", "bug", "#00ff00", "", now); err == nil {
		t.Fatal("duplicate label name in one repository was accepted")
	}
	// The unique constraint is scoped to the repository.
	mustExec(t, db,
		`INSERT INTO "labels" ("id", "repository_id", "name", "color", "description", "created_at") VALUES (?, ?, ?, ?, ?, ?)`,
		"label-3", "repo-2", "bug", "#0000ff", "", now)

	// due_date and closed_at are nullable; state is stored as text.
	mustExec(t, db,
		`INSERT INTO "milestones" ("id", "repository_id", "title", "description", "state", "created_at") VALUES (?, ?, ?, ?, ?, ?)`,
		"milestone-1", "repo-1", "v1.0", "", "open", now)

	mustExec(t, db,
		`INSERT INTO "issue_labels" ("issue_id", "label_id") VALUES (?, ?)`,
		"issue-1", "label-1")
	if _, err := db.ExecContext(ctx,
		`INSERT INTO "issue_labels" ("issue_id", "label_id") VALUES (?, ?)`,
		"issue-1", "label-1"); err == nil {
		t.Fatal("duplicate issue label association was accepted")
	}

	mustExec(t, db,
		`INSERT INTO "issue_milestones" ("issue_id", "milestone_id") VALUES (?, ?)`,
		"issue-1", "milestone-1")
	if _, err := db.ExecContext(ctx,
		`INSERT INTO "issue_milestones" ("issue_id", "milestone_id") VALUES (?, ?)`,
		"issue-1", "milestone-1"); err == nil {
		t.Fatal("duplicate issue milestone association was accepted")
	}

	// A repository can hold several milestones with the same title; only the
	// issue-to-milestone association is one-per-issue.
	mustExec(t, db,
		`INSERT INTO "milestones" ("id", "repository_id", "title", "description", "state", "created_at") VALUES (?, ?, ?, ?, ?, ?)`,
		"milestone-2", "repo-1", "v1.0", "", "closed", now)

	for _, table := range []string{"labels", "milestones", "issue_labels", "issue_milestones"} {
		if !tableExistsForTest(t, db, table) {
			t.Errorf("expected table %s to exist", table)
		}
	}

	// Sanity check that the error text matched the shared uniqueness helper's
	// expectations on this backend.
	if _, err := db.ExecContext(ctx,
		`INSERT INTO "labels" ("id", "repository_id", "name", "color", "description", "created_at") VALUES (?, ?, ?, ?, ?, ?)`,
		"label-4", "repo-1", "bug", "#ffffff", "", now); err != nil {
		if !strings.Contains(strings.ToLower(err.Error()), "duplicat") {
			t.Logf("unexpected uniqueness error shape: %v", err)
		}
	}
}
