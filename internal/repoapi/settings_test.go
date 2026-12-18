package repoapi

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func insertRepositoryWithSlug(t *testing.T, db *sql.DB, seed testSeed, slug, visibility string) (string, string) {
	t.Helper()
	id := uuid.NewString()
	storageID := uuid.NewString()
	loreID := "lore-" + uuid.NewString()
	if _, err := db.Exec(`
		INSERT INTO repositories
			(id, project_id, storage_id, owner_id, slug, description, visibility, archived,
			 issues_enabled, pulls_enabled, lore_repository_id, lore_remote_name,
			 provisioning_state, created_at)
		VALUES (?, ?, ?, ?, ?, '', ?, 0, 1, 1, ?, ?, 'active', ?)`,
		id, seed.ProjectID, storageID, seed.OwnerID, slug, visibility,
		loreID, "owner/"+slug, nowTimestamp()); err != nil {
		t.Fatal(err)
	}
	return id, storageID
}

func TestRepositorySettingsGeneralUpdateAndPermissions(t *testing.T) {
	db := newTestDB(t)
	seed := seedBase(t, db)
	repoID, storageID := insertRepositoryWithSlug(t, db, seed, "settings-repo", "public")
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, storageID), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, storageID, "data.bin"), []byte("12345"), 0o600); err != nil {
		t.Fatal(err)
	}
	mux := newTestMux(t, db, &fakeCLI{}, root)

	// A public repository is visible to an outsider but settings stay admin-only.
	if rec := request(t, mux, http.MethodGet, "/api/v1/repos/"+repoID+"/settings", seed.OutsiderID, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("outsider settings = %d, body = %s", rec.Code, rec.Body)
	}
	settings := decode[repositorySettingsResponse](t, request(t, mux, http.MethodGet,
		"/api/v1/repos/"+repoID+"/settings", seed.OwnerID, nil))
	if settings.Repository.Slug != "settings-repo" || settings.Repository.Archived ||
		!settings.Repository.IssuesEnabled || !settings.Repository.PullsEnabled {
		t.Fatalf("unexpected settings defaults: %+v", settings.Repository)
	}
	if settings.Owner.Username != "owner" || settings.Storage.StorageBytes < 5 {
		t.Fatalf("unexpected settings metadata: %+v", settings)
	}
	if settings.DefaultBranchSupported {
		t.Fatal("default branch must report the upstream Lore limitation")
	}

	// The owner can update mutable settings.
	rec := request(t, mux, http.MethodPatch, "/api/v1/repos/"+repoID, seed.OwnerID, map[string]any{
		"slug":           "  Settings Repo!  ",
		"description":    "  A repository description  ",
		"visibility":     "private",
		"issues_enabled": false,
		"pulls_enabled":  false,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("owner update = %d, body = %s", rec.Code, rec.Body)
	}
	updated := decode[repositoryResponse](t, rec)
	if updated.Slug != "settings-repo" || updated.Visibility != "private" {
		t.Fatalf("updated response = %+v", updated)
	}
	var (
		slug, description, visibility string
		archived, issues, pulls       bool
	)
	if err := db.QueryRow(`SELECT slug, description, visibility, archived, issues_enabled, pulls_enabled
		FROM repositories WHERE id = ?`, repoID).Scan(&slug, &description, &visibility, &archived, &issues, &pulls); err != nil {
		t.Fatal(err)
	}
	if slug != "settings-repo" || description != "A repository description" || visibility != "private" ||
		archived || issues || pulls {
		t.Fatalf("stored settings = slug=%q description=%q visibility=%q archived=%v issues=%v pulls=%v",
			slug, description, visibility, archived, issues, pulls)
	}

	// Non-admins cannot mutate settings.
	if rec := request(t, mux, http.MethodPatch, "/api/v1/repos/"+repoID, seed.OutsiderID,
		map[string]any{"description": "hijacked"}); rec.Code != http.StatusForbidden {
		t.Fatalf("outsider update = %d", rec.Code)
	}

	// Partial updates leave unspecified fields untouched.
	if rec := request(t, mux, http.MethodPatch, "/api/v1/repos/"+repoID, seed.OwnerID,
		map[string]any{"description": "only the description"}); rec.Code != http.StatusOK {
		t.Fatalf("partial update = %d, body = %s", rec.Code, rec.Body)
	}
	var partialVisibility string
	var partialIssues bool
	if err := db.QueryRow(`SELECT visibility, issues_enabled FROM repositories WHERE id = ?`, repoID).
		Scan(&partialVisibility, &partialIssues); err != nil {
		t.Fatal(err)
	}
	if partialVisibility != "private" || partialIssues {
		t.Fatalf("partial update changed unrelated fields: visibility=%q issues=%v", partialVisibility, partialIssues)
	}

	permissions := decode[repositoryPermissionsResponse](t, request(t, mux, http.MethodGet,
		"/api/v1/repos/"+repoID+"/permissions", seed.OwnerID, nil))
	if !permissions.CanView || !permissions.CanWrite || !permissions.CanAdmin {
		t.Fatalf("owner permissions = %+v", permissions)
	}
	if permissions.CanCreateIssue || permissions.CanCommentOnIssue {
		t.Fatalf("disabled issues should not advertise create or comment: %+v", permissions)
	}
}

