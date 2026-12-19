package repoapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/cijob"
	"github.com/Open-VCS/SourceLab/internal/civariable"
	"github.com/Open-VCS/SourceLab/internal/lore"
	"github.com/Open-VCS/SourceLab/internal/mirrorconfig"
	"github.com/Open-VCS/SourceLab/internal/mirrorjob"
	"github.com/Open-VCS/SourceLab/internal/ociregistry"
	"github.com/Open-VCS/SourceLab/internal/repometadata"
	"github.com/Open-VCS/SourceLab/internal/repositorywiki"
	"github.com/Open-VCS/SourceLab/internal/store"
	"github.com/Open-VCS/SourceLab/internal/workfeed"
	"github.com/google/uuid"
)

type testSeed struct {
	OwnerID         string
	OutsiderID      string
	TeamNamespaceID string
	ProjectID       string
}

func testUserID(r *http.Request) (string, error) {
	id := r.Header.Get("X-Test-User")
	if id == "" {
		return "", errors.New("no session")
	}
	return id, nil
}

func newTestDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "repoapi.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	for _, statement := range []string{
		`CREATE TABLE ci_deployment_targets (repository_id TEXT NOT NULL)`,
		`CREATE TABLE username_aliases (name_key TEXT PRIMARY KEY, user_id TEXT NOT NULL)`,
		`CREATE TABLE users (id TEXT PRIMARY KEY, username TEXT NOT NULL UNIQUE, email TEXT NOT NULL, password_hash TEXT NOT NULL, created_at TEXT NOT NULL, suspended BOOLEAN NOT NULL DEFAULT FALSE)`,
		`CREATE TABLE teams (id TEXT PRIMARY KEY, pull_max_commits INTEGER NOT NULL DEFAULT 0, pause_new_issues BOOLEAN NOT NULL DEFAULT FALSE, pause_managed_mirrors BOOLEAN NOT NULL DEFAULT FALSE, pause_managed_deletion BOOLEAN NOT NULL DEFAULT FALSE, default_repository_issues_enabled BOOLEAN NULL, minimum_web_merge_approvals INTEGER NOT NULL DEFAULT 0, default_repository_visibility TEXT, require_private_repositories BOOLEAN NOT NULL DEFAULT FALSE, slug TEXT NOT NULL UNIQUE, name TEXT NOT NULL, created_at TEXT NOT NULL)`,
		`CREATE TABLE memberships (id TEXT PRIMARY KEY, team_id TEXT NOT NULL, user_id TEXT NOT NULL, role TEXT NOT NULL, created_at TEXT NOT NULL)`,
		`CREATE TABLE access_groups (id TEXT PRIMARY KEY, team_id TEXT)`,
		`CREATE TABLE access_group_members (access_group_id TEXT, membership_id TEXT)`,
		`CREATE TABLE access_group_repository_creation_policies (project_id TEXT PRIMARY KEY, team_id TEXT, access_group_id TEXT, revision TEXT)`,
		`CREATE TABLE access_group_repository_creation_members (project_id TEXT, membership_id TEXT)`,
		`CREATE TABLE access_group_repository_lineage (repository_id TEXT PRIMARY KEY, access_group_id TEXT, project_id TEXT, team_id TEXT)`,
		`CREATE TABLE access_group_repositories (access_group_id TEXT, repository_id TEXT, generation INTEGER)`,
		`CREATE TABLE projects (id TEXT PRIMARY KEY, team_id TEXT NOT NULL, slug TEXT NOT NULL, name TEXT NOT NULL, created_at TEXT NOT NULL)`,
		`CREATE TABLE repositories (
			last_issue_number INTEGER NOT NULL DEFAULT 0, last_pull_request_number INTEGER NOT NULL DEFAULT 0,
            pull_max_commits INTEGER NOT NULL DEFAULT 0,
			require_code_owner_approval BOOLEAN NOT NULL DEFAULT FALSE,
			id TEXT PRIMARY KEY, project_id TEXT NOT NULL, storage_id TEXT NOT NULL UNIQUE,
			owner_id TEXT NOT NULL, slug TEXT NOT NULL, description TEXT NOT NULL DEFAULT '', website TEXT NOT NULL DEFAULT '', topics_data TEXT NOT NULL DEFAULT '',
			visibility TEXT NOT NULL, archived INTEGER NOT NULL DEFAULT 0, access_group_grant_generation INTEGER NOT NULL DEFAULT 0, template_sharing_generation TEXT NOT NULL DEFAULT '',
			issues_enabled INTEGER NOT NULL DEFAULT 1, pause_new_issues BOOLEAN NOT NULL DEFAULT FALSE, pause_managed_mirrors BOOLEAN NOT NULL DEFAULT FALSE, pulls_enabled INTEGER NOT NULL DEFAULT 1,
			lore_repository_id TEXT NULL, lore_remote_name TEXT NOT NULL UNIQUE,
			provisioning_state TEXT NOT NULL, icon_version TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL,
			UNIQUE(project_id, slug))`,
		`ALTER TABLE teams ADD COLUMN repository_limit INTEGER NOT NULL DEFAULT 0`,
		`CREATE TABLE team_read_grants (token_id TEXT NOT NULL, repository_id TEXT NOT NULL, project_id TEXT NOT NULL, native_id TEXT NOT NULL, PRIMARY KEY(token_id,repository_id))`,
		`CREATE TABLE revision_status_reports (repository_id TEXT NOT NULL, revision TEXT, status_context TEXT, state TEXT)`,
		`CREATE TABLE required_revision_checks (repository_id TEXT NOT NULL, status_context TEXT NOT NULL)`,
		`CREATE TABLE revision_status_credentials (repository_id TEXT NOT NULL)`,
		`CREATE TABLE revision_status_service_identities (repository_id TEXT NOT NULL)`,
		`CREATE TABLE repository_icons (repository_id TEXT PRIMARY KEY, version TEXT NOT NULL, content_type TEXT NOT NULL, data BLOB NOT NULL)`,
		`CREATE TABLE repository_creations (visibility TEXT, issues_enabled BOOLEAN, template_binding TEXT,
			repository_id TEXT PRIMARY KEY, project_id TEXT NOT NULL, slug TEXT NOT NULL, owner_id TEXT NOT NULL,
			storage_id TEXT NOT NULL, lore_id TEXT NOT NULL, remote_name TEXT NOT NULL UNIQUE, lease_id TEXT NOT NULL,
			lease_until INTEGER NOT NULL, initial_files TEXT, initial_revision TEXT, governing_access_group_id TEXT, governing_team_id TEXT, native_attempted BOOL NOT NULL DEFAULT FALSE, UNIQUE(project_id, slug))`,
		`CREATE TABLE repository_releases (
			id TEXT PRIMARY KEY, repository_id TEXT NOT NULL, version TEXT NOT NULL, version_key TEXT NOT NULL,
			title TEXT NOT NULL, notes TEXT NOT NULL, branch_id TEXT NOT NULL, branch_name TEXT NOT NULL,
			revision TEXT NOT NULL, created_at TEXT NOT NULL, updated_at TEXT NOT NULL,
			UNIQUE(repository_id, version_key))`,
		`CREATE TABLE web_merge_jobs (pull_id TEXT PRIMARY KEY,repository_id TEXT NOT NULL)`,
		`CREATE TABLE repository_webhooks (
			team_id TEXT NOT NULL DEFAULT '', owner_id TEXT NOT NULL DEFAULT '',
			id TEXT PRIMARY KEY, repository_id TEXT NOT NULL, url TEXT NOT NULL, secret TEXT NOT NULL, dropped INTEGER NOT NULL, subscriptions TEXT NOT NULL DEFAULT 'release.published')`,
		`CREATE TABLE repository_webhook_branch_subscriptions (endpoint_id TEXT PRIMARY KEY, repository_id TEXT NOT NULL, native_id TEXT NOT NULL, actor_id TEXT NOT NULL, epoch TEXT NOT NULL, lease TEXT NOT NULL, next_scan INTEGER NOT NULL, baseline TEXT NOT NULL)`,
		`CREATE TABLE repository_webhook_deliveries (
			source_repository_id TEXT NOT NULL DEFAULT '',
			retry_from INTEGER NOT NULL DEFAULT 0,
			branch_epoch TEXT NOT NULL DEFAULT '',
			id TEXT PRIMARY KEY, endpoint_id TEXT NOT NULL,event TEXT NOT NULL,payload TEXT NOT NULL,state TEXT NOT NULL,
			attempts INTEGER NOT NULL,due_at INTEGER NOT NULL,created_at INTEGER NOT NULL,lease_until INTEGER NOT NULL,
			lease_id TEXT NOT NULL,status_code INTEGER NOT NULL,error TEXT NOT NULL)`,
		`CREATE TABLE repository_audit_events (id TEXT PRIMARY KEY, repository_id TEXT NOT NULL, actor_id TEXT NOT NULL, actor_kind TEXT NOT NULL DEFAULT 'user', actor_label TEXT NOT NULL DEFAULT '', issue_id TEXT, label_id TEXT, action TEXT NOT NULL, occurred_at TEXT NOT NULL)`,
		`CREATE TABLE issue_label_bots (repository_id TEXT NOT NULL, revoked_at INTEGER NOT NULL)`,
		`CREATE TABLE repository_packages (
			id TEXT PRIMARY KEY, repository_id TEXT NOT NULL, name TEXT NOT NULL, version TEXT NOT NULL,
			version_key TEXT NOT NULL, filename TEXT NOT NULL, sha256 TEXT NOT NULL, size_bytes INTEGER NOT NULL,
			created_at TEXT NOT NULL, removed_at TEXT NULL, storage_backend TEXT NOT NULL DEFAULT 'database', UNIQUE(repository_id, name, version_key))`,
		`CREATE TABLE repository_package_blobs (package_id TEXT PRIMARY KEY, payload BLOB NOT NULL)`,
		`CREATE TABLE repository_package_remote_writes (id TEXT PRIMARY KEY, scope TEXT NOT NULL, collect_after INTEGER NOT NULL)`,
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
		`CREATE TABLE pull_comparison_versions (pull_id TEXT NOT NULL, version_number INTEGER NOT NULL, base_revision TEXT NOT NULL, head_revision TEXT NOT NULL, reason TEXT NOT NULL, recorded_at TEXT NOT NULL, PRIMARY KEY (pull_id,version_number))`,
		`CREATE TABLE pull_requests (
			work_number INTEGER,
			id TEXT PRIMARY KEY, repository_id TEXT NOT NULL, author_id TEXT NOT NULL,
			title TEXT NOT NULL, description TEXT NOT NULL, state TEXT NOT NULL,
			source_branch TEXT NOT NULL, target_branch TEXT NOT NULL, base_revision TEXT, head_revision TEXT,
			source_branch_id TEXT, target_branch_id TEXT, merge_revision TEXT, merged_revision TEXT, merged_at TEXT, merged_by TEXT,
			created_at TEXT NOT NULL, updated_at TEXT NOT NULL, draft BOOLEAN NOT NULL DEFAULT FALSE)`,
		`CREATE TABLE pull_request_discussion (pull_request_id TEXT NOT NULL)`,
		`CREATE TABLE pull_review_drafts (pull_id TEXT NOT NULL)`,
		`CREATE TABLE pull_review_threads (id TEXT PRIMARY KEY, pull_id TEXT NOT NULL, resolved_at TEXT)`,
		`CREATE TABLE pull_review_replies (thread_id TEXT NOT NULL)`,
		`CREATE TABLE pull_reviewed_files (pull_id TEXT NOT NULL)`,
		`CREATE TABLE pull_request_people (pull_request_id TEXT NOT NULL, user_id TEXT NOT NULL, kind TEXT NOT NULL)`,
		`CREATE TABLE user_work_visits (repository_id TEXT NOT NULL)`,
		`CREATE TABLE user_work_stars (repository_id TEXT NOT NULL)`,
		`CREATE TABLE repository_watches (id TEXT PRIMARY KEY, repository_id TEXT NOT NULL, user_id TEXT NOT NULL, started_at TEXT NOT NULL, UNIQUE(repository_id, user_id))`,
		`CREATE TABLE repository_notification_reads (watch_id TEXT NOT NULL, kind TEXT NOT NULL, event_id TEXT NOT NULL, PRIMARY KEY(watch_id, kind, event_id))`,
		`CREATE TABLE user_work_todos (repository_id TEXT NOT NULL)`,
		`CREATE TABLE work_lore_native_cursors (repository_id TEXT NOT NULL)`,
		`CREATE TABLE repository_lore_tokens (
			id TEXT PRIMARY KEY, repository_id TEXT NOT NULL, lore_id TEXT NOT NULL,
			user_id TEXT NOT NULL, name TEXT NOT NULL, jti TEXT NOT NULL UNIQUE,
			created_at TEXT NOT NULL, expires_at TEXT NOT NULL, revoked_at TEXT NULL)`,
	} {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	orm, err := store.OpenGORMFromDB(db)
	if err != nil {
		t.Fatal(err)
	}
	models := []any{&store.IssueFieldDefinition{}, &store.IssueFieldChoice{}, &store.IssueFieldValue{}, &store.DefaultLabel{}, &civariable.Record{}, &cijob.PipelineCacheEntry{}, &mirrorjob.Job{}, &mirrorjob.ResolutionRecord{}, &mirrorconfig.ManagedPeer{}, &repometadata.Credential{}, &repositorywiki.Binding{}, &workfeed.LoreRevision{}}
	if err := orm.AutoMigrate(append(models, ociregistry.SchemaModels()...)...); err != nil {
		t.Fatal(err)
	}

	return db
}

