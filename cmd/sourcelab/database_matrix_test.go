package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/cijob"
	"github.com/Open-VCS/SourceLab/internal/lore"
	"github.com/Open-VCS/SourceLab/internal/repositoryhook"
	"github.com/Open-VCS/SourceLab/internal/store"
)

// TestDatabaseMatrix exercises the same database opening/migration code as
// serve and the same HTTP handlers. It does not start the native Lore server.
// It can only connect to a file in t.TempDir() or a disposable service on
// 127.0.0.1 with the fixed test-only database name and credentials below.
func TestDatabaseMatrix(t *testing.T) {
	engine := os.Getenv("SOURCELAB_TEST_DATABASE_ENGINE")
	if engine == "" {
		t.Skip("run the database integration matrix or set SOURCELAB_TEST_DATABASE_ENGINE")
	}

	ctx := context.Background()
	dbURL, dialect, major := databaseMatrixTarget(t, engine)
	t.Setenv("SOURCELAB_PUBLIC_URL", "http://localhost:8080")
	t.Setenv("SOURCELAB_DATA_DIR", t.TempDir())
	t.Setenv("SOURCELAB_DATABASE_URL", dbURL)
	cfg := loadConfig()
	if cfg.databaseURL != dbURL {
		t.Fatal("configuration did not select the disposable database")
	}
	// Fail before modifying the schema if the supplied service is not fresh.
	databaseMatrixRequireFresh(t, ctx, dbURL)
	if err := cmdMigrate(ctx, cfg); err != nil {
		t.Fatalf("first startup migration: %v", err)
	}

	repoRoot := t.TempDir()
	start := func() (*sql.DB, http.Handler) {
		t.Helper()
		db, err := openMigratedDatabase(ctx, cfg)
		if err != nil {
			t.Fatalf("open migrated database: %v", err)
		}
		t.Cleanup(func() { _ = db.Close() })
		return db, application(lore.CLI{}, db, "", repoRoot)
	}

	db, handler := start()
	databaseMatrixAssertEngine(t, db, engine, dialect, major)
	t.Run("repository CI lease fence", func(t *testing.T) { databaseMatrixCIConcurrency(t, db, dbURL, engine) })
	present, total, err := store.SchemaStatus(ctx, db)
	if err != nil || total == 0 || present != total {
		t.Fatalf("schema tables = %d/%d, error = %v", present, total, err)
	}
	var users int
	if err := db.QueryRow("SELECT COUNT(*) FROM users").Scan(&users); err != nil || users != 0 {
		t.Fatalf("expected an empty disposable database before registering users, count = %d, error = %v", users, err)
	}

	t.Run("external CI artifact receipts", func(t *testing.T) {
		testCIArtifactDatabaseReceipts(t, db)
	})

	request := func(method, path, body string, cookies []*http.Cookie, status int) *httptest.ResponseRecorder {
		return databaseMatrixRequest(t, handler, method, path, body, cookies, status)
	}

	const password = "database-matrix-test-password"
	register := func(username string, wantAdmin bool) []*http.Cookie {
		t.Helper()
		payload := fmt.Sprintf(`{"username":%q,"email":%q,"password":%q}`, username, username+"@example.test", password)
		body := request(http.MethodPost, "/api/v1/auth/register", payload, nil, http.StatusCreated)
		var response struct {
			User struct {
				Username string `json:"username"`
				IsAdmin  bool   `json:"is_admin"`
			} `json:"user"`
		}
		if err := json.Unmarshal(body.Body.Bytes(), &response); err != nil || response.User.Username != username || response.User.IsAdmin != wantAdmin {
			t.Fatalf("registration for %s: got %+v, want administrator = %t, error = %v", username, response, wantAdmin, err)
		}
		return body.Result().Cookies()
	}

	admin := register("matrix-admin", true)
	member := register("matrix-member", false)
	databaseMatrixCreatePrivateRepository(t, db)
	trendStore, err := store.OpenGORMFromDB(db)
	if err != nil {
		t.Fatal(err)
	}
	sampled := time.Now().UTC().Add(-time.Hour)
	if err := store.CaptureUsageTrend(ctx, trendStore, sampled); err != nil {
		t.Fatalf("record instance usage on %s: %v", engine, err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close original pool: %v", err)
	}
	db, handler = start() // Migrate again over live rows and create fresh handlers.
	request(http.MethodGet, "/api/v1/auth/me", "", member, http.StatusOK)
	request(http.MethodGet, "/api/v1/admin/settings", "", member, http.StatusForbidden)
	request(http.MethodGet, "/api/v1/admin/settings", "", nil, http.StatusUnauthorized)
	request(http.MethodGet, "/api/v1/admin/settings", "", admin, http.StatusOK)
	const teamPath = "/api/v1/admin/teams?q=database%20matrix"
	request(http.MethodGet, teamPath, "", member, http.StatusForbidden)
	request(http.MethodGet, teamPath, "", nil, http.StatusUnauthorized)
	directory := request(http.MethodGet, teamPath, "", admin, http.StatusOK)
	var teamDirectory struct {
		Items []struct {
			Slug         string `json:"slug"`
			Repositories int    `json:"repository_count"`
		}
	}
	if err := json.Unmarshal(directory.Body.Bytes(), &teamDirectory); err != nil || len(teamDirectory.Items) != 1 ||
		teamDirectory.Items[0].Slug != "matrix-org" || teamDirectory.Items[0].Repositories != 1 {
		t.Fatalf("administrative Team directory on %s: %s: %v", engine, directory.Body, err)
	}
	const trendsPath = "/api/v1/admin/usage-trends"
	request(http.MethodGet, trendsPath, "", member, http.StatusForbidden)
	trends := request(http.MethodGet, trendsPath, "", admin, http.StatusOK)
	var history struct{ Samples []store.UsageTrendPoint }
	if err := json.Unmarshal(trends.Body.Bytes(), &history); err != nil || len(history.Samples) != 1 ||
		!history.Samples[0].SampledAt.Equal(sampled.Truncate(time.Millisecond)) ||
		history.Samples[0].Users != 2 || history.Samples[0].Repositories != 1 || history.Samples[0].AccessGroups != 0 {
		t.Fatalf("durable usage history on %s: %+v: %v", engine, history, err)
	}
	privatePath := "/api/v1/repos/by-path/matrix-admin/private-repo"
	request(http.MethodGet, privatePath, "", admin, http.StatusOK)
	request(http.MethodGet, privatePath, "", member, http.StatusNotFound)
	request(http.MethodGet, privatePath, "", nil, http.StatusNotFound)
	checkPreviewCatalogMatrix(t, request, admin, member)

	// Exercise a real correlated final write gate on every CI database. A legacy
	// issue collaborator may edit an issue board without acquiring repository
	// web/native permission. Both routes must observe demotion immediately.
	var repositoryID, ownerID, memberID string
	for _, row := range []struct {
		query string
		value *string
	}{
		{"SELECT id FROM repositories WHERE slug='private-repo'", &repositoryID},
		{"SELECT id FROM users WHERE username='matrix-admin'", &ownerID},
		{"SELECT id FROM users WHERE username='matrix-member'", &memberID},
	} {
		if err := db.QueryRow(row.query).Scan(row.value); err != nil {
			t.Fatal(err)
		}
	}
	orm, err := store.OpenGORMFromDB(db)
	if err != nil {
		t.Fatal(err)
	}
	t.Run("deployment authority across first target registration", func(t *testing.T) {
		databaseMatrixDeploymentPolicy(t, db, dbURL, engine, dialect, repositoryID)
	})
	t.Run("repository activity counts", func(t *testing.T) {
		activityPath := "/api/v1/repos/" + repositoryID + "/activity"
		request(http.MethodGet, activityPath, "", member, http.StatusNotFound)
		today := time.Now().UTC().Format(time.DateOnly)
		const issueID = "574fcb58-4f81-42ca-ae58-f9e15b23d982"
		if _, err := db.Exec(
			`INSERT INTO issues (id,repository_id,author_id,title,body,state,created_at) VALUES (?,?,?,'Activity fixture','','open',?)`,
			issueID, repositoryID, ownerID, today+"T00:00:00Z",
		); err != nil {
			t.Fatal(err)
		}
		defer func() {
			if _, err := db.Exec("DELETE FROM issues WHERE id=?", issueID); err != nil {
				t.Error(err)
			}
		}()
		response := request(http.MethodGet, activityPath, "", admin, http.StatusOK)
		var report struct {
			Days []struct {
				Date         string `json:"date"`
				IssuesOpened *int64 `json:"issues_opened"`
			} `json:"days"`
		}
		if err := json.Unmarshal(response.Body.Bytes(), &report); err != nil || len(report.Days) != 30 {
			t.Fatalf("repository activity on %s: %s: %v", engine, response.Body, err)
		}
		for _, day := range report.Days {
			if day.Date == today && day.IssuesOpened != nil && *day.IssuesOpened == 1 {
				return
			}
		}
		t.Fatalf("exact date and count absent on %s: %s", engine, response.Body)
	})
	t.Run("watched issue email queue, claim and live delivery fence", func(t *testing.T) {
		databaseMatrixIssueEmail(t, ctx, db, dbURL, repositoryID, ownerID, memberID, admin, member)
	})
	expiredAttempt := cijob.PoolRun{
		ID: "matrix-pipeline", RepositoryID: repositoryID, State: "running",
		RunnerID: "former-runner", Created: sampled.Unix(), LeaseUntil: sampled.Unix(),
	}
	if err := orm.Create(&expiredAttempt).Error; err != nil {
		t.Fatalf("record expired attempt on %s: %v", engine, err)
	}
	pipelines := request(http.MethodGet, "/api/v1/admin/background-jobs?queue=ci&state=queued", "", admin, http.StatusOK)
	var queue struct{ Jobs []cijob.PoolRun }
	if err := json.Unmarshal(pipelines.Body.Bytes(), &queue); err != nil || len(queue.Jobs) != 1 ||
		queue.Jobs[0].ID != expiredAttempt.ID || queue.Jobs[0].RunnerID != "" || queue.Jobs[0].State != "queued" {
		t.Fatalf("queued pipeline filter on %s: %s: %v", engine, pipelines.Body, err)
	}
	t.Run("paused pipeline schedule diagnostics", func(t *testing.T) {
		row := cijob.PipelineSchedule{
			RepositoryID: repositoryID, NativeID: strings.Repeat("a", 32), ActorID: ownerID, Branch: strings.Repeat("b", 32),
			IntervalMinutes: 30, LastAt: sampled.Unix(), LastResult: "branch_unavailable", NextAt: sampled.Unix() + 1800, Paused: true,
		}
		if err := orm.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := orm.Delete(&row).Error; err != nil {
				t.Error(err)
			}
		})
		const path = "/api/v1/admin/background-jobs?queue=pipeline_schedules&state=branch_unavailable"
		databaseMatrixRequest(t, handler, http.MethodGet, path, "", member, http.StatusForbidden)
		for _, paused := range []bool{true, false} {
			if !paused {
				if err := orm.Model(&row).Update("paused", false).Error; err != nil {
					t.Fatal(err)
				}
			}
			response := databaseMatrixRequest(t, handler, http.MethodGet, path, "", admin, http.StatusOK)
			var payload struct {
				Jobs []struct {
					ID             string `json:"id"`
					State          string `json:"state"`
					TimeUnix       int64  `json:"time_unix"`
					LastDecision   *int64 `json:"last_decision_unix"`
					SchedulePaused *bool  `json:"schedule_paused"`
				} `json:"jobs"`
			}
			if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil || len(payload.Jobs) != 1 {
				t.Fatalf("schedule projection on %s: %s: %v", engine, response.Body, err)
			}
			listed := payload.Jobs[0]
			if listed.ID != repositoryID || listed.State != row.LastResult || listed.TimeUnix != row.NextAt ||
				listed.LastDecision == nil || *listed.LastDecision != row.LastAt || listed.SchedulePaused == nil || *listed.SchedulePaused != paused {
				t.Fatalf("schedule pause=%v on %s: %s", paused, engine, response.Body)
			}
		}
	})
	runner := cijob.Runner{ID: "matrix-runner", RepositoryID: repositoryID}
	check := cijob.Job{
		ID: "matrix-revision-check", RunnerID: runner.ID, State: "running",
		Created: sampled.Unix(), LeaseUntil: sampled.Unix(),
	}
	if err := orm.Create(&runner).Error; err != nil {
		t.Fatalf("record revision check runner on %s: %v", engine, err)
	}
	if err := orm.Create(&check).Error; err != nil {
		t.Fatalf("record expired revision check on %s: %v", engine, err)
	}
	checks := request(http.MethodGet, "/api/v1/admin/background-jobs?queue=revision_checks&state=queued", "", admin, http.StatusOK)
	queue.Jobs = nil
	if err := json.Unmarshal(checks.Body.Bytes(), &queue); err != nil || len(queue.Jobs) != 1 ||
		queue.Jobs[0].ID != check.ID || queue.Jobs[0].RunnerID != runner.ID || queue.Jobs[0].State != "queued" {
		t.Fatalf("queued revision check filter on %s: %s: %v", engine, checks.Body, err)
	}
	expiredDelivery := repositoryhook.Delivery{
		ID: "matrix-delivery", SourceRepositoryID: repositoryID, State: "sending",
		CreatedAt: sampled.Unix(), LeaseUntil: sampled.Unix(), LeaseID: "private-webhook-lease",
	}
	if err := orm.Create(&expiredDelivery).Error; err != nil {
		t.Fatalf("record expired webhook send on %s: %v", engine, err)
	}
	webhooks := request(http.MethodGet, "/api/v1/admin/background-jobs?queue=webhooks&state=queued", "", admin, http.StatusOK)
	queue.Jobs = nil
	if err := json.Unmarshal(webhooks.Body.Bytes(), &queue); err != nil || len(queue.Jobs) != 1 ||
		queue.Jobs[0].ID != expiredDelivery.ID || queue.Jobs[0].RepositoryID != repositoryID || queue.Jobs[0].State != "queued" ||
		strings.Contains(webhooks.Body.String(), expiredDelivery.LeaseID) {
		t.Fatalf("queued webhook filter on %s: %s: %v", engine, webhooks.Body, err)
	}
	const collaboratorID = "883c97ee-1dbe-456c-a274-7318496c4191"
	const boardIssueID = "574fcb58-4f81-42ca-ae58-f9e15b23d981"
	const aclTime = "2026-12-08T12:00:00Z"
	for _, stmt := range []struct {
		query  string
		values []any
	}{
		{`INSERT INTO repository_collaborators (id,repository_id,user_id,role,created_at) VALUES (?,?,?,'developer',?)`,
			[]any{collaboratorID, repositoryID, memberID, aclTime}},
		{`INSERT INTO issues (id,repository_id,author_id,title,body,state,created_at) VALUES (?,?,?,'Matrix issue','','open',?)`,
			[]any{boardIssueID, repositoryID, ownerID, aclTime}},
	} {
		if _, err := db.Exec(stmt.query, stmt.values...); err != nil {
			t.Fatal(err)
		}
	}
	boardPath := "/api/v1/repos/" + repositoryID + "/issue-board"
	request(http.MethodGet, privatePath, "", member, http.StatusNotFound)
	request(http.MethodGet, boardPath, "", member, http.StatusOK)
	request(http.MethodPatch, boardPath, fmt.Sprintf(`{"revision":0,"operation":"add","issue_id":%q,"lane":"todo"}`, boardIssueID), member, http.StatusOK)
	if _, err := db.Exec("UPDATE repository_collaborators SET role='read' WHERE id=?", collaboratorID); err != nil {
		t.Fatal(err)
	}
	request(http.MethodGet, privatePath, "", member, http.StatusOK)
	request(http.MethodPatch, boardPath, fmt.Sprintf(`{"revision":1,"operation":"remove","issue_id":%q}`, boardIssueID), member, http.StatusForbidden)

	t.Run("repository issue and pull filtered numbered pages", func(t *testing.T) {
		verifyRepositoryWorkPages(t, db, handler, admin, repositoryID, ownerID)
	})

	t.Run("typed repository issue fields", func(t *testing.T) {
		databaseMatrixIssueFields(t, handler, admin, member, repositoryID, boardIssueID)
	})
	t.Run("managed native deletion acknowledgement across restart", func(t *testing.T) {
		databaseMatrixNativeDeletionReceipt(t, db, dbURL, admin, repositoryID, ownerID)
	})

	t.Run("same repository blocking dependencies", func(t *testing.T) {
		issues := "/api/v1/repos/" + repositoryID + "/issues"
		create := func(title string) string {
			t.Helper()
			result := request(http.MethodPost, issues, fmt.Sprintf(`{"title":%q,"body":""}`, title), admin, http.StatusCreated)
			var item struct{ ID string }
			if err := json.Unmarshal(result.Body.Bytes(), &item); err != nil || item.ID == "" {
				t.Fatalf("create issue for dependency: %v: %s", err, result.Body)
			}
			return item.ID
		}
		a, b := create("Blocking fixture A"), create("Blocking fixture B")
		outgoing, incoming := issues+"/"+a+"/dependencies", issues+"/"+b+"/dependencies"
		request(http.MethodPost, outgoing+"/blocks/"+b, "{}", admin, http.StatusNoContent)
		request(http.MethodPost, incoming+"/blocked_by/"+a, "{}", admin, http.StatusConflict)
		request(http.MethodPost, incoming+"/blocks/"+a, "{}", admin, http.StatusConflict)
		projection := request(http.MethodGet, incoming, "", member, http.StatusOK)
		var view struct {
			BlockedBy []struct{ ID, State string } `json:"blocked_by"`
			CanEdit   bool                         `json:"can_edit"`
		}
		if err := json.Unmarshal(projection.Body.Bytes(), &view); err != nil || view.CanEdit ||
			len(view.BlockedBy) != 1 || view.BlockedBy[0].ID != a || view.BlockedBy[0].State != "open" {
			t.Fatalf("invalid dependency direction or reader view: %v: %s", err, projection.Body)
		}
		request(http.MethodDelete, issues+"/"+a, "{}", admin, http.StatusNoContent)
		var orphan int64
		if err := db.QueryRow("SELECT COUNT(*) FROM issue_dependencies").Scan(&orphan); err != nil || orphan != 0 {
			t.Fatalf("issue deletion left %d dependency rows: %v", orphan, err)
		}
	})

	t.Run("same repository duplicate links", func(t *testing.T) {
		verifyIssueDuplicatesMatrix(t, db, request, admin, member, repositoryID)
	})

	t.Run("issue hierarchy write fence", func(t *testing.T) {
		issueAPI := "/api/v1/repos/" + repositoryID + "/issues"
		create := func(title string) string {
			t.Helper()
			created := request(http.MethodPost, issueAPI, fmt.Sprintf(`{"title":%q,"body":""}`, title), admin, http.StatusCreated)
			var issue struct{ ID string }
			if err := json.Unmarshal(created.Body.Bytes(), &issue); err != nil || issue.ID == "" {
				t.Fatalf("issue fixture: %v %s", err, created.Body)
			}
			return issue.ID
		}
		left, right := create("Hierarchy left issue"), create("Hierarchy right issue")
		path := func(parent, child string) string { return issueAPI + "/" + parent + "/sub-issues/" + child }
		type outcome struct {
			status  int
			details string
		}
		results := make(chan outcome, 2)
		begin := make(chan struct{})
		for _, pair := range [][2]string{{left, right}, {right, left}} {
			go func() {
				<-begin
				r := httptest.NewRequest(http.MethodPut, path(pair[0], pair[1]), nil)
				r.Header.Set("Origin", "http://localhost:8080")
				for _, cookie := range admin {
					r.AddCookie(cookie)
					if cookie.Name == "sourcelab_csrf" {
						r.Header.Set("X-CSRF-Token", cookie.Value)
					}
				}
				w := httptest.NewRecorder()
				handler.ServeHTTP(w, r)
				results <- outcome{w.Code, w.Body.String()}
			}()
		}
		close(begin)
		first, second := <-results, <-results
		if first.status == http.StatusConflict {
			first, second = second, first
		}
		if first.status != http.StatusNoContent || second.status != http.StatusConflict || !strings.Contains(second.details, "cycle") {
			t.Fatalf("reciprocal writes on %s: expected one success and one cycle conflict, got %+v and %+v", engine, first, second)
		}
		var links int
		if err := db.QueryRow("SELECT COUNT(*) FROM issue_parents WHERE repository_id=?", repositoryID).Scan(&links); err != nil || links != 1 {
			t.Fatalf("issue relationships on %s: count=%d error=%v", engine, links, err)
		}
		request(http.MethodDelete, issueAPI+"/"+left, "{}", admin, http.StatusNoContent)
		if err := db.QueryRow("SELECT COUNT(*) FROM issue_parents WHERE repository_id=?", repositoryID).Scan(&links); err != nil || links != 0 {
			t.Fatalf("issue relationship cleanup on %s: count=%d error=%v", engine, links, err)
		}
	})

	// Team grants must work both in the Go ACL preflight and in an atomic
	// correlated write on this actual database engine.
	const teamTeamNamespaceID = "00000000-0000-4000-8000-00000000b001"
	const teamCreatorMembership = "07be8ba4-65b5-46b8-ae26-91abcb61c4f0"
	orgPath := "/api/v1/teams/" + teamTeamNamespaceID
	teamsPath := orgPath + "/access-groups"
	if _, err := db.Exec("INSERT INTO memberships (id,team_id,user_id,role,created_at) VALUES (?,?,?,'owner',?)",
		teamCreatorMembership, teamTeamNamespaceID, ownerID, aclTime); err != nil {
		t.Fatal(err)
	}
	t.Run("Team milestone membership and visible progress", func(t *testing.T) {
		path := orgPath + "/milestones"
		created := request(http.MethodPost, path, `{"title":"Database milestone"}`, admin, http.StatusCreated)
		var result struct{ ID string }
		if err := json.Unmarshal(created.Body.Bytes(), &result); err != nil || result.ID == "" {
			t.Fatalf("bad milestone: %s", created.Body.String())
		}
		linked := path + "/" + result.ID + "/issues/" + boardIssueID
		request(http.MethodPut, linked, "{}", admin, http.StatusOK)
		request(http.MethodPut, linked, "{}", admin, http.StatusOK)
		overview := request(http.MethodGet, path, "", admin, http.StatusOK)
		var view struct {
			Items []struct {
				ID            string
				Total, Closed int
			}
		}
		if err := json.Unmarshal(overview.Body.Bytes(), &view); err != nil || len(view.Items) != 1 || view.Items[0].Total != 1 || view.Items[0].Closed != 0 {
			t.Fatalf("wrong progress: %s", overview.Body.String())
		}
		request(http.MethodGet, path, "", member, http.StatusNotFound)
		request(http.MethodDelete, linked, "{}", admin, http.StatusOK)
		listed := request(http.MethodGet, path+"/"+result.ID+"/issues", "", admin, http.StatusOK)
		if !strings.Contains(listed.Body.String(), `"items":[]`) {
			t.Fatalf("unexpected placement after removal: %s", listed.Body.String())
		}
	})
	var membership struct {
		ID string `json:"id"`
	}
	roster := request(http.MethodPost, orgPath+"/members", `{"username":"matrix-member","role":"guest"}`, admin, http.StatusCreated)
	if err := json.Unmarshal(roster.Body.Bytes(), &membership); err != nil || membership.ID == "" {
		t.Fatalf("team membership fixture: %v %s", err, roster.Body.String())
	}
	const (
		otherOrg     = "00000000-0000-4000-8000-00000000b005"
		otherProject = "00000000-0000-4000-8000-00000000b006"
		otherOrgRepo = "00000000-0000-4000-8000-00000000b007"
	)
	for _, stmt := range []struct {
		query string
		args  []any
	}{
		{`INSERT INTO teams (id,slug,name,created_at) VALUES (?,'other-matrix','Other',?)`, []any{otherOrg, aclTime}},
		{`INSERT INTO projects (id,team_id,slug,name,created_at) VALUES (?,?,'outside','Outside',?)`, []any{otherProject, otherOrg, aclTime}},
		{`INSERT INTO repositories (id,project_id,storage_id,owner_id,slug,visibility,lore_remote_name,provisioning_state,created_at)
		    VALUES (?,?,?,?,'other-repo','private','matrix-admin/other-repo','active',?)`,
			[]any{otherOrgRepo, otherProject, "00000000-0000-4000-8000-00000000b008", ownerID, aclTime}},
	} {
		if _, err := db.Exec(stmt.query, stmt.args...); err != nil {
			t.Fatal(err)
		}
	}
	grant := fmt.Sprintf(`{"name":"Matrix-Team","membership_ids":[%q],"repositories":[{"id":%q,"generation":0}]}`, membership.ID, repositoryID)
	request(http.MethodGet, teamsPath, "", member, http.StatusForbidden)
	request(http.MethodPost, teamsPath, grant, nil, http.StatusUnauthorized)
	badGrant := strings.Replace(grant, repositoryID, otherOrgRepo, 1)
	request(http.MethodPost, teamsPath, badGrant, admin, http.StatusConflict)
	created := request(http.MethodPost, teamsPath, grant, admin, http.StatusCreated)
	var team teamFixtureResponse
	if err := json.Unmarshal(created.Body.Bytes(), &team); err != nil || team.ID == "" || len(team.Repositories) != 1 ||
		team.OwnerMembershipID != teamCreatorMembership || team.CreatorUserID != ownerID {
		t.Fatalf("create team: %v %s", err, created.Body.String())
	}
	list := request(http.MethodGet, teamsPath, "", admin, http.StatusOK)
	for _, value := range []string{team.ID, repositoryID, membership.ID, teamCreatorMembership} {
		if !strings.Contains(list.Body.String(), value) {
			t.Fatalf("missing %s in persisted team list: %s", value, list.Body.String())
		}
	}
	request(http.MethodPost, teamsPath, grant, admin, http.StatusConflict)
	request(http.MethodPatch, boardPath, fmt.Sprintf(`{"revision":1,"operation":"remove","issue_id":%q}`, boardIssueID), member, http.StatusOK)
	request(http.MethodPost, "/api/v1/repos/"+repositoryID+"/access-tokens", `{"name":"must not mint","mode":"mirror_write","expires_in_days":1}`, member, http.StatusForbidden)
	// Transfer team ownership and remove the former team owner explicitly.
	// This preserves the later invitation test: the creator must not already
	// belong to the team when the new teamNamespace owner sends an invitation.
	request(http.MethodPut, teamsPath+"/"+team.ID, fmt.Sprintf(`{"name":"Renamed","revision":%q,"owner_membership_id":%q,"membership_ids":[%q],"repositories":[]}`,
		team.Revision, membership.ID, membership.ID), admin, http.StatusOK)
	request(http.MethodPatch, boardPath, fmt.Sprintf(`{"revision":2,"operation":"add","issue_id":%q,"lane":"todo"}`, boardIssueID), member, http.StatusForbidden)

	// Transfer is atomic on this database and already-open browser sessions
	// consult the new membership roles. The repository's direct owner is unchanged.
	transfer := fmt.Sprintf(`{"membership_id":%q,"confirm_username":"matrix-member"}`, membership.ID)
	request(http.MethodPost, orgPath+"/ownership-transfer", transfer, member, http.StatusForbidden)
	request(http.MethodPost, orgPath+"/ownership-transfer", transfer, admin, http.StatusOK)
	request(http.MethodGet, teamsPath, "", admin, http.StatusForbidden)
	request(http.MethodGet, teamsPath, "", member, http.StatusOK)
	request(http.MethodGet, "/api/v1/repos/"+repositoryID+"/settings", "", admin, http.StatusOK)
	request(http.MethodGet, "/api/v1/repos/"+repositoryID+"/settings", "", member, http.StatusOK)

	// The new owner can offer a team grant to the former owner. Receiving an
	// invitation changes neither the membership role nor team access before acceptance.
	var teamIndex struct {
		AccessGroups []teamFixtureResponse `json:"access_groups"`
	}
	teamList := request(http.MethodGet, teamsPath, "", member, http.StatusOK)
	if err := json.Unmarshal(teamList.Body.Bytes(), &teamIndex); err != nil || len(teamIndex.AccessGroups) != 1 {
		t.Fatalf("team fixture after ownership transfer: %s (%v)", teamList.Body, err)
	}
	invitePath := orgPath + "/invitations"
	inboxPath := "/api/v1/user/team-invitations"
	offered := fmt.Sprintf(`{"username":"matrix-admin","role":"maintainer","access_group_id":%q,"access_group_revision":%q}`, team.ID, teamIndex.AccessGroups[0].Revision)
	request(http.MethodPost, invitePath, offered, member, http.StatusNoContent)
	var inbox []struct{ ID string }
	pending := request(http.MethodGet, inboxPath, "", admin, http.StatusOK)
	if err := json.Unmarshal(pending.Body.Bytes(), &inbox); err != nil || len(inbox) != 1 || inbox[0].ID == "" {
		t.Fatalf("expected recipient's invitation: %s (%v)", pending.Body, err)
	}
	checkFormerOwner := func(wantGrants int) {
		t.Helper()
		var role string
		var count int
		err := db.QueryRow("SELECT role FROM memberships WHERE team_id=? AND user_id=?", teamTeamNamespaceID, ownerID).Scan(&role)
		if err != nil || role != "guest" {
			t.Fatalf("invitation changed existing role: %q %v", role, err)
		}
		err = db.QueryRow("SELECT COUNT(*) FROM access_group_members tm JOIN memberships m ON m.id=tm.membership_id WHERE tm.access_group_id=? AND m.user_id=?", team.ID, ownerID).Scan(&count)
		if err != nil || count != wantGrants {
			t.Fatalf("former owner's team grants=%d, want %d: %v", count, wantGrants, err)
		}
	}
	checkFormerOwner(0)
	acceptPath := inboxPath + "/" + inbox[0].ID + "/accept"
	request(http.MethodPost, acceptPath, "{}", member, http.StatusNotFound)
	request(http.MethodPost, acceptPath, "{}", admin, http.StatusNoContent)
	checkFormerOwner(1)
	request(http.MethodPost, acceptPath, "{}", admin, http.StatusNotFound)

	// A fresh login after the restart must still find and validate the stored
	// password. The old session checks above cover stored sessions separately.
	signIn := request(http.MethodPost, "/api/v1/auth/login",
		fmt.Sprintf(`{"email":"matrix-admin@example.test","password":%q}`, password), nil, http.StatusOK)
	stats := request(http.MethodGet, "/api/v1/admin/stats", "", signIn.Result().Cookies(), http.StatusOK)
	var result struct {
		Users            int `json:"users"`
		ActiveAdmins     int `json:"active_admins"`
		Repositories     int `json:"repositories"`
		PackageSizeBytes int `json:"package_payload_bytes"`
		Database         struct {
			Backend string `json:"backend"`
		} `json:"database"`
	}
	if err := json.Unmarshal(stats.Body.Bytes(), &result); err != nil || result.Users != 2 || result.ActiveAdmins != 1 || result.Repositories < 1 || result.PackageSizeBytes < 0 || result.Database.Backend != string(dialect) {
		t.Fatalf("post-restart stats: got %+v, want 2 users, 1 active admin, repository counts, and %s backend, error = %v", result, dialect, err)
	}

	t.Run("repository work number migration and concurrent reservations", func(t *testing.T) {
		var otherDB *sql.DB
		var otherHandler http.Handler
		if dialect == store.DialectSQLite {
			// SQLite's supported deployment uses a single pool/single writer.
			otherDB, otherHandler = db, handler
		} else {
			otherDB, otherHandler = start()
		}
		databaseMatrixWorkNumbers(t, db, otherDB, [2]http.Handler{handler, otherHandler}, signIn.Result().Cookies(), repositoryID, ownerID)
	})

	// The same invariant must hold across independently opened database
	// pools and handlers (not merely an in-process mutex or SQLite test).
	adminPath := "/api/v1/admin/users/" + ownerID
	memberPath := "/api/v1/admin/users/" + memberID
	const deleteOwner = "matrix-delete-target"
	createDeleteTarget := request(http.MethodPost, "/api/v1/admin/users",
		fmt.Sprintf(`{"username":%q,"email":"delete-target@example.test","password":%q}`, deleteOwner, password), admin, http.StatusCreated)
	var deleteTarget struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(createDeleteTarget.Body.Bytes(), &deleteTarget); err != nil || deleteTarget.ID == "" {
		t.Fatalf("create deletion fixture: %v", err)
	}
	deletePath := "/api/v1/admin/users/" + deleteTarget.ID
	request(http.MethodDelete, deletePath, `{}`, admin, http.StatusUnprocessableEntity)
	request(http.MethodDelete, deletePath,
		fmt.Sprintf(`{"confirmation":"not-the-current-username","current_password":%q}`, password), admin, http.StatusUnprocessableEntity)
	request(http.MethodDelete, deletePath,
		fmt.Sprintf(`{"confirmation":%q,"current_password":%q}`, deleteOwner, password), admin, http.StatusNoContent)
	request(http.MethodGet, memberPath+"/credentials", "", admin, http.StatusOK)
	request(http.MethodGet, adminPath+"/credentials", "", member, http.StatusForbidden)
	request(http.MethodPatch, memberPath+"/credentials",
		fmt.Sprintf(`{"current_password":%q,"email":" MATRIX-MEMBER-UPDATED@EXAMPLE.TEST "}`, password), admin, http.StatusNoContent)
	request(http.MethodGet, "/api/v1/auth/me", "", member, http.StatusUnauthorized)
	member = request(http.MethodPost, "/api/v1/auth/login",
		fmt.Sprintf(`{"email":"matrix-member-updated@example.test","password":%q}`, password), nil, http.StatusOK).Result().Cookies()
	request(http.MethodPost, "/api/v1/admin/users",
		`{"username":"casefold-test","email":" MATRIX-MEMBER-UPDATED@EXAMPLE.TEST ","password":"disposable-matrix-password","is_admin":true}`, admin, http.StatusConflict)
	request(http.MethodPost, "/api/v1/admin/users",
		`{"username":"MATRIX-MEMBER-UPDATED@EXAMPLE.TEST","email":"other@example.test","password":"disposable-matrix-password","is_admin":true}`, admin, http.StatusConflict)
	request(http.MethodPatch, memberPath, `{"is_admin":true}`, member, http.StatusForbidden)
	request(http.MethodPatch, memberPath, `{"is_admin":true}`, admin, http.StatusOK)
	secondPool, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer secondPool.Close()
	otherInstance := application(lore.CLI{}, secondPool, "", repoRoot)
	startRace := make(chan struct{})
	replies := make(chan *httptest.ResponseRecorder, 2)
	mutate := func(target http.Handler, path, update string, cookies []*http.Cookie) {
		<-startRace
		r := httptest.NewRequest(http.MethodPatch, path, strings.NewReader(update))
		r.Header.Set("Origin", "http://localhost:8080")
		r.Header.Set("Content-Type", "application/json")
		for _, cookie := range cookies {
			r.AddCookie(cookie)
			if cookie.Name == "sourcelab_csrf" {
				r.Header.Set("X-CSRF-Token", cookie.Value)
			}
		}
		w := httptest.NewRecorder()
		target.ServeHTTP(w, r)
		replies <- w
	}
	go mutate(handler, memberPath, `{"suspended":true}`, admin)
	go mutate(otherInstance, adminPath, `{"is_admin":false}`, member)
	close(startRace)
	successes := 0
	for range 2 {
		reply := <-replies
		switch reply.Code {
		case http.StatusOK:
			successes++
		case http.StatusUnauthorized, http.StatusForbidden, http.StatusConflict:
			// The losing actor loses authority or cannot remove the last one.
		default:
			t.Fatalf("cross-instance administrator mutation: %d %s", reply.Code, reply.Body)
		}
	}
	var active int
	if err := db.QueryRow("SELECT COUNT(*) FROM users WHERE is_admin=? AND suspended=?", true, false).Scan(&active); err != nil || active != 1 || successes != 1 {
		t.Fatalf("administrator race: successful requests=%d, active administrators=%d, err=%v", successes, active, err)
	}
}