func TestRepositoryPermissionsCanCreateIssueMatchesIssueAuthorization(t *testing.T) {
	db := newTestDB(t)
	seed := seedBase(t, db)
	repoID, _ := insertRepositoryWithSlug(t, db, seed, "issue-perms", "public")
	mux := newTestMux(t, db, &fakeCLI{}, t.TempDir())

	readID := uuid.NewString()
	writeID := uuid.NewString()
	for _, user := range []struct{ id, username, role string }{
		{readID, "reader", "read"},
		{writeID, "writer", "write"},
	} {
		if _, err := db.Exec(`INSERT INTO users (id, username, email, password_hash, created_at) VALUES (?, ?, ?, ?, ?)`,
			user.id, user.username, user.username+"@example.com", "hash", nowTimestamp()); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`INSERT INTO repository_collaborators (id, repository_id, user_id, role, created_at) VALUES (?, ?, ?, ?, ?)`,
			uuid.NewString(), repoID, user.id, user.role, nowTimestamp()); err != nil {
			t.Fatal(err)
		}
	}
	// The outsider is an teamNamespace reporter: may create issues but not write.
	if _, err := db.Exec(`INSERT INTO memberships (id, team_id, user_id, role, created_at) VALUES (?, ?, ?, ?, ?)`,
		uuid.NewString(), seed.TeamNamespaceID, seed.OutsiderID, "reporter", nowTimestamp()); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name string
		user string
		want bool
	}{
		{"owner", seed.OwnerID, true},
		{"teamNamespace reporter", seed.OutsiderID, true},
		{"read collaborator", readID, false},
		{"write collaborator", writeID, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			permissions := decode[repositoryPermissionsResponse](t, request(t, mux, http.MethodGet,
				"/api/v1/repos/"+repoID+"/permissions", tc.user, nil))
			if permissions.CanCreateIssue != tc.want {
				t.Fatalf("can_create_issue = %v, want %v (%+v)", permissions.CanCreateIssue, tc.want, permissions)
			}
			if permissions.CanCommentOnIssue != tc.want {
				t.Fatalf("can_comment_on_issue = %v, want %v", permissions.CanCommentOnIssue, tc.want)
			}
		})
	}
	if _, err := db.Exec("UPDATE repositories SET pause_new_issues = TRUE WHERE id = ?", repoID); err != nil {
		t.Fatal(err)
	}
	permissions := decode[repositoryPermissionsResponse](t, request(t, mux, http.MethodGet,
		"/api/v1/repos/"+repoID+"/permissions", seed.OutsiderID, nil))
	if permissions.CanCreateIssue || !permissions.CanCommentOnIssue {
		t.Fatalf("pausing intake must allow existing discussions: %+v", permissions)
	}
	if _, err := db.Exec("UPDATE repository_collaborators SET role = 'developer' WHERE repository_id = ? AND user_id = ?", repoID, writeID); err != nil {
		t.Fatal(err)
	}
	permissions = decode[repositoryPermissionsResponse](t, request(t, mux, http.MethodGet,
		"/api/v1/repos/"+repoID+"/permissions", writeID, nil))
	if permissions.CanCreateIssue || !permissions.CanCommentOnIssue || permissions.CanWrite || permissions.CanAdmin {
		t.Fatalf("paused intake must not advertise creation to a legacy issue collaborator: %+v", permissions)
	}
	if _, err := db.Exec("UPDATE repositories SET pause_new_issues = FALSE WHERE id = ?", repoID); err != nil {
		t.Fatal(err)
	}
	permissions = decode[repositoryPermissionsResponse](t, request(t, mux, http.MethodGet,
		"/api/v1/repos/"+repoID+"/permissions", writeID, nil))
	if !permissions.CanCreateIssue || !permissions.CanCommentOnIssue || permissions.CanWrite || permissions.CanAdmin {
		t.Fatalf("legacy issue grant must not convey repository privileges: %+v", permissions)
	}
	if _, err := db.Exec("UPDATE repositories SET archived = TRUE WHERE id = ?", repoID); err != nil {
		t.Fatal(err)
	}
	permissions = decode[repositoryPermissionsResponse](t, request(t, mux, http.MethodGet,
		"/api/v1/repos/"+repoID+"/permissions", seed.OwnerID, nil))
	if !permissions.Archived || permissions.CanCreateIssue || permissions.CanCommentOnIssue {
		t.Fatalf("archived repositories must not offer mutations: %+v", permissions)
	}
}