func seedBase(t *testing.T, db *sql.DB) testSeed {
	t.Helper()
	now := nowTimestamp()
	seed := testSeed{
		OwnerID:         uuid.NewString(),
		OutsiderID:      uuid.NewString(),
		TeamNamespaceID: uuid.NewString(),
		ProjectID:       uuid.NewString(),
	}
	insert := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	insert(`INSERT INTO users (id, username, email, password_hash, created_at) VALUES (?, ?, ?, ?, ?)`,
		seed.OwnerID, "owner", "owner@example.com", "hash", now)
	insert(`INSERT INTO users (id, username, email, password_hash, created_at) VALUES (?, ?, ?, ?, ?)`,
		seed.OutsiderID, "outsider", "outsider@example.com", "hash", now)
	insert(`INSERT INTO teams (id, slug, name, created_at) VALUES (?, ?, ?, ?)`,
		seed.TeamNamespaceID, "test-org", "Test Org", now)
	insert(`INSERT INTO memberships (id, team_id, user_id, role, created_at) VALUES (?, ?, ?, ?, ?)`,
		uuid.NewString(), seed.TeamNamespaceID, seed.OwnerID, "owner", now)
	insert(`INSERT INTO projects (id, team_id, slug, name, created_at) VALUES (?, ?, ?, ?, ?)`,
		seed.ProjectID, seed.TeamNamespaceID, "test-project", "Test Project", now)
	return seed
}

