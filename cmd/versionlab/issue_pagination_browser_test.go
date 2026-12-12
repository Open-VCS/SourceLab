package main

import (
	"fmt"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestRepositoryIssuePaginationBrowser(t *testing.T) {
	web := os.Getenv("VERSIONLAB_TEST_ISSUE_PAGINATION_WEB")
	script := os.Getenv("VERSIONLAB_TEST_ISSUE_PAGINATION_BROWSER")
	if web == "" || script == "" {
		t.Skip("requires built frontend and the issue pagination browser script")
	}
	srv, _, db := serveWebPolicyFixture(t, web)
	owner := newSessionClient(t, srv.URL).register(t, "issue-owner", "issues@example.test", "disposable-issue-fixture-password")
	team, project, repo := uuid.NewString(), uuid.NewString(), uuid.NewString()
	start := time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC)
	seed := func(query string, args ...any) {
		t.Helper()
		if _, err := db.ExecContext(t.Context(), query, args...); err != nil {
			t.Fatal(err)
		}
	}
	now := start.Format(time.RFC3339Nano)
	seed(`INSERT INTO teams (id, slug, name, created_at) VALUES (?, 'issue-team', 'Issue Team', ?)`, team, now)
	seed(`INSERT INTO projects (id, team_id, slug, name, created_at) VALUES (?, ?, 'issue-project', 'Issue Project', ?)`, project, team, now)
	seed(`INSERT INTO repositories (id, project_id, storage_id, owner_id, slug, visibility, lore_remote_name, provisioning_state, issues_enabled, created_at)
VALUES (?, ?, ?, ?, 'issue-shelf', 'public', 'issue-owner/issue-shelf', 'active', true, ?)`, repo, project, uuid.NewString(), owner, now)
	for i := 1; i <= 27; i++ {
		created := start.Add(time.Duration(i) * time.Minute).Format(time.RFC3339Nano)
		seed(`INSERT INTO issues (id, repository_id, author_id, title, body, state, created_at)
VALUES (?, ?, ?, ?, '', 'open', ?)`, uuid.NewString(), repo, owner, fmt.Sprintf("Issue specimen %02d", i), created)
	}

	out, err := exec.CommandContext(t.Context(), "node", script, srv.URL).CombinedOutput()
	if err != nil {
		t.Fatalf("real browser issue paging: %v\n%s", err, out)
	}
	t.Log(string(out))
}
