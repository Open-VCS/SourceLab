package store

import (
	"errors"
	"path/filepath"
	"testing"

	"gorm.io/gorm"
)

func TestRepositoryWorkNumbersUpgradeSQLite(t *testing.T) {
	db, err := Open(t.Context(), "sqlite://"+filepath.Join(t.TempDir(), "numbers.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	migrate := func() {
		t.Helper()
		if err := Migrate(t.Context(), db); err != nil {
			t.Fatal(err)
		}
	}
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(query, args...); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
	}
	migrate()
	// Recreate the relevant historical columns using the actual table/index
	// definitions, then populate them before running the production migration.
	for _, statement := range []string{
		"DROP INDEX uq_issue_work_number", "DROP INDEX uq_pull_request_work_number",
		"ALTER TABLE issues DROP COLUMN work_number", "ALTER TABLE pull_requests DROP COLUMN work_number",
		"ALTER TABLE repositories DROP COLUMN last_issue_number", "ALTER TABLE repositories DROP COLUMN last_pull_request_number",
	} {
		exec(statement)
	}
	for _, id := range []string{"repo-a", "repo-b"} {
		exec(`INSERT INTO repositories (id,project_id,storage_id,owner_id,slug,visibility,lore_remote_name,provisioning_state,created_at)
			VALUES (?, 'project', ?, 'owner', ?, 'private', ?, 'active', '2026-12-01T00:00:00Z')`, id, id, id, id)
	}
	addIssue := func(id, repo, created string) {
		t.Helper()
		exec(`INSERT INTO issues (id,repository_id,author_id,title,body,state,created_at)
			VALUES (?,?, 'owner', 'Issue title', 'Original issue body', 'open', ?)`, id, repo, created)
	}
	addPull := func(id, repo, created string) {
		t.Helper()
		exec(`INSERT INTO pull_requests (id,repository_id,author_id,title,description,state,source_branch,target_branch,created_at,updated_at)
			VALUES (?,?, 'owner', 'Pull title', 'Original pull description', 'closed', 'topic','main',?,?)`, id, repo, created, created)
	}
	// Raw RFC3339 ordering would put the fractional second before whole Z.
	addIssue("issue-frac", "repo-a", "2026-12-01T12:00:00.01Z")
	addIssue("issue-whole-b", "repo-a", "2026-12-01T12:00:00Z")
	addIssue("issue-whole-a", "repo-a", "2026-12-01T13:00:00+01:00")
	addIssue("issue-malformed", "repo-a", "2020-legacy-value")
	addIssue("issue-other", "repo-b", "2026-12-01T12:00:00Z")
	addPull("pull-b", "repo-a", "2026-12-01T12:00:00Z")
	addPull("pull-a", "repo-a", "2026-12-01T12:00:00Z")
	addPull("pull-other", "repo-b", "2026-12-01T12:00:00Z")
	exec(`INSERT INTO issue_comments (id,issue_id,author_id,body,created_at)
		VALUES ('comment','issue-whole-a','owner','Original comment','2026-12-01T13:00:00Z')`)

	assertStored := func(table, id string, wanted int64) {
		t.Helper()
		var number int64
		if err := db.QueryRow("SELECT work_number FROM "+table+" WHERE id=?", id).Scan(&number); err != nil || number != wanted {
			t.Fatalf("%s %s number=%d, wanted %d: %v", table, id, number, wanted, err)
		}
	}
	for range 2 {
		migrate()
		assertStored("issues", "issue-whole-a", 1)
		assertStored("issues", "issue-whole-b", 2)
		assertStored("issues", "issue-frac", 3)
		assertStored("issues", "issue-malformed", 4)
		assertStored("issues", "issue-other", 1)
		assertStored("pull_requests", "pull-a", 1)
		assertStored("pull_requests", "pull-b", 2)
		assertStored("pull_requests", "pull-other", 1)
	}
	var contents, comment string
	if err := db.QueryRow(`SELECT i.body,c.body FROM issues i JOIN issue_comments c ON c.issue_id=i.id WHERE i.id='issue-whole-a'`).
		Scan(&contents, &comment); err != nil || contents != "Original issue body" || comment != "Original comment" {
		t.Fatalf("original issue or comment changed: %q, %q, %v", contents, comment, err)
	}
	if _, err := db.Exec("UPDATE issues SET work_number=1 WHERE id='issue-whole-b'"); err == nil {
		t.Fatal("duplicate repository issue number was accepted")
	}
	if _, err := db.Exec("UPDATE pull_requests SET work_number=1 WHERE id='pull-b'"); err == nil {
		t.Fatal("duplicate repository pull request number was accepted")
	}
	// Even the highest used numbers remain retired after hard deletion.
	exec("DELETE FROM issues WHERE id='issue-malformed'")
	exec("DELETE FROM pull_requests WHERE id='pull-b'")
	migrate()
	orm, err := OpenGORMFromDB(db)
	if err != nil {
		t.Fatal(err)
	}
	refused := errors.New("simulated rejected creation")
	for _, tc := range []struct {
		kind RepositoryWorkKind
		want int64
	}{{IssueNumber, 5}, {PullRequestNumber, 3}} {
		for _, rollback := range []bool{true, false} {
			err := orm.Transaction(func(tx *gorm.DB) error {
				number, err := ReserveRepositoryWorkNumber(tx, "repo-a", tc.kind)
				if err != nil || number != tc.want {
					t.Fatalf("reserve after deleting highest number=%d, wanted %d: %v", number, tc.want, err)
				}
				if rollback {
					return refused
				}
				return nil
			})
			if rollback && !errors.Is(err, refused) || !rollback && err != nil {
				t.Fatal(err)
			}
		}
	}
}