func insertActiveRepository(t *testing.T, db *sql.DB, seed testSeed, visibility string) (string, string) {
	t.Helper()
	id := uuid.NewString()
	storageID := uuid.NewString()
	loreID := "lore-" + uuid.NewString()
	if _, err := db.Exec(`
		INSERT INTO repositories
			(id, project_id, storage_id, owner_id, slug, visibility, lore_repository_id,
			 lore_remote_name, provisioning_state, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'active', ?)`,
		id, seed.ProjectID, storageID, seed.OwnerID, "repo-"+id[:8], visibility,
		loreID, "owner/repo-"+id[:8], nowTimestamp()); err != nil {
		t.Fatal(err)
	}
	return id, storageID
}

type fakeCLI struct {
	mu        sync.Mutex
	createID  string
	createErr error
	run       func(ctx context.Context, dir string, offline bool, args []string) (string, error)
	calls     []string
}

func (f *fakeCLI) Create(_ context.Context, dir, name string) (string, error) {
	f.mu.Lock()
	f.calls = append(f.calls, "create "+dir+" "+name)
	f.mu.Unlock()
	if f.createErr != nil {
		return "", f.createErr
	}
	if f.createID == "" {
		return "fake-lore-id", nil
	}
	return f.createID, nil
}

func (f *fakeCLI) ID(_ context.Context, _ string) (string, error) {
	if f.createID == "" {
		return "fake-lore-id", nil
	}
	return f.createID, nil
}

