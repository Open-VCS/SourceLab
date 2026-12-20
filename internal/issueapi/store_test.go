package issueapi

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	slstore "github.com/Open-VCS/SourceLab/internal/store"
	_ "github.com/glebarez/go-sqlite"
)

type issueTestSeed struct {
	orgID      string
	projectID  string
	repository string
}

func newIssueTestStore(t *testing.T) (*sqlStore, issueTestSeed) {
	t.Helper()
	db, err := sql.Open("sqlite", t.TempDir()+"/issueapi.db")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })

	for _, statement := range []string{
		`CREATE TABLE teams (id TEXT PRIMARY KEY, pause_new_issues BOOLEAN NOT NULL DEFAULT FALSE, slug TEXT NOT NULL, name TEXT NOT NULL, created_at TEXT NOT NULL)`,
		`CREATE TABLE users (
			id TEXT PRIMARY KEY, username TEXT NOT NULL, email TEXT NOT NULL,
			password_hash TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL, is_admin BOOLEAN NOT NULL DEFAULT FALSE, suspended BOOLEAN NOT NULL DEFAULT FALSE)`,
		`CREATE TABLE access_groups (id TEXT PRIMARY KEY, team_id TEXT)`,
		`CREATE TABLE access_group_members (access_group_id TEXT, membership_id TEXT)`,
		`CREATE TABLE access_group_repositories (access_group_id TEXT, repository_id TEXT, generation INTEGER)`,
		`CREATE TABLE projects (id TEXT PRIMARY KEY, team_id TEXT NOT NULL, slug TEXT NOT NULL, name TEXT NOT NULL, created_at TEXT NOT NULL)`,
		`CREATE TABLE memberships (id TEXT PRIMARY KEY, team_id TEXT NOT NULL, user_id TEXT NOT NULL, role TEXT NOT NULL, created_at TEXT NOT NULL)`,
		`CREATE TABLE repositories (
			last_issue_number INTEGER NOT NULL DEFAULT 0, last_pull_request_number INTEGER NOT NULL DEFAULT 0,
			id TEXT PRIMARY KEY, project_id TEXT NOT NULL, owner_id TEXT NOT NULL,
			slug TEXT NOT NULL, name TEXT NOT NULL, provisioning_state TEXT NOT NULL DEFAULT 'active', visibility TEXT NOT NULL DEFAULT 'private',
			issues_enabled INTEGER NOT NULL DEFAULT 1, pause_new_issues BOOLEAN NOT NULL DEFAULT FALSE, archived INTEGER NOT NULL DEFAULT 0, access_group_grant_generation INTEGER NOT NULL DEFAULT 0, created_at TEXT NOT NULL)`,
		`CREATE TABLE repository_collaborators (
			id TEXT PRIMARY KEY, repository_id TEXT NOT NULL, user_id TEXT NOT NULL,
			role TEXT NOT NULL, created_at TEXT NOT NULL,
			UNIQUE(repository_id, user_id))`,
		`CREATE TABLE issues (
			work_number INTEGER,
			id TEXT PRIMARY KEY, repository_id TEXT NOT NULL, author_id TEXT NOT NULL,
			title TEXT NOT NULL, body TEXT NOT NULL, state TEXT NOT NULL,
			created_at TEXT NOT NULL, closed_at TEXT NULL)`,
		`CREATE TABLE issue_boards (repository_id TEXT PRIMARY KEY, revision INTEGER NOT NULL DEFAULT 0)`,
		`CREATE TABLE issue_parents (child_id TEXT PRIMARY KEY, repository_id TEXT NOT NULL, parent_id TEXT NOT NULL)`,
		`CREATE TABLE issue_dependencies (repository_id TEXT NOT NULL, blocker_id TEXT NOT NULL, blocked_id TEXT NOT NULL, PRIMARY KEY(repository_id, blocker_id, blocked_id))`,
		`CREATE TABLE issue_duplicates (repository_id TEXT NOT NULL, duplicate_id TEXT NOT NULL, canonical_id TEXT NOT NULL, PRIMARY KEY(repository_id, duplicate_id))`,
		`CREATE TABLE issue_board_cards (repository_id TEXT NOT NULL, issue_id TEXT NOT NULL, lane TEXT NOT NULL, position INTEGER NOT NULL, PRIMARY KEY(repository_id,issue_id))`,
		`CREATE TABLE team_milestones(id TEXT PRIMARY KEY,team_id TEXT NOT NULL,title TEXT NOT NULL,state TEXT NOT NULL,revision INTEGER NOT NULL)`,
		`CREATE TABLE team_milestone_issues(milestone_id TEXT NOT NULL,repository_id TEXT NOT NULL,issue_id TEXT NOT NULL, PRIMARY KEY(milestone_id,issue_id))`,
		`CREATE TABLE team_project_boards (team_id TEXT PRIMARY KEY,revision INTEGER NOT NULL DEFAULT 0)`,
		`CREATE TABLE team_project_board_cards (team_id TEXT NOT NULL,issue_id TEXT NOT NULL,repository_id TEXT NOT NULL,lane TEXT NOT NULL,position INTEGER NOT NULL,PRIMARY KEY(team_id,issue_id))`,
		`CREATE TABLE issue_comments (
			id TEXT PRIMARY KEY, issue_id TEXT NOT NULL, author_id TEXT NOT NULL,
			body TEXT NOT NULL, created_at TEXT NOT NULL)`,
		`CREATE TABLE labels (
			id TEXT PRIMARY KEY, repository_id TEXT NOT NULL, name TEXT NOT NULL,
			color TEXT NOT NULL, description TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL, UNIQUE (repository_id, name))`,
		`CREATE TABLE milestones (
			id TEXT PRIMARY KEY, repository_id TEXT NOT NULL, title TEXT NOT NULL,
			description TEXT NOT NULL DEFAULT '', due_date TEXT NULL,
			state TEXT NOT NULL, created_at TEXT NOT NULL, closed_at TEXT NULL)`,
		`CREATE TABLE issue_labels (
			issue_id TEXT NOT NULL, label_id TEXT NOT NULL,
			PRIMARY KEY (issue_id, label_id))`,
		`CREATE TABLE issue_milestones (
			issue_id TEXT PRIMARY KEY, milestone_id TEXT NOT NULL)`,
		`CREATE TABLE issue_assignees (
			issue_id TEXT NOT NULL, user_id TEXT NOT NULL,
			PRIMARY KEY (issue_id, user_id))`,
		`CREATE TABLE pull_requests (
			work_number INTEGER,
			id TEXT PRIMARY KEY, repository_id TEXT NOT NULL, author_id TEXT NOT NULL,
			title TEXT NOT NULL, description TEXT NOT NULL, state TEXT NOT NULL,
			source_branch TEXT NOT NULL, target_branch TEXT NOT NULL,
			created_at TEXT NOT NULL, updated_at TEXT NOT NULL)`,
	} {
		if _, err := db.Exec(statement); err != nil {
			t.Fatalf("create schema: %v", err)
		}
	}

	seed := issueTestSeed{
		orgID:      "00000000-0000-4000-8000-000000000010",
		projectID:  "00000000-0000-4000-8000-000000000020",
		repository: "00000000-0000-4000-8000-000000000030",
	}
	now := storedTime(time.Now().UTC())
	statements := []struct {
		query string
		args  []any
	}{
		{`INSERT INTO teams (id, slug, name, created_at) VALUES (?, ?, ?, ?)`, []any{seed.orgID, "acme", "Acme", now}},
		{`INSERT INTO users (id, username, email, created_at) VALUES (?, ?, ?, ?)`, []any{"owner-1", "owner", "owner@example.com", now}},
		{`INSERT INTO users (id, username, email, created_at) VALUES (?, ?, ?, ?)`, []any{"repo-owner-1", "repo-owner", "repo-owner@example.com", now}},
		{`INSERT INTO projects (id, team_id, slug, name, created_at) VALUES (?, ?, ?, ?, ?)`, []any{seed.projectID, seed.orgID, "core", "Core", now}},
		{`INSERT INTO repositories (id, project_id, owner_id, slug, name, visibility, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`, []any{seed.repository, seed.projectID, "repo-owner-1", "repo", "Repo", "private", now}},
		{`INSERT INTO memberships (id, team_id, user_id, role, created_at) VALUES (?, ?, ?, ?, ?)`, []any{"m-owner", seed.orgID, "owner-1", "owner", now}},
		{`INSERT INTO memberships (id, team_id, user_id, role, created_at) VALUES (?, ?, ?, ?, ?)`, []any{"m-guest", seed.orgID, "guest-1", "guest", now}},
	}
	for _, statement := range statements {
		if _, err := db.Exec(statement.query, statement.args...); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	store := newSQLStore(db)
	if err := store.orm.AutoMigrate(&slstore.IssueFieldDefinition{}, &slstore.IssueFieldChoice{}, &slstore.IssueFieldValue{}, &slstore.RepositoryAuditEvent{}); err != nil {
		t.Fatal(err)
	}
	return store, seed
}

