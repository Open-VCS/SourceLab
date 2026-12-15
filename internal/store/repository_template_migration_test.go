package store

import (
	"testing"
)

func TestRepositoryCreationSchemaPreservesOriginalReceipts(t *testing.T) {
	ctx := t.Context()
	db, err := Open(ctx, "sqlite::memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	for _, column := range []string{"template_binding", "issues_enabled"} {
		if _, err := db.ExecContext(ctx, "ALTER TABLE repository_creations DROP COLUMN "+column); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO repository_creations
		(repository_id,project_id,slug,owner_id,storage_id,lore_id,remote_name,lease_id,lease_until,initial_files,initial_revision,visibility)
		VALUES ('legacy','project','starter','user','storage','native','owner/starter','lease',10,'original','revision','private')`); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := Migrate(ctx, db); err != nil {
			t.Fatal(err)
		}
	}
	var original, revision, visibility, lease string
	var binding *string
	var issues *bool
	if err := db.QueryRowContext(ctx, "SELECT initial_files,initial_revision,visibility,lease_id,template_binding,issues_enabled FROM repository_creations WHERE repository_id='legacy'").
		Scan(&original, &revision, &visibility, &lease, &binding, &issues); err != nil {
		t.Fatal(err)
	}
	if original != "original" || revision != "revision" || visibility != "private" || lease != "lease" || binding != nil || issues != nil {
		t.Fatal("creation schema migration changed an existing initialization receipt")
	}
}