func databaseMatrixRequest(t *testing.T, handler http.Handler, method, path, body string, cookies []*http.Cookie, status int) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", "http://localhost:8080")
	}
	for _, cookie := range cookies {
		r.AddCookie(cookie)
		if cookie.Name == "sourcelab_csrf" && body != "" {
			r.Header.Set("X-CSRF-Token", cookie.Value)
		}
	}
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	if w.Code != status {
		t.Fatalf("%s %s: got %d, want %d: %s", method, path, w.Code, status, w.Body.String())
	}
	return w
}

func databaseMatrixTarget(t *testing.T, engine string) (string, store.Dialect, string) {
	t.Helper()
	if engine == "sqlite" {
		return "sqlite://" + filepath.Join(t.TempDir(), "sourcelab.db") + "?mode=rwc", store.DialectSQLite, ""
	}
	var dialect store.Dialect
	switch engine {
	case "postgres":
		dialect = store.DialectPostgres
	case "mysql", "mariadb":
		dialect = store.DialectMySQL
	default:
		t.Fatalf("unknown database matrix engine: %q", engine)
	}
	port, err := strconv.ParseUint(os.Getenv("SOURCELAB_TEST_DATABASE_PORT"), 10, 16)
	if err != nil || port < 1024 {
		t.Fatal("set SOURCELAB_TEST_DATABASE_PORT to the disposable database service's unprivileged host port")
	}
	major := os.Getenv("SOURCELAB_TEST_DATABASE_VERSION_PREFIX")
	if major == "" {
		t.Fatal("set SOURCELAB_TEST_DATABASE_VERSION_PREFIX to the expected server release series")
	}
	target := url.URL{
		Scheme: engine,
		User:   url.UserPassword("sourcelab_test", "sourcelab_test"),
		Host:   fmt.Sprintf("127.0.0.1:%d", port),
		Path:   "/sourcelab_ci",
	}
	if engine == "postgres" {
		target.RawQuery = "sslmode=disable"
	} else {
		target.RawQuery = "charset=utf8mb4&timeout=5s"
	}
	return target.String(), dialect, major
}