func TestSQLStoreAuthorization(t *testing.T) {
	ctx := context.Background()
	st, seed := newIssueTestStore(t)

	if err := st.authorizeRepository(ctx, seed.repository, "owner-1"); err != nil {
		t.Fatalf("authorizeRepository owner: %v", err)
	}
	if err := st.authorizeRepository(ctx, seed.repository, "outsider"); !errors.Is(err, errForbidden) {
		t.Fatalf("authorizeRepository outsider = %v, want forbidden", err)
	}
	if err := st.authorizeRepository(ctx, "missing", "owner-1"); !errors.Is(err, errNotFound) {
		t.Fatalf("authorizeRepository missing = %v, want not found", err)
	}
	if err := st.authorizeRepositoryPermission(ctx, seed.repository, "guest-1", permCreateIssue); !errors.Is(err, errForbidden) {
		t.Fatalf("guest create = %v, want forbidden", err)
	}
}

func insertIssueRepository(t *testing.T, st *sqlStore, seed issueTestSeed, id, visibility string) {
	t.Helper()
	if _, err := st.db.Exec(
		`INSERT INTO repositories (id, project_id, owner_id, slug, name, visibility, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		id, seed.projectID, "repo-owner-1", "repo-"+id[:8], "Repo", visibility, storedTime(time.Now().UTC()),
	); err != nil {
		t.Fatalf("insert repository: %v", err)
	}
}

func insertIssueCollaborator(t *testing.T, st *sqlStore, repositoryID, userID, role string) {
	t.Helper()
	if _, err := st.db.Exec(
		`INSERT INTO repository_collaborators (id, repository_id, user_id, role, created_at) VALUES (?, ?, ?, ?, ?)`,
		"collab-"+userID+"-"+repositoryID, repositoryID, userID, role, storedTime(time.Now().UTC()),
	); err != nil {
		t.Fatalf("insert collaborator: %v", err)
	}
}

func TestSQLStoreRepositoryGrantAuthorization(t *testing.T) {
	ctx := context.Background()
	st, seed := newIssueTestStore(t)
	privateRepo := seed.repository
	publicRepo := "00000000-0000-4000-8000-000000000040"
	insertIssueRepository(t, st, seed, publicRepo, "public")

	for user, role := range map[string]string{
		"reader-1": "read",
		"writer-1": "write",
		"admin-1":  "admin",
		"viewer-1": "viewer",
		"dev-1":    "developer",
		"maint-1":  "maintainer",
	} {
		insertIssueCollaborator(t, st, privateRepo, user, role)
	}

	checks := []struct {
		name     string
		repo     string
		user     string
		required permission
		want     error
	}{
		{"repository owner inherits org role", privateRepo, "repo-owner-1", permAdministerRepository, nil},
		{"teamNamespace owner remains valid", privateRepo, "owner-1", permAdministerRepository, nil},
		{"teamNamespace guest can view", privateRepo, "guest-1", permViewRepository, nil},
		{"teamNamespace guest cannot create", privateRepo, "guest-1", permCreateIssue, errForbidden},
		{"collaborator read can view", privateRepo, "reader-1", permViewRepository, nil},
		{"collaborator read cannot create", privateRepo, "reader-1", permCreateIssue, errForbidden},
		{"collaborator write can create", privateRepo, "writer-1", permCreateIssue, nil},
		{"collaborator write can comment", privateRepo, "writer-1", permCommentOnIssue, nil},
		{"collaborator write cannot administer", privateRepo, "writer-1", permAdministerRepository, errForbidden},
		{"collaborator admin can administer", privateRepo, "admin-1", permAdministerRepository, nil},
		{"viewer alias can view", privateRepo, "viewer-1", permViewRepository, nil},
		{"developer alias can create", privateRepo, "dev-1", permCreateIssue, nil},
		{"maintainer alias can administer", privateRepo, "maint-1", permAdministerRepository, nil},
		{"outsider cannot view private", privateRepo, "outsider", permViewRepository, errForbidden},
		{"outsider can view public", publicRepo, "outsider", permViewRepository, nil},
		{"outsider cannot create on public", publicRepo, "outsider", permCreateIssue, errForbidden},
		{"anonymous can view public", publicRepo, "", permViewRepository, nil},
		{"anonymous cannot create on public", publicRepo, "", permCreateIssue, errForbidden},
		{"anonymous private is concealed", privateRepo, "", permViewRepository, errNotFound},
		{"missing repository", "00000000-0000-4000-8000-00000000dead", "owner-1", permViewRepository, errNotFound},
	}
	for _, check := range checks {
		t.Run(check.name, func(t *testing.T) {
			err := st.authorizeRepositoryPermission(ctx, check.repo, check.user, check.required)
			if check.want == nil {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if !errors.Is(err, check.want) {
				t.Fatalf("error = %v, want %v", err, check.want)
			}
		})
	}

	// Issue point lookups use the same grant resolution.
	publicIssue, err := st.createIssue(ctx, publicRepo, "repo-owner-1", "Public issue", "Body", issueCreateOptions{})
	if err != nil {
		t.Fatalf("create public issue: %v", err)
	}
	if _, err := st.getIssue(ctx, publicIssue.ID, ""); err != nil {
		t.Fatalf("anonymous public issue read: %v", err)
	}
	privateIssue, err := st.createIssue(ctx, privateRepo, "repo-owner-1", "Private issue", "Body", issueCreateOptions{})
	if err != nil {
		t.Fatalf("create private issue: %v", err)
	}
	if _, err := st.getIssue(ctx, privateIssue.ID, ""); !errors.Is(err, errNotFound) {
		t.Fatalf("anonymous private issue read = %v, want not found", err)
	}
	if _, err := st.getIssue(ctx, privateIssue.ID, "reader-1"); err != nil {
		t.Fatalf("collaborator private issue read: %v", err)
	}

	comment, err := st.createComment(ctx, privateIssue.ID, "writer-1", "Body")
	if err != nil {
		t.Fatalf("create collaborator comment: %v", err)
	}
	if comment.AuthorUsername != "" {
		t.Fatalf("unknown author must not be represented by an ID: %+v", comment)
	}
	addExtensionUser(t, st, "writer-1", "writer")
	if read, err := st.getComment(ctx, comment.ID, "reader-1"); err != nil || read.AuthorUsername != "writer" {
		t.Fatalf("collaborator comment author: %+v, %v", read, err)
	}
	if _, err := st.updateComment(ctx, comment.ID, "writer-1", "Edited"); err != nil {
		t.Fatalf("collaborator edit own comment: %v", err)
	}
	if _, err := st.db.Exec(
		`DELETE FROM repository_collaborators WHERE repository_id = ? AND user_id = ?`,
		privateRepo, "writer-1",
	); err != nil {
		t.Fatal(err)
	}
	if _, err := st.updateComment(ctx, comment.ID, "writer-1", "After removal"); !errors.Is(err, errForbidden) {
		t.Fatalf("removed collaborator edit = %v, want forbidden", err)
	}
	if _, err := st.getComment(ctx, comment.ID, "writer-1"); !errors.Is(err, errForbidden) {
		t.Fatalf("removed collaborator read = %v, want forbidden", err)
	}
}

func TestSQLStoreRejectsIssueCreationWhenDisabled(t *testing.T) {
	ctx := context.Background()
	st, seed := newIssueTestStore(t)

	if _, err := st.db.Exec(`UPDATE repositories SET issues_enabled = 0 WHERE id = ?`, seed.repository); err != nil {
		t.Fatal(err)
	}
	if _, err := st.createIssue(ctx, seed.repository, "owner-1", "Title", "Body", issueCreateOptions{}); !errors.Is(err, errIssuesDisabled) {
		t.Fatalf("disabled create = %v, want errIssuesDisabled", err)
	}
	// Existing issues remain readable.
	if _, total, err := st.listRepositoryIssues(ctx, seed.repository, issueFilter{}, 10, 0); err != nil || total != 0 {
		t.Fatalf("list issues total=%d err=%v", total, err)
	}

	if _, err := st.db.Exec(`UPDATE repositories SET issues_enabled = 1 WHERE id = ?`, seed.repository); err != nil {
		t.Fatal(err)
	}
	if _, err := st.createIssue(ctx, seed.repository, "owner-1", "Title", "Body", issueCreateOptions{}); err != nil {
		t.Fatalf("enabled create = %v", err)
	}
}

func TestSQLStoreIssueLifecycle(t *testing.T) {
	ctx := context.Background()
	st, seed := newIssueTestStore(t)

	issue, err := st.createIssue(ctx, seed.repository, "owner-1", "Title", "Body", issueCreateOptions{})
	if err != nil {
		t.Fatalf("createIssue: %v", err)
	}
	if issue.State != "open" || issue.CreatedAt == "" || issue.UpdatedAt != issue.CreatedAt || issue.ClosedAt != nil {
		t.Fatalf("created issue = %+v", issue)
	}

	items, total, err := st.listRepositoryIssues(ctx, seed.repository, issueFilter{State: "open"}, 10, 0)
	if err != nil {
		t.Fatalf("listRepositoryIssues: %v", err)
	}
	if total != 1 || len(items) != 1 || items[0].ID != issue.ID {
		t.Fatalf("open issues = %+v total=%d", items, total)
	}
	if _, total, err := st.listRepositoryIssues(ctx, seed.repository, issueFilter{State: "closed"}, 10, 0); err != nil || total != 0 {
		t.Fatalf("closed issues total=%d err=%v", total, err)
	}

	if _, err := st.getIssue(ctx, issue.ID, "outsider"); !errors.Is(err, errForbidden) {
		t.Fatalf("getIssue outsider = %v, want forbidden", err)
	}

	closed, err := st.updateIssue(ctx, issue.ID, "owner-1", "Title", "Body", "closed")
	if err != nil {
		t.Fatalf("updateIssue: %v", err)
	}
	if closed.State != "closed" || closed.ClosedAt == nil {
		t.Fatalf("closed issue = %+v", closed)
	}

	reopened, err := st.reopenIssue(ctx, issue.ID, "owner-1")
	if err != nil {
		t.Fatalf("reopenIssue: %v", err)
	}
	if reopened.State != "open" || reopened.ClosedAt != nil {
		t.Fatalf("reopened issue = %+v", reopened)
	}

	userIssues, err := st.listUserIssues(ctx, "owner-1")
	if err != nil {
		t.Fatalf("listUserIssues: %v", err)
	}
	if len(userIssues) != 1 || userIssues[0].ID != issue.ID {
		t.Fatalf("user issues = %+v", userIssues)
	}

	if err := st.deleteIssue(ctx, issue.ID, "owner-1"); err != nil {
		t.Fatalf("deleteIssue: %v", err)
	}
	if _, err := st.getIssue(ctx, issue.ID, "owner-1"); !errors.Is(err, errNotFound) {
		t.Fatalf("getIssue after delete = %v, want not found", err)
	}
}

func TestSQLStoreCommentLifecycle(t *testing.T) {
	ctx := context.Background()
	st, seed := newIssueTestStore(t)

	issue, err := st.createIssue(ctx, seed.repository, "owner-1", "Title", "Body", issueCreateOptions{})
	if err != nil {
		t.Fatalf("createIssue: %v", err)
	}

	comment, err := st.createComment(ctx, issue.ID, "owner-1", "hello")
	if err != nil {
		t.Fatalf("createComment: %v", err)
	}
	if comment.Body != "hello" || comment.IssueID != issue.ID || comment.CreatedAt == "" || comment.AuthorUsername != "owner" {
		t.Fatalf("comment = %+v", comment)
	}

	comments, total, err := st.listIssueComments(ctx, issue.ID, 10, 0)
	if err != nil || total != 1 || len(comments) != 1 || comments[0].AuthorUsername != "owner" {
		t.Fatalf("listIssueComments total=%d items=%+v err=%v", total, comments, err)
	}

	if _, err := st.getComment(ctx, comment.ID, "outsider"); !errors.Is(err, errForbidden) {
		t.Fatalf("getComment outsider = %v, want forbidden", err)
	}
	updated, err := st.updateComment(ctx, comment.ID, "owner-1", "edited")
	if err != nil || updated.Body != "edited" || updated.AuthorUsername != "owner" {
		t.Fatalf("updateComment = %+v err=%v", updated, err)
	}
	if err := st.deleteComment(ctx, comment.ID, "owner-1"); err != nil {
		t.Fatalf("deleteComment: %v", err)
	}
	if _, err := st.getComment(ctx, comment.ID, "owner-1"); !errors.Is(err, errNotFound) {
		t.Fatalf("getComment after delete = %v, want not found", err)
	}
}

func TestSQLStoreListUserPullRequests(t *testing.T) {
	ctx := context.Background()
	st, seed := newIssueTestStore(t)
	now := storedTime(time.Now().UTC())

	if err := st.orm.Create(&pullRequestRow{
		ID:           "pr-1",
		RepositoryID: seed.repository,
		AuthorID:     "owner-1",
		Title:        "PR",
		Description:  "desc",
		State:        "open",
		SourceBranch: "feature",
		TargetBranch: "main",
		CreatedAt:    now,
		UpdatedAt:    now,
	}).Error; err != nil {
		t.Fatalf("seed pull request: %v", err)
	}

	items, err := st.listUserPullRequests(ctx, "owner-1")
	if err != nil {
		t.Fatalf("listUserPullRequests: %v", err)
	}
	if len(items) != 1 || items[0].ID != "pr-1" {
		t.Fatalf("pull requests = %+v", items)
	}
	if items, err := st.listUserPullRequests(ctx, "outsider"); err != nil || len(items) != 0 {
		t.Fatalf("outsider pull requests = %+v err=%v", items, err)
	}
}