func (f *fakeCLI) Run(ctx context.Context, dir string, offline bool, args ...string) (string, error) {
	f.mu.Lock()
	f.calls = append(f.calls, strings.Join(args, " "))
	f.mu.Unlock()
	if f.run != nil {
		return f.run(ctx, dir, offline, args)
	}
	return `{"tagName":"complete","data":{"status":0,"error":{"errorCode":0,"message":""}}}`, nil
}

func newTestMux(t *testing.T, db *sql.DB, cli LoreCLI, root string) *http.ServeMux {
	t.Helper()
	mux := http.NewServeMux()
	RegisterWithCLI(mux, db, testUserID, cli, root)
	return mux
}

func request(t *testing.T, mux http.Handler, method, path, userID string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var payload *strings.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		payload = strings.NewReader(string(encoded))
	} else {
		payload = strings.NewReader("")
	}
	req := httptest.NewRequest(method, path, payload)
	if userID != "" {
		req.Header.Set("X-Test-User", userID)
	}
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var value T
	if err := json.Unmarshal(rec.Body.Bytes(), &value); err != nil {
		t.Fatalf("decode %s: %v", rec.Body.String(), err)
	}
	return value
}

func TestRepositoryLifecycleAndPermissions(t *testing.T) {
	db := newTestDB(t)
	seed := seedBase(t, db)
	root := t.TempDir()
	cli := &fakeCLI{createID: "official-shaped-id"}
	mux := newTestMux(t, db, cli, root)

	// Private repository creation provisions through the CLI.
	rec := request(t, mux, http.MethodPost, "/api/v1/projects/"+seed.ProjectID+"/repos", seed.OwnerID,
		map[string]string{"slug": "private-repo", "visibility": "private"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create status = %d, body = %s", rec.Code, rec.Body)
	}
	created := decode[repositoryResponse](t, rec)
	if created.ProvisioningState != "active" || created.LoreRemoteURL != nil {
		t.Fatalf("unexpected provisioning response: %+v", created)
	}
	if created.Owner != "owner" || created.LoreRemoteName != "owner/private-repo" {
		t.Fatalf("unexpected identity: %+v", created)
	}
	var storageID string
	if err := db.QueryRow(`SELECT storage_id, provisioning_state, lore_repository_id FROM repositories WHERE id = ?`,
		created.ID).Scan(&storageID, new(string), new(string)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, storageID)); err != nil {
		t.Fatalf("workspace was not created: %v", err)
	}

	// Private repo is hidden from anonymous and non-member callers.
	if rec := request(t, mux, http.MethodGet, "/api/v1/repos/"+created.ID, "", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("anonymous private get = %d", rec.Code)
	}
	if rec := request(t, mux, http.MethodGet, "/api/v1/repos/"+created.ID, seed.OutsiderID, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("outsider private get = %d", rec.Code)
	}
	if rec := request(t, mux, http.MethodGet, "/api/v1/repos/"+created.ID, seed.OwnerID, nil); rec.Code != http.StatusOK {
		t.Fatalf("owner private get = %d", rec.Code)
	}

	// Add outsider as a reader; that grants private read but not admin.
	rec = request(t, mux, http.MethodPost, "/api/v1/repos/"+created.ID+"/collaborators", seed.OwnerID,
		map[string]string{"user_id": seed.OutsiderID, "role": "read"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("add collaborator = %d, body = %s", rec.Code, rec.Body)
	}
	if rec := request(t, mux, http.MethodGet, "/api/v1/repos/"+created.ID, seed.OutsiderID, nil); rec.Code != http.StatusOK {
		t.Fatalf("collaborator private get = %d", rec.Code)
	}
	if rec := request(t, mux, http.MethodPatch, "/api/v1/repos/"+created.ID, seed.OutsiderID,
		map[string]string{"slug": "hijacked", "visibility": "public"}); rec.Code != http.StatusForbidden {
		t.Fatalf("collaborator update = %d", rec.Code)
	}
	if rec := request(t, mux, http.MethodDelete, "/api/v1/repos/"+created.ID+"/collaborators/"+seed.OutsiderID,
		seed.OwnerID, nil); rec.Code != http.StatusNoContent {
		t.Fatalf("remove collaborator = %d", rec.Code)
	}
	if rec := request(t, mux, http.MethodGet, "/api/v1/repos/"+created.ID, seed.OutsiderID, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("removed collaborator private get = %d", rec.Code)
	}

	// Public repo remains visible anonymously.
	rec = request(t, mux, http.MethodPost, "/api/v1/projects/"+seed.ProjectID+"/repos", seed.OwnerID,
		map[string]string{"slug": "public-repo", "visibility": "public"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("public create = %d, body = %s", rec.Code, rec.Body)
	}
	public := decode[repositoryResponse](t, rec)
	if rec := request(t, mux, http.MethodGet, "/api/v1/repos/"+public.ID, "", nil); rec.Code != http.StatusOK {
		t.Fatalf("anonymous public get = %d", rec.Code)
	}
	if rec := request(t, mux, http.MethodGet, "/api/v1/repos/by-path/owner/public-repo", "", nil); rec.Code != http.StatusOK {
		t.Fatalf("anonymous by-path public get = %d", rec.Code)
	}

	// Project list filters by visibility for non-members.
	list := decode[[]repositoryResponse](t, request(t, mux, http.MethodGet,
		"/api/v1/projects/"+seed.ProjectID+"/repos", seed.OutsiderID, nil))
	if len(list) != 1 || list[0].ID != public.ID {
		t.Fatalf("non-member project list = %+v", list)
	}
	list = decode[[]repositoryResponse](t, request(t, mux, http.MethodGet,
		"/api/v1/projects/"+seed.ProjectID+"/repos", seed.OwnerID, nil))
	if len(list) != 2 {
		t.Fatalf("member project list = %+v", list)
	}

	// Owner can update and delete.
	rec = request(t, mux, http.MethodPatch, "/api/v1/repos/"+public.ID, seed.OwnerID,
		map[string]string{"slug": "renamed", "visibility": "private"})
	if rec.Code != http.StatusOK {
		t.Fatalf("owner update = %d, body = %s", rec.Code, rec.Body)
	}
	if rec := request(t, mux, http.MethodDelete, "/api/v1/repos/"+public.ID, seed.OutsiderID, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("outsider delete = %d", rec.Code)
	}
	if rec := request(t, mux, http.MethodDelete, "/api/v1/repos/"+public.ID, seed.OwnerID,
		map[string]string{"confirm": "renamed"}); rec.Code != http.StatusNoContent {
		t.Fatalf("owner delete = %d, body = %s", rec.Code, rec.Body)
	}
}

func TestBrowseAndCommitWithLoreEvents(t *testing.T) {
	db := newTestDB(t)
	seed := seedBase(t, db)
	repoID, storageID := insertActiveRepository(t, db, seed, "public")
	root := t.TempDir()
	workspace := filepath.Join(root, storageID)
	if err := os.MkdirAll(workspace, 0o755); err != nil {
		t.Fatal(err)
	}

	fileContent := "hello readme\n"
	cli := &fakeCLI{run: func(_ context.Context, dir string, _ bool, args []string) (string, error) {
		joined := strings.Join(args, " ")
		switch {
		case strings.Contains(joined, "repository dump"):
			wantDepth := "1"
			if argValue(args, "--path") != "" {
				wantDepth = "2"
			}
			if depth := argValue(args, "--max-depth"); depth != wantDepth {
				t.Fatalf("tree requests Lore dump depth %q; want %q", depth, wantDepth)
			}
			return strings.Join([]string{
				`{"tagName":"repositoryStateDumpNode","data":{"name":"README.md","mode":0,"flags":89,"typeData":"addr abc"}}`,
				`{"tagName":"repositoryStateDumpNode","data":{"name":"sub/","mode":0,"flags":88,"typeData":"child 2"}}`,
				`{"tagName":"repositoryStateDumpNode","data":{"name":"sub/nested.txt","mode":0,"flags":89,"typeData":"addr def"}}`,
				`{"tagName":"complete","data":{"status":0,"error":{"errorCode":0,"message":""}}}`,
			}, "\n"), nil
		case strings.Contains(joined, "history"):
			return strings.Join([]string{
				`{"tagName":"revisionHistoryEntry","data":{"revision":"rev-2","revisionNumber":2}}`,
				`{"tagName":"metadata","data":{"key":"message","value":{"tagName":"string","data":"second commit"}}}`,
				`{"tagName":"revisionHistoryEntry","data":{"revision":"rev-1","revisionNumber":1}}`,
				`{"tagName":"metadata","data":{"key":"message","value":{"tagName":"string","data":"first commit"}}}`,
				`{"tagName":"complete","data":{"status":0,"error":{"errorCode":0,"message":""}}}`,
			}, "\n"), nil
		case strings.Contains(joined, "file write"):
			content := fileContent
			switch argValue(args, "--path") {
			case "README.md":
			case "sub/nested/readme.md":
				content = "only the requested folder\n"
			default:
				return "", errors.New("file not found")
			}
			output := ""
			for i, arg := range args {
				if arg == "--output" && i+1 < len(args) {
					output = args[i+1]
				}
			}
			if output == "" {
				return "", errors.New("missing output")
			}
			if err := os.WriteFile(output, []byte(content), 0o600); err != nil {
				return "", err
			}
			return `{"tagName":"complete","data":{"status":0,"error":{"errorCode":0,"message":""}}}`, nil
		case strings.Contains(joined, "stage"):
			return `{"tagName":"fileStageEnd","data":{"count":{"totalCount":1}}}` + "\n" +
				`{"tagName":"complete","data":{"status":0,"error":{"errorCode":0,"message":""}}}`, nil
		case strings.Contains(joined, "commit"):
			return strings.Join([]string{
				`{"tagName":"revisionCommitRevision","data":{"revision":"committed-revision"}}`,
				`{"tagName":"complete","data":{"status":0,"error":{"errorCode":0,"message":""}}}`,
			}, "\n"), nil
		default:
			return "", fmt.Errorf("unexpected lore args: %v", args)
		}
	}}
	mux := newTestMux(t, db, cli, root)

	tree := decode[treeResponse](t, request(t, mux, http.MethodGet,
		"/api/v1/repos/"+repoID+"/tree", seed.OwnerID, nil))
	if len(tree.Entries) != 2 || tree.Entries[0].Path != "README.md" || tree.Entries[0].Kind != "file" ||
		tree.Entries[1].Path != "sub" || tree.Entries[1].Kind != "dir" {
		t.Fatalf("tree = %+v", tree)
	}
	nested := decode[treeResponse](t, request(t, mux, http.MethodGet,
		"/api/v1/repos/"+repoID+"/tree?path=sub", seed.OwnerID, nil))
	if len(nested.Entries) != 1 || nested.Entries[0].Path != "sub/nested.txt" || nested.Entries[0].Kind != "file" {
		t.Fatalf("nested tree = %+v", nested)
	}
	if rec := request(t, mux, http.MethodGet, "/api/v1/repos/"+repoID+"/tree?path=../escape", seed.OwnerID, nil); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("traversal tree = %d", rec.Code)
	}

	history := decode[historyResponse](t, request(t, mux, http.MethodGet,
		"/api/v1/repos/"+repoID+"/history?limit=2", seed.OwnerID, nil))
	if len(history.Entries) != 2 || history.Entries[0].Summary != "second commit" ||
		history.Entries[1].Summary != "first commit" || !history.HasMore || history.Total != 2 {
		t.Fatalf("history = %+v", history)
	}

	file := decode[fileResponse](t, request(t, mux, http.MethodGet,
		"/api/v1/repos/"+repoID+"/file?path=README.md", seed.OwnerID, nil))
	if file.Content != fileContent || file.IsBinary || file.Path != "README.md" {
		t.Fatalf("file = %+v", file)
	}

	readme := decode[readmeResponse](t, request(t, mux, http.MethodGet,
		"/api/v1/repos/"+repoID+"/readme", seed.OwnerID, nil))
	if readme.Content != fileContent || readme.Path != "README.md" || readme.Revision != history.Entries[0].Revision {
		t.Fatalf("readme = %+v", readme)
	}

	pin := strings.Repeat("a", 64)
	readmeRoute := "/api/v1/repos/" + repoID + "/readme"
	folder := decode[readmeResponse](t, request(t, mux, http.MethodGet,
		readmeRoute+"?path=sub%2Fnested&revision="+pin, seed.OwnerID, nil))
	if folder.Path != "sub/nested/readme.md" || folder.Content != "only the requested folder\n" || folder.Revision != pin {
		t.Fatalf("folder README = %+v", folder)
	}
	missing := request(t, mux, http.MethodGet, readmeRoute+"?path=sub", seed.OwnerID, nil)
	if missing.Code != http.StatusNotFound {
		t.Fatalf("folder without its own README = %d, %s", missing.Code, missing.Body)
	}
	invalid := request(t, mux, http.MethodGet, readmeRoute+"?path=sub%2F..", seed.OwnerID, nil)
	if invalid.Code != http.StatusUnprocessableEntity {
		t.Fatalf("invalid README folder = %d, %s", invalid.Code, invalid.Body)
	}

	commit := decode[commitResponse](t, request(t, mux, http.MethodPost,
		"/api/v1/repos/"+repoID+"/commit", seed.OwnerID,
		map[string]any{"message": "change readme", "files": []string{"README.md"}}))
	if commit.Revision != "committed-revision" || commit.Message != "change readme" {
		t.Fatalf("commit = %+v", commit)
	}
	if rec := request(t, mux, http.MethodPost, "/api/v1/repos/"+repoID+"/commit", seed.OwnerID,
		map[string]any{"message": "bad", "files": []string{"../escape"}}); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("traversal commit = %d", rec.Code)
	}

	// A guest has view access but not push access.
	if _, err := db.Exec(`INSERT INTO memberships (id, team_id, user_id, role, created_at) VALUES (?, ?, ?, 'guest', ?)`,
		uuid.NewString(), seed.TeamNamespaceID, seed.OutsiderID, nowTimestamp()); err != nil {
		t.Fatal(err)
	}
	if rec := request(t, mux, http.MethodPost, "/api/v1/repos/"+repoID+"/commit", seed.OutsiderID,
		map[string]any{"message": "denied", "files": []string{"README.md"}}); rec.Code != http.StatusForbidden {
		t.Fatalf("guest commit = %d", rec.Code)
	}
}