func databaseMatrixAssertEngine(t *testing.T, db *sql.DB, engine string, dialect store.Dialect, major string) {
	t.Helper()
	if actual, ok := store.DialectOf(db); !ok || actual != dialect {
		t.Fatalf("got database dialect %q, want %s", actual, dialect)
	}
	statement := "SELECT VERSION()"
	switch dialect {
	case store.DialectSQLite:
		statement = "SELECT sqlite_version()"
	case store.DialectPostgres:
		statement = "SHOW server_version"
	}
	var version string
	if err := db.QueryRow(statement).Scan(&version); err != nil {
		t.Fatalf("read database server version: %v", err)
	}
	t.Logf("connected to %s: %s", engine, version)
	if major != "" && !strings.HasPrefix(version, major+".") {
		t.Fatalf("database version %q is outside expected release series %s", version, major)
	}
	isMariaDB := strings.Contains(strings.ToLower(version), "mariadb")
	if isMariaDB != (engine == "mariadb") {
		t.Fatalf("database version %q does not match the selected engine %s", version, engine)
	}
}

func databaseMatrixRequireFresh(t *testing.T, ctx context.Context, dbURL string) {
	t.Helper()
	db, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(store.RedactDatabaseError(dbURL, err))
	}
	defer db.Close()
	if tables, _, err := store.SchemaStatus(ctx, db); err != nil || tables != 0 {
		t.Fatalf("expected a fresh disposable database before migration, existing application tables = %d, error = %v", tables, err)
	}
}

