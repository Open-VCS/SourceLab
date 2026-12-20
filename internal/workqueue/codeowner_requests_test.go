package workqueue_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/workqueue"
	"github.com/google/uuid"
)

func TestCodeOwnerReviewBatchChecksPinsEligibilityAndAtomicAudit(t *testing.T) {
	db, mux := newFixture(t)
	repository(t, db, "repo", "project", "owner", "private", "active", true, true)
	addUser := func(username string, role string) string {
		t.Helper()
		id := uuid.NewString()
		execute(t, db, "INSERT INTO users (id, username, email, created_at) VALUES (?, ?, ?, ?)", id, username, username+"@example.test", createdAt)
		if role != "" {
			execute(t, db, "INSERT INTO repository_collaborators (id, repository_id, user_id, role, created_at) VALUES (?, 'repo', ?, ?, ?)",
				uuid.NewString(), id, role, createdAt)
		}
		return id
	}
	first := addUser("engine", "read")
	second := addUser("docs", "read")
	ordinary := addUser("not-code-owner", "read")
	author := addUser("author", "write")
	unqualified := addUser("other-project", "")
	writer := addUser("maintainer", "write")
	base, head := strings.Repeat("a", 64), strings.Repeat("b", 64)
	pull(t, db, "pr", "repo", "open", author)
	execute(t, db, "UPDATE pull_requests SET base_revision=?, head_revision=? WHERE id='pr'", base, head)
	var afterMatch func()
	calls := 0
	user := func(r *http.Request) (string, error) { return r.Header.Get("X-Test-User"), nil }
	workqueue.RegisterCodeOwnerSuggestions(mux, db, user, func(_ context.Context, actor, repo, target, source string) ([]string, bool, error) {
		calls++
		if (actor != "owner" && actor != writer) || repo != "repo" || target != base || source != head {
			t.Fatalf("unexpected actor, repository or comparison: %s %s %s %s", actor, repo, target, source)
		}
		if afterMatch != nil {
			afterMatch()
		}
		return []string{"engine", "docs", "author", "other-project"}, true, nil
	}, nil)
	submit := func(actor, source string, ids ...string) (int, string) {
		t.Helper()
		body, err := json.Marshal(map[string]any{"base_revision": base, "head_revision": source, "reviewer_ids": ids})
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, "/api/v1/user/work/pulls/pr/people/code-owner-requests", bytes.NewReader(body))
		req.Header.Set("X-Test-User", actor)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec.Code, rec.Body.String()
	}
	check := func(code, added int, actor, source string, selected ...string) {
		t.Helper()
		got, body := submit(actor, source, selected...)
		if got != code {
			t.Fatalf("got %d %s; want %d", got, body, code)
		}
		if code == http.StatusOK {
			var result struct{ Added int }
			if err := json.Unmarshal([]byte(body), &result); err != nil || result.Added != added {
				t.Fatalf("response did not report %d new requests: %s (%v)", added, body, err)
			}
		}
	}
	count := func(people, events int) {
		t.Helper()
		var assigned, audited int
		if err := db.QueryRow("SELECT COUNT(*) FROM pull_request_people WHERE pull_request_id='pr'").Scan(&assigned); err != nil {
			t.Fatal(err)
		}
		if err := db.QueryRow("SELECT COUNT(*) FROM repository_audit_events WHERE action='request_code_owner_review'").Scan(&audited); err != nil {
			t.Fatal(err)
		}
		if assigned != people || audited != events {
			t.Fatalf("assignments/audits %d/%d; expected %d/%d", assigned, audited, people, events)
		}
	}

	check(401, 0, "", head, first)
	check(404, 0, unqualified, head, first)
	check(403, 0, first, head, first)
	check(400, 0, "owner", head, first, first)
	check(400, 0, "owner", head)
	check(409, 0, "owner", strings.Repeat("c", 64), first, second)
	if calls != 0 {
		t.Fatalf("invalid or denied requests reached pinned read %d times", calls)
	}

	get := "pulls/pr/people/code-owner-suggestions?" + url.Values{"base_revision": {base}, "head_revision": {head}}.Encode()
	rec := request(mux, "owner", get)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), first) || !strings.Contains(rec.Body.String(), second) ||
		strings.Contains(rec.Body.String(), author) || strings.Contains(rec.Body.String(), unqualified) {
		t.Fatalf("suggestions did not match readable independent owners: %d %s", rec.Code, rec.Body)
	}
	count(0, 0)
	for _, forbidden := range []string{ordinary, author, unqualified} {
		check(409, 0, "owner", head, first, forbidden)
	}

	afterMatch = func() {
		execute(t, db, "UPDATE pull_requests SET head_revision=? WHERE id='pr'", strings.Repeat("c", 64))
	}
	check(409, 0, "owner", head, first, second)
	execute(t, db, "UPDATE pull_requests SET head_revision=? WHERE id='pr'", head)
	afterMatch = func() {
		execute(t, db, "DELETE FROM repository_collaborators WHERE user_id=?", writer)
	}
	check(404, 0, writer, head, first, second)
	afterMatch = func() {
		execute(t, db, "UPDATE users SET suspended=TRUE WHERE id=?", second)
	}
	check(409, 0, "owner", head, first, second)
	execute(t, db, "UPDATE users SET suspended=FALSE WHERE id=?", second)
	afterMatch = nil
	execute(t, db, "UPDATE repositories SET archived=TRUE WHERE id='repo'")
	check(403, 0, "owner", head, first, second)
	execute(t, db, "UPDATE repositories SET archived=FALSE WHERE id='repo'")
	count(0, 0)

	// A failing second audit insertion must roll back both assignments and
	// the already inserted first audit record, not leave a partial request.
	execute(t, db, `CREATE TRIGGER fail_second_owner_audit BEFORE INSERT ON repository_audit_events
		WHEN NEW.action='request_code_owner_review' AND EXISTS (SELECT 1 FROM repository_audit_events WHERE action=NEW.action)
		BEGIN SELECT RAISE(ABORT, 'fixture audit unavailable'); END`)
	check(500, 0, "owner", head, first, second)
	count(0, 0)
	execute(t, db, "DROP TRIGGER fail_second_owner_audit")

	check(200, 2, "owner", head, first, second)
	count(2, 2)
	var requested string
	if err := db.QueryRow("SELECT requested_at FROM pull_request_people WHERE pull_request_id='pr' AND user_id=?", first).Scan(&requested); err != nil {
		t.Fatal(err)
	}
	check(200, 0, "owner", head, first, second)
	count(2, 2)
	var retried string
	if err := db.QueryRow("SELECT requested_at FROM pull_request_people WHERE pull_request_id='pr' AND user_id=?", first).Scan(&retried); err != nil || retried != requested {
		t.Fatalf("retry changed requested timestamp %q to %q: %v", requested, retried, err)
	}
	for _, reviewer := range []string{first, second} {
		page := listResult(t, request(mux, reviewer, "items?filter=review_requested"))
		if len(page.Items) != 1 || page.Items[0].ID != "pr" {
			t.Fatalf("review did not enter normal work queue: %+v", page)
		}
	}
}