func TestHistoryFallsBackToLatestRevision(t *testing.T) {
	db := newTestDB(t)
	seed := seedBase(t, db)
	repoID, _ := insertActiveRepository(t, db, seed, "public")
	cli := &fakeCLI{run: func(_ context.Context, _ string, _ bool, args []string) (string, error) {
		joined := strings.Join(args, " ")
		switch {
		case strings.Contains(joined, "history 1"):
			return strings.Join([]string{
				`{"tagName":"revisionHistoryEntry","data":{"revision":"rev-9","revisionNumber":9}}`,
				`{"tagName":"metadata","data":{"key":"message","value":{"tagName":"string","data":"ninth commit"}}}`,
				`{"tagName":"complete","data":{"status":0,"error":{"errorCode":0,"message":""}}}`,
			}, "\n"), nil
		case strings.Contains(joined, "history"):
			return "", errors.New("older revision state is not local")
		default:
			return "", fmt.Errorf("unexpected lore args: %v", args)
		}
	}}
	mux := newTestMux(t, db, cli, t.TempDir())

	history := decode[historyResponse](t, request(t, mux, http.MethodGet,
		"/api/v1/repos/"+repoID+"/history?limit=10", seed.OwnerID, nil))
	if history.Total != 9 || len(history.Entries) != 1 || history.Entries[0].Summary != "ninth commit" {
		t.Fatalf("history = %+v", history)
	}
}