// Seed metadata only: provisioning actual repository contents is covered by
// official Lore integration. The web ACL checks below use the production SQL.
func databaseMatrixCreatePrivateRepository(t *testing.T, db *sql.DB) {
	t.Helper()
	const (
		orgID     = "00000000-0000-4000-8000-00000000b001"
		projectID = "00000000-0000-4000-8000-00000000b002"
		repoID    = "00000000-0000-4000-8000-00000000b003"
		storageID = "00000000-0000-4000-8000-00000000b004"
		now       = "2026-01-01T00:00:00Z"
	)
	var ownerID string
	if err := db.QueryRow("SELECT id FROM users WHERE username = ?", "matrix-admin").Scan(&ownerID); err != nil {
		t.Fatalf("read seeded repository owner: %v", err)
	}
	for _, statement := range []struct {
		query string
		args  []any
	}{
		{`INSERT INTO teams (id, slug, name, created_at) VALUES (?, ?, ?, ?)`,
			[]any{orgID, "matrix-org", "Database Matrix", now}},
		{`INSERT INTO projects (id, team_id, slug, name, created_at) VALUES (?, ?, ?, ?, ?)`,
			[]any{projectID, orgID, "matrix-project", "Database Matrix Project", now}},
		{`INSERT INTO repositories (id, project_id, storage_id, owner_id, slug, visibility, lore_remote_name, provisioning_state, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			[]any{repoID, projectID, storageID, ownerID, "private-repo", "private", "matrix-admin/private-repo", "active", now}},
	} {
		if _, err := db.Exec(statement.query, statement.args...); err != nil {
			t.Fatalf("seed private repository metadata: %v", err)
		}
	}
}
