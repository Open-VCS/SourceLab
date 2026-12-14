package repoapi

import (
	"strings"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/store"
	"github.com/google/uuid"
)

func TestCodeOwnerCoverageRequiresExactCurrentIndependentApprovals(t *testing.T) {
	db := newPullSettingsDB(t)
	seed := seedBase(t, db)
	repo, _ := insertActiveRepository(t, db, seed, "private")
	base, head := strings.Repeat("a", 64), strings.Repeat("b", 64)
	pull := seedChecklistPull(t, db, seed.OwnerID, repo, base, head, strings.Repeat("c", 32), strings.Repeat("d", 32))
	orm, err := store.OpenGORMFromDB(db)
	if err != nil {
		t.Fatal(err)
	}
	doc := uuid.NewString()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec("INSERT INTO users(id,username,email,password_hash,created_at) VALUES(?, 'docs-owner','docs@example.test','hash',?)", doc, nowTimestamp())
	for _, who := range []string{seed.OutsiderID, doc} {
		exec("INSERT INTO repository_collaborators(id,repository_id,user_id,role,created_at) VALUES(?,?,?,'read',?)", uuid.NewString(), repo, who, nowTimestamp())
	}
	vote := func(actor, rev, verdict, at string) {
		exec(`INSERT INTO pull_request_discussion(id,pull_request_id,author_id,body,kind,verdict,head_revision,occurred_at)
  VALUES(?,?,?,'Review','review',?,?,?)`, uuid.NewString(), pull, actor, verdict, rev, at)
	}
	groups := [][]string{{"outsider", "owner"}, {"docs-owner"}}
	check := func(basePin, headPin string, required [][]string, want bool) {
		t.Helper()
		got, err := pinnedOwnerApprovalCoverage(orm.WithContext(t.Context()), pull, repo, basePin, headPin, required)
		if err != nil || got != want {
			t.Fatalf("coverage got %v want %v: %v", got, want, err)
		}
	}
	vote(seed.OwnerID, head, "approve", "2026-12-14T00:01:00Z")
	vote(doc, head, "approve", "2026-12-14T00:01:00Z")
	check(base, head, groups, false)
	vote(seed.OutsiderID, base, "approve", "2026-12-14T00:02:00Z")
	check(base, head, groups, false)
	vote(seed.OutsiderID, head, "approve", "2026-12-14T00:03:00Z")
	check(base, head, groups, true)
	check(base, base, groups, false)
	check(base, base, nil, false)
	exec("UPDATE users SET suspended=TRUE WHERE id=?", doc)
	check(base, head, groups, false)
	exec("UPDATE users SET suspended=FALSE WHERE id=?", doc)
	check(base, head, groups, true)
	exec("DELETE FROM repository_collaborators WHERE repository_id=? AND user_id=?", repo, doc)
	check(base, head, groups, false)
	exec("INSERT INTO repository_collaborators(id,repository_id,user_id,role,created_at) VALUES(?,?,?,'read',?)", uuid.NewString(), repo, doc, nowTimestamp())
	vote(seed.OutsiderID, head, "request_changes", "2026-12-14T00:04:00Z")
	check(base, head, groups, false)
}