func TestRepositoryRenameNormalizationAndConflicts(t *testing.T) {
	db := newTestDB(t)
	seed := seedBase(t, db)
	repoID, _ := insertRepositoryWithSlug(t, db, seed, "alpha", "public")
	insertRepositoryWithSlug(t, db, seed, "beta", "public")
	mux := newTestMux(t, db, &fakeCLI{}, t.TempDir())

	// Names are normalised to a safe single component.
	rec := request(t, mux, http.MethodPatch, "/api/v1/repos/"+repoID, seed.OwnerID,
		map[string]any{"slug": "  Alpha  Repo!  "})
	if rec.Code != http.StatusOK {
		t.Fatalf("rename = %d, body = %s", rec.Code, rec.Body)
	}
	renamed := decode[repositoryResponse](t, rec)
	if renamed.Slug != "alpha-repo" {
		t.Fatalf("normalised slug = %q", renamed.Slug)
	}
	var remoteName string
	if err := db.QueryRow(`SELECT lore_remote_name FROM repositories WHERE id = ?`, repoID).Scan(&remoteName); err != nil {
		t.Fatal(err)
	}
	if remoteName != "owner/alpha" {
		t.Fatalf("native remote name changed on metadata rename: %q", remoteName)
	}

	// A duplicate name in the project is a conflict.
	if rec := request(t, mux, http.MethodPatch, "/api/v1/repos/"+repoID, seed.OwnerID,
		map[string]any{"slug": "beta"}); rec.Code != http.StatusConflict {
		t.Fatalf("conflicting rename = %d, body = %s", rec.Code, rec.Body)
	}
	// Path-shaping names are rejected before they reach storage.
	for _, unsafe := range []string{"bad/../name", "..", "a\\b", ""} {
		if rec := request(t, mux, http.MethodPatch, "/api/v1/repos/"+repoID, seed.OwnerID,
			map[string]any{"slug": unsafe}); rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("unsafe slug %q = %d", unsafe, rec.Code)
		}
	}
}