func TestBrowseRequiresLore(t *testing.T) {
	db := newTestDB(t)
	seed := seedBase(t, db)
	repoID, _ := insertActiveRepository(t, db, seed, "public")
	mux := newTestMux(t, db, nil, t.TempDir())

	for _, path := range []string{"/tree", "/file?path=README.md", "/history", "/readme"} {
		rec := request(t, mux, http.MethodGet, "/api/v1/repos/"+repoID+path, seed.OwnerID, nil)
		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("%s without lore = %d", path, rec.Code)
		}
	}
}

func TestOfficialLoreCLI(t *testing.T) {
	binary := os.Getenv("SOURCELAB_TEST_LORE")
	if binary == "" {
		t.Skip("set SOURCELAB_TEST_LORE to the official Lore executable")
	}
	cli, err := lore.Open(binary)
	if err != nil {
		t.Fatal(err)
	}
	db := newTestDB(t)
	seed := seedBase(t, db)
	root := t.TempDir()
	mux := http.NewServeMux()
	Register(mux, db, testUserID, cli, root)

	rec := request(t, mux, http.MethodPost, "/api/v1/projects/"+seed.ProjectID+"/repos", seed.OwnerID,
		map[string]string{"slug": "integration-repo", "visibility": "public"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create = %d, body = %s", rec.Code, rec.Body)
	}
	created := decode[repositoryResponse](t, rec)
	if created.ProvisioningState != "active" {
		t.Fatalf("official create response = %+v", created)
	}

	var storageID string
	var loreID sql.NullString
	if err := db.QueryRow(`SELECT storage_id, lore_repository_id FROM repositories WHERE id = ?`,
		created.ID).Scan(&storageID, &loreID); err != nil {
		t.Fatal(err)
	}
	if !loreID.Valid || loreID.String == "" {
		t.Fatal("official create did not persist a Lore repository ID")
	}
	workspace := filepath.Join(root, storageID)
	if err := os.WriteFile(filepath.Join(workspace, "README.md"), []byte("# Integration\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	rec = request(t, mux, http.MethodPost, "/api/v1/repos/"+created.ID+"/commit", seed.OwnerID,
		map[string]any{"message": "initial commit", "files": []string{"README.md"}})
	if rec.Code != http.StatusOK {
		t.Fatalf("official commit = %d, body = %s", rec.Code, rec.Body)
	}
	commit := decode[commitResponse](t, rec)
	if commit.Revision == "" {
		t.Fatalf("official commit did not return a revision: %+v", commit)
	}
	var actor, title, origin string
	if err := db.QueryRow(`SELECT actor_id, title, origin FROM work_lore_revisions WHERE repository_id = ? AND revision = ?`,
		created.ID, commit.Revision).Scan(&actor, &title, &origin); err != nil {
		t.Fatalf("read activity recorded for official commit: %v", err)
	}
	if actor != seed.OwnerID || title != "initial commit" || origin != "web" {
		t.Fatalf("recorded commit activity = actor %q, title %q, origin %q", actor, title, origin)
	}

	readme := decode[readmeResponse](t, request(t, mux, http.MethodGet,
		"/api/v1/repos/"+created.ID+"/readme", seed.OwnerID, nil))
	if readme.Content != "# Integration\n" || readme.Revision != commit.Revision {
		t.Fatalf("official readme = %+v", readme)
	}
	tree := decode[treeResponse](t, request(t, mux, http.MethodGet,
		"/api/v1/repos/"+created.ID+"/tree", seed.OwnerID, nil))
	found := false
	for _, entry := range tree.Entries {
		if entry.Path == "README.md" && entry.Kind == "file" {
			found = true
		}
	}
	if !found {
		t.Fatalf("official tree = %+v", tree)
	}
	history := decode[historyResponse](t, request(t, mux, http.MethodGet,
		"/api/v1/repos/"+created.ID+"/history", seed.OwnerID, nil))
	if len(history.Entries) == 0 || history.Entries[0].Summary != "initial commit" {
		t.Fatalf("official history = %+v", history)
	}

	// The first file read resolves and returns an immutable revision hash.
	initial := decode[fileResponse](t, request(t, mux, http.MethodGet,
		"/api/v1/repos/"+created.ID+"/file?path=README.md", seed.OwnerID, nil))
	if initial.Content != "# Integration\n" || initial.Revision != commit.Revision {
		t.Fatalf("official file = %+v, commit = %+v", initial, commit)
	}
	raw := request(t, mux, http.MethodGet,
		"/api/v1/repos/"+created.ID+"/raw?path=README.md", seed.OwnerID, nil)
	if raw.Code != http.StatusOK || raw.Body.String() != "# Integration\n" {
		t.Fatalf("official raw = %d, body = %q", raw.Code, raw.Body.String())
	}
	if raw.Header().Get("Content-Type") != "text/plain; charset=utf-8" ||
		raw.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("official raw headers = %v", raw.Header())
	}

	// A later push must not invalidate the revision-specific permalink.
	png := []byte{0x89, 'P', 'N', 'G', 0x00, 0x1a, 0x00, 0x00}
	if err := os.WriteFile(filepath.Join(workspace, "README.md"), []byte("# Updated\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workspace, "logo.png"), png, 0o600); err != nil {
		t.Fatal(err)
	}
	rec = request(t, mux, http.MethodPost, "/api/v1/repos/"+created.ID+"/commit", seed.OwnerID,
		map[string]any{"message": "second commit", "files": []string{"README.md", "logo.png"}})
	if rec.Code != http.StatusOK {
		t.Fatalf("official second commit = %d, body = %s", rec.Code, rec.Body)
	}

	historical := decode[fileResponse](t, request(t, mux, http.MethodGet,
		"/api/v1/repos/"+created.ID+"/file?path=README.md&revision="+commit.Revision, seed.OwnerID, nil))
	if historical.Content != "# Integration\n" || historical.Revision != commit.Revision {
		t.Fatalf("official historical file = %+v", historical)
	}
	historicalRaw := request(t, mux, http.MethodGet,
		"/api/v1/repos/"+created.ID+"/raw?path=README.md&revision="+commit.Revision, seed.OwnerID, nil)
	if historicalRaw.Body.String() != "# Integration\n" {
		t.Fatalf("official historical raw = %q", historicalRaw.Body.String())
	}

	binaryFile := decode[fileResponse](t, request(t, mux, http.MethodGet,
		"/api/v1/repos/"+created.ID+"/file?path=logo.png", seed.OwnerID, nil))
	if !binaryFile.IsBinary || binaryFile.MIME != "image/png" || binaryFile.Size != int64(len(png)) {
		t.Fatalf("official binary file = %+v", binaryFile)
	}
	binaryRaw := request(t, mux, http.MethodGet,
		"/api/v1/repos/"+created.ID+"/raw?path=logo.png", seed.OwnerID, nil)
	if binaryRaw.Header().Get("Content-Type") != "image/png" ||
		!strings.HasPrefix(binaryRaw.Header().Get("Content-Disposition"), "inline") {
		t.Fatalf("official binary raw headers = %v", binaryRaw.Header())
	}
	if binaryRaw.Body.String() != string(png) {
		t.Fatal("official binary raw bytes differ")
	}
}
