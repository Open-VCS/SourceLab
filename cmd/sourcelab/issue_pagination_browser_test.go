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
	web := os.Getenv("SOURCELAB_TEST_ISSUE_PAGINATION_WEB")
	script := os.Getenv("SOURCELAB_TEST_ISSUE_PAGINATION_BROWSER")
	if web == "" || script == "" {
		t.Skip("requires built frontend and the issue pagination browser script")
	}
	srv, _, db := serveWebPolicyFixture(t, web)
	owner := newSessionClient(t, srv.URL).register(t, "issue-owner", "issues@example.test", "disposable-issue-fixture-password")
	team, project, repo, secondRepo := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	start := time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC)
	seed := func(query string, args ...any) {
		t.Helper()
		if _, err := db.ExecContext(t.Context(), query, args...); err != nil {
			t.Fatal(err)
		}
	}
	now := start.Format(time.RFC3339Nano)
	seed(`INSERT INTO teams (id, slug, name, created_at) VALUES (?, 'issue-team', 'Issue Team', ?)`, team, now)
	seed(`INSERT INTO memberships (id, team_id, user_id, role, created_at) VALUES (?, ?, ?, 'owner', ?)`, uuid.NewString(), team, owner, now)
	seed(`INSERT INTO projects (id, team_id, slug, name, created_at) VALUES (?, ?, 'issue-project', 'Issue Project', ?)`, project, team, now)
	seed(`INSERT INTO repositories (id, project_id, storage_id, owner_id, slug, visibility, lore_remote_name, provisioning_state, issues_enabled, created_at)
VALUES (?, ?, ?, ?, 'issue-shelf', 'public', 'issue-owner/issue-shelf', 'active', true, ?)`, repo, project, uuid.NewString(), owner, now)
	seed(`INSERT INTO repositories (id, project_id, storage_id, owner_id, slug, visibility, lore_remote_name, provisioning_state, issues_enabled, created_at)
VALUES (?, ?, ?, ?, 'private-board', 'private', 'issue-owner/private-board', 'active', true, ?)`, secondRepo, project, uuid.NewString(), owner, now)
	privateIssue := uuid.NewString()
	seed(`INSERT INTO issues (id, repository_id, author_id, title, body, state, created_at)
VALUES (?, ?, ?, 'Private team board issue', '', 'open', ?)`, privateIssue, secondRepo, owner, now)
	seed(`INSERT INTO issue_board_cards (repository_id, issue_id, lane, position) VALUES (?, ?, 'in_progress', 1)`, secondRepo, privateIssue)
	pull := func(title, description, state, created string) {
		seed(`INSERT INTO pull_requests (id,repository_id,author_id,title,description,state,source_branch,target_branch,created_at,updated_at)
VALUES (?,?,?,?,?,?,'feature','main',?,?)`, uuid.NewString(), repo, owner, title, description, state, created, created)
	}
	pull("Older change", "Renderer %_! +&", "open", now)
	pull("Merged change", "Renderer %_! +&", "merged", now)
	pull("Unrelated change", "Renderer XYZ! +&", "closed", now)
	seed(`INSERT INTO pull_requests (id,repository_id,author_id,title,description,state,source_branch,target_branch,created_at,updated_at)
VALUES (?,?,?,?,?,'open','feature','main',?,?)`, uuid.NewString(), secondRepo, owner, "Private render change", "Renderer %_! +&", now, now)
	for i := 1; i <= 27; i++ {
		created := start.Add(time.Duration(i) * time.Minute).Format(time.RFC3339Nano)
		pull(fmt.Sprintf("Pull specimen %02d", i), "", "open", created)
		seed(`INSERT INTO issues (id, repository_id, author_id, title, body, state, created_at)
VALUES (?, ?, ?, ?, '', 'open', ?)`, uuid.NewString(), repo, owner, fmt.Sprintf("Issue specimen %02d", i), created)
	}

	out, err := exec.CommandContext(t.Context(), "node", script, srv.URL, team, privateIssue, secondRepo).CombinedOutput()
	if err != nil {
		t.Fatalf("real browser issue paging: %v\n%s", err, out)
	}
	t.Log(string(out))
}