func TestRepositoryDeletionConfirmationAndCleanup(t *testing.T) {
	db := newTestDB(t)
	seed := seedBase(t, db)
	repoID, storageID := insertRepositoryWithSlug(t, db, seed, "delete-me", "public")
	survivorID, survivorStorage := insertRepositoryWithSlug(t, db, seed, "keep-me", "public")
	root := t.TempDir()
	workspace := filepath.Join(root, storageID)
	if err := os.MkdirAll(workspace, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workspace, "file.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, survivorStorage), 0o755); err != nil {
		t.Fatal(err)
	}

	issueID := uuid.NewString()
	commentID := uuid.NewString()
	pullID := uuid.NewString()
	if _, err := db.Exec(`INSERT INTO issues (id, repository_id, author_id, title, body, state, created_at)
		VALUES (?, ?, ?, 't', 'b', 'open', ?)`, issueID, repoID, seed.OwnerID, nowTimestamp()); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO issue_comments (id, issue_id, author_id, body, created_at)
		VALUES (?, ?, ?, 'c', ?)`, commentID, issueID, seed.OwnerID, nowTimestamp()); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO pull_requests (id, repository_id, author_id, title, description, state,
		source_branch, target_branch, created_at, updated_at)
		VALUES (?, ?, ?, 'p', 'd', 'open', 'a', 'b', ?, ?)`, pullID, repoID, seed.OwnerID, nowTimestamp(), nowTimestamp()); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO repository_collaborators (id, repository_id, user_id, role, created_at)
		VALUES (?, ?, ?, 'read', ?)`, uuid.NewString(), repoID, seed.OutsiderID, nowTimestamp()); err != nil {
		t.Fatal(err)
	}

	mux := newTestMux(t, db, &fakeCLI{}, root)

	if rec := request(t, mux, http.MethodDelete, "/api/v1/repos/"+repoID, seed.OwnerID, nil); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("delete without confirmation = %d", rec.Code)
	}
	if rec := request(t, mux, http.MethodDelete, "/api/v1/repos/"+repoID, seed.OwnerID,
		map[string]string{"confirm": "wrong-name"}); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("delete with wrong confirmation = %d", rec.Code)
	}
	if rec := request(t, mux, http.MethodDelete, "/api/v1/repos/"+repoID, seed.OutsiderID,
		map[string]string{"confirm": "delete-me"}); rec.Code != http.StatusForbidden {
		t.Fatalf("outsider delete = %d", rec.Code)
	}
	if rec := request(t, mux, http.MethodDelete, "/api/v1/repos/"+repoID, seed.OwnerID,
		map[string]string{"confirm": "delete-me"}); rec.Code != http.StatusNoContent {
		t.Fatalf("owner delete = %d, body = %s", rec.Code, rec.Body)
	}

	for _, check := range []struct {
		query string
		arg   string
	}{
		{`SELECT COUNT(*) FROM repositories WHERE id = ?`, repoID},
		{`SELECT COUNT(*) FROM repository_collaborators WHERE repository_id = ?`, repoID},
		{`SELECT COUNT(*) FROM issues WHERE repository_id = ?`, repoID},
		{`SELECT COUNT(*) FROM pull_requests WHERE repository_id = ?`, repoID},
		{`SELECT COUNT(*) FROM issue_comments WHERE issue_id = ?`, issueID},
	} {
		var count int
		if err := db.QueryRow(check.query, check.arg).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count != 0 {
			t.Fatalf("expected cleanup for %q, found %d rows", check.query, count)
		}
	}
	if _, err := os.Stat(workspace); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("deleted workspace still exists: %v", err)
	}
	var surviving int
	if err := db.QueryRow(`SELECT COUNT(*) FROM repositories WHERE id = ?`, survivorID).Scan(&surviving); err != nil {
		t.Fatal(err)
	}
	if surviving != 1 {
		t.Fatal("deletion removed an unrelated repository")
	}
	if _, err := os.Stat(filepath.Join(root, survivorStorage)); err != nil {
		t.Fatalf("unrelated workspace removed: %v", err)
	}
}

func TestRepositorySettingsReportsNativeRevisionStatistics(t *testing.T) {
	db := newTestDB(t)
	seed := seedBase(t, db)
	repoID, storageID := insertRepositoryWithSlug(t, db, seed, "stats-repo", "public")
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, storageID), 0o755); err != nil {
		t.Fatal(err)
	}
	cli := &fakeCLI{run: func(_ context.Context, _ string, _ bool, args []string) (string, error) {
		if strings.Contains(strings.Join(args, " "), "history") {
			return strings.Join([]string{
				`{"tagName":"revisionHistoryEntry","data":{"revision":"abcdef1234567890","revisionNumber":7}}`,
				completeEvent,
			}, "\n"), nil
		}
		return completeEvent, nil
	}}
	mux := newTestMux(t, db, cli, root)

	settings := decode[repositorySettingsResponse](t, request(t, mux, http.MethodGet,
		"/api/v1/repos/"+repoID+"/settings", seed.OwnerID, nil))
	if !settings.Storage.StatsAvailable || settings.Storage.RevisionCount != 7 ||
		settings.Storage.LatestRevision != "abcdef1234567890" {
		t.Fatalf("storage statistics = %+v", settings.Storage)
	}
}

func TestFailedProvisioningRowsAreHiddenAndRecoveredInPlace(t *testing.T) {
	db := newTestDB(t)
	seed := seedBase(t, db)
	repoID, _ := insertRepositoryWithSlug(t, db, seed, "broken-repo", "public")
	if _, err := db.Exec(`UPDATE repositories
		SET provisioning_state = 'failed', lore_repository_id = NULL
		WHERE id = ?`, repoID); err != nil {
		t.Fatal(err)
	}
	mux := newTestMux(t, db, &fakeCLI{createID: "retry-lore-id"}, t.TempDir())

	// A legacy failed row is retained for cleanup but is not a browsable
	// repository or a listing entry.
	if rec := request(t, mux, http.MethodGet, "/api/v1/repos/"+repoID, seed.OwnerID, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("failed repo get = %d", rec.Code)
	}
	if rec := request(t, mux, http.MethodGet, "/api/v1/repos/by-path/owner/broken-repo", seed.OwnerID, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("failed repo by-path = %d", rec.Code)
	}
	userRepos := decode[[]repositoryResponse](t, request(t, mux, http.MethodGet,
		"/api/v1/user/repos", seed.OwnerID, nil))
	if len(userRepos) != 0 {
		t.Fatalf("failed repo leaked into user repos: %+v", userRepos)
	}
	projectRepos := decode[[]repositoryResponse](t, request(t, mux, http.MethodGet,
		"/api/v1/projects/"+seed.ProjectID+"/repos", seed.OwnerID, nil))
	if len(projectRepos) != 0 {
		t.Fatalf("failed repo leaked into project repos: %+v", projectRepos)
	}
	// Administration pages must not present a historical failed repository.
	if rec := request(t, mux, http.MethodGet, "/api/v1/repos/"+repoID+"/settings", seed.OwnerID, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("failed repo settings = %d", rec.Code)
	}

	// Re-creating the slug verifies the repository and restores the original row.
	rec := request(t, mux, http.MethodPost, "/api/v1/projects/"+seed.ProjectID+"/repos", seed.OwnerID,
		map[string]string{"slug": "broken-repo", "visibility": "public"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("re-create = %d, body = %s", rec.Code, rec.Body)
	}
	if created := decode[repositoryResponse](t, rec); created.ProvisioningState != "active" || created.ID != repoID {
		t.Fatalf("re-created state = %q, id %s", created.ProvisioningState, created.ID)
	}
}

func TestCollaboratorManagementAndUserSearch(t *testing.T) {
	db := newTestDB(t)
	seed := seedBase(t, db)
	thirdID := uuid.NewString()
	if _, err := db.Exec(`INSERT INTO users (id, username, email, password_hash, created_at)
		VALUES (?, 'third', 'third@example.com', 'hash', ?)`, thirdID, nowTimestamp()); err != nil {
		t.Fatal(err)
	}
	repoID, _ := insertRepositoryWithSlug(t, db, seed, "collab-repo", "private")
	mux := newTestMux(t, db, &fakeCLI{}, t.TempDir())

	users := decode[[]userSummary](t, request(t, mux, http.MethodGet,
		"/api/v1/users/search?query=th", seed.OwnerID, nil))
	if len(users) != 1 || users[0].ID != thirdID {
		t.Fatalf("user search = %+v", users)
	}

	// Non-admins cannot manage collaborators.
	if rec := request(t, mux, http.MethodPost, "/api/v1/repos/"+repoID+"/collaborators", seed.OutsiderID,
		map[string]string{"user_id": thirdID, "role": "read"}); rec.Code != http.StatusForbidden {
		t.Fatalf("outsider add collaborator = %d", rec.Code)
	}
	rec := request(t, mux, http.MethodPost, "/api/v1/repos/"+repoID+"/collaborators", seed.OwnerID,
		map[string]string{"user_id": thirdID, "role": "read"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("add collaborator = %d, body = %s", rec.Code, rec.Body)
	}
	added := decode[collaboratorUserResponse](t, rec)
	if added.Username != "third" || added.Role != "read" {
		t.Fatalf("added collaborator = %+v", added)
	}

	rec = request(t, mux, http.MethodPatch, "/api/v1/repos/"+repoID+"/collaborators/"+thirdID, seed.OwnerID,
		map[string]string{"role": "write"})
	if rec.Code != http.StatusOK {
		t.Fatalf("update collaborator = %d, body = %s", rec.Code, rec.Body)
	}
	if updated := decode[collaboratorUserResponse](t, rec); updated.Role != "write" {
		t.Fatalf("updated collaborator role = %q", updated.Role)
	}

	list := decode[[]collaboratorUserResponse](t, request(t, mux, http.MethodGet,
		"/api/v1/repos/"+repoID+"/collaborators", seed.OwnerID, nil))
	if len(list) != 1 || list[0].Username != "third" || list[0].Role != "write" {
		t.Fatalf("collaborators = %+v", list)
	}

	if rec := request(t, mux, http.MethodDelete, "/api/v1/repos/"+repoID+"/collaborators/"+thirdID,
		seed.OwnerID, nil); rec.Code != http.StatusNoContent {
		t.Fatalf("remove collaborator = %d", rec.Code)
	}
	if rec := request(t, mux, http.MethodGet, "/api/v1/repos/"+repoID, thirdID, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("removed collaborator private get = %d", rec.Code)
	}
}

func TestOwnershipTransfer(t *testing.T) {
	db := newTestDB(t)
	seed := seedBase(t, db)
	targetID := uuid.NewString()
	if _, err := db.Exec(`INSERT INTO users (id, username, email, password_hash, created_at)
		VALUES (?, 'target', 'target@example.com', 'hash', ?)`, targetID, nowTimestamp()); err != nil {
		t.Fatal(err)
	}
	repoID, _ := insertRepositoryWithSlug(t, db, seed, "transfer-repo", "private")
	// Team placements are not transferable. Historical assignments cannot
	// reappear if the repository is later transferred back to its old owner.
	for _, id := range []string{uuid.NewString(), uuid.NewString()} {
		if _, err := db.Exec("INSERT INTO team_milestone_issues(milestone_id,issue_id,repository_id) VALUES(?,?,?)", uuid.NewString(), id, repoID); err != nil {
			t.Fatal(err)
		}
	}
	mux := newTestMux(t, db, &fakeCLI{}, t.TempDir())

	// Transfer requires admin.
	if rec := request(t, mux, http.MethodPost, "/api/v1/repos/"+repoID+"/transfer", seed.OutsiderID,
		map[string]string{"user_id": targetID}); rec.Code != http.StatusForbidden {
		t.Fatalf("outsider transfer = %d", rec.Code)
	}
	// Unknown users are rejected.
	if rec := request(t, mux, http.MethodPost, "/api/v1/repos/"+repoID+"/transfer", seed.OwnerID,
		map[string]string{"user_id": uuid.NewString()}); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown target transfer = %d", rec.Code)
	}
	rec := request(t, mux, http.MethodPost, "/api/v1/repos/"+repoID+"/transfer", seed.OwnerID,
		map[string]string{"user_id": targetID})
	if rec.Code != http.StatusOK {
		t.Fatalf("transfer = %d, body = %s", rec.Code, rec.Body)
	}
	transferred := decode[repositoryResponse](t, rec)
	if transferred.Owner != "target" {
		t.Fatalf("transferred owner = %q", transferred.Owner)
	}
	var remaining int
	if err := db.QueryRow("SELECT COUNT(*) FROM team_milestone_issues WHERE repository_id=?", repoID).Scan(&remaining); err != nil || remaining != 0 {
		t.Fatalf("old Team placements: %d, %v", remaining, err)
	}
	// The new owner can administer the repository.
	settings := decode[repositorySettingsResponse](t, request(t, mux, http.MethodGet,
		"/api/v1/repos/"+repoID+"/settings", targetID, nil))
	if settings.Owner.Username != "target" {
		t.Fatalf("settings owner = %+v", settings.Owner)
	}
	// A second repository with the same slug for the target is a conflict.
	conflictProjectID := uuid.NewString()
	if _, err := db.Exec(`INSERT INTO projects (id, team_id, slug, name, created_at)
		VALUES (?, ?, 'conflict-project', 'Conflict Project', ?)`,
		conflictProjectID, seed.TeamNamespaceID, nowTimestamp()); err != nil {
		t.Fatal(err)
	}
	conflictID := uuid.NewString()
	if _, err := db.Exec(`INSERT INTO repositories
		(id, project_id, storage_id, owner_id, slug, description, visibility, archived,
		 issues_enabled, pulls_enabled, lore_repository_id, lore_remote_name, provisioning_state, created_at)
		VALUES (?, ?, ?, ?, 'third-repo', '', 'private', 0, 1, 1, ?, 'target/third-repo', 'active', ?)`,
		conflictID, conflictProjectID, uuid.NewString(), targetID, "lore-"+uuid.NewString(), nowTimestamp()); err != nil {
		t.Fatal(err)
	}
	thirdRepoID, _ := insertRepositoryWithSlug(t, db, seed, "third-repo", "private")
	if rec := request(t, mux, http.MethodPost, "/api/v1/repos/"+thirdRepoID+"/transfer", seed.OwnerID,
		map[string]string{"user_id": targetID}); rec.Code != http.StatusConflict {
		t.Fatalf("conflicting transfer = %d, body = %s", rec.Code, rec.Body)
	}
}

func TestArchivedRepositoryRejectsWebChanges(t *testing.T) {
	db := newTestDB(t)
	seed := seedBase(t, db)
	repoID, storageID := insertRepositoryWithSlug(t, db, seed, "archive-repo", "public")
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, storageID), 0o755); err != nil {
		t.Fatal(err)
	}
	mux := newTestMux(t, db, &fakeCLI{}, root)

	if rec := request(t, mux, http.MethodPost, "/api/v1/repos/"+repoID+"/archive", seed.OutsiderID, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("outsider archive = %d", rec.Code)
	}
	rec := request(t, mux, http.MethodPost, "/api/v1/repos/"+repoID+"/archive", seed.OwnerID, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("archive = %d, body = %s", rec.Code, rec.Body)
	}
	if archived := decode[repositorySettingsResponse](t, request(t, mux, http.MethodGet,
		"/api/v1/repos/"+repoID+"/settings", seed.OwnerID, nil)); !archived.Repository.Archived {
		t.Fatal("archive flag was not persisted")
	}
	if rec := request(t, mux, http.MethodPost, "/api/v1/repos/"+repoID+"/commit", seed.OwnerID,
		map[string]any{"message": "blocked", "files": []string{"README.md"}}); rec.Code != http.StatusConflict {
		t.Fatalf("archived commit = %d, body = %s", rec.Code, rec.Body)
	}
	rec = request(t, mux, http.MethodPost, "/api/v1/repos/"+repoID+"/unarchive", seed.OwnerID, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("unarchive = %d", rec.Code)
	}
	settings := decode[repositorySettingsResponse](t, request(t, mux, http.MethodGet,
		"/api/v1/repos/"+repoID+"/settings", seed.OwnerID, nil))
	if settings.Repository.Archived {
		t.Fatal("unarchive flag was not persisted")
	}
}

func TestRemoteDeletionFailureKeepsRowForRetry(t *testing.T) {
	db := newTestDB(t)
	seed := seedBase(t, db)
	repoID, _ := insertRepositoryWithSlug(t, db, seed, "remote-delete", "public")
	const nativeID = "1234567890abcdef1234567890abcdef"
	if _, err := db.Exec("UPDATE repositories SET lore_repository_id=? WHERE id=?", nativeID, repoID); err != nil {
		t.Fatal(err)
	}
	cli := &fakeCLI{}
	var failDelete = true
	var deleteArgs []string
	cli.run = func(_ context.Context, _ string, _ bool, args []string) (string, error) {
		joined := strings.Join(args, " ")
		if strings.Contains(joined, "repository delete") {
			if failDelete {
				return "", errors.New("remote unavailable")
			}
			deleteArgs = append([]string(nil), args...)
		}
		return completeEvent, nil
	}
	mux := http.NewServeMux()
	RegisterWithOptions(mux, db, testUserID, cli, Options{
		Root:          t.TempDir(),
		RemoteBaseURL: "lore://127.0.0.1:41337",
		Tokens: TokenProviderFunc(func(context.Context, string) (string, error) {
			return "native-token", nil
		}),
	})

	if rec := request(t, mux, http.MethodDelete, "/api/v1/repos/"+repoID, seed.OwnerID,
		map[string]string{"confirm": "remote-delete"}); rec.Code != http.StatusBadGateway {
		t.Fatalf("failed remote delete = %d, body = %s", rec.Code, rec.Body)
	}
	var state string
	if err := db.QueryRow(`SELECT provisioning_state FROM repositories WHERE id = ?`, repoID).Scan(&state); err != nil {
		t.Fatal(err)
	}
	if state != managedDeletePending {
		t.Fatalf("state after uncertain delete = %q, want managed pending", state)
	}

	failDelete = false
	if rec := request(t, mux, http.MethodDelete, "/api/v1/repos/"+repoID, seed.OwnerID,
		map[string]string{"confirm": "remote-delete"}); rec.Code != http.StatusNoContent {
		t.Fatalf("retry delete = %d, body = %s", rec.Code, rec.Body)
	}
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM repositories WHERE id = ?`, repoID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatal("repository row survived a successful delete")
	}
	joined := strings.Join(deleteArgs, " ")
	if !strings.Contains(joined, "repository delete lore://127.0.0.1:41337/"+nativeID) {
		t.Fatalf("native delete args = %v", deleteArgs)
	}
	if !containsArg(deleteArgs, "--access-token", "native-token") {
		t.Fatalf("native delete args missing owner credential: %v", deleteArgs)
	}
}
