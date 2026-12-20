package main

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/cijob"
	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/instanceusage"
	"github.com/Open-VCS/SourceLab/internal/lore"
	"github.com/Open-VCS/SourceLab/internal/mergejob"
	"github.com/Open-VCS/SourceLab/internal/mirrorjob"
	"github.com/Open-VCS/SourceLab/internal/repoapi"
	"github.com/Open-VCS/SourceLab/internal/store"
	"github.com/google/uuid"
)

func TestInstanceStatsBrowser(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("live resource fixture uses Linux process and filesystem counters")
	}
	web := os.Getenv("SOURCELAB_TEST_INSTANCE_STATS_WEB")
	script := os.Getenv("SOURCELAB_TEST_INSTANCE_STATS_BROWSER")
	if web == "" || script == "" {
		t.Skip("requires compiled SourceLab web assets and the instance stats browser script")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	root := t.TempDir()
	db, err := store.Open(ctx, "sqlite://"+filepath.Join(root, "stats.db")+"?mode=rwc")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := store.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewUnstartedServer(nil)
	origin := "http://" + server.Listener.Addr().String()
	t.Setenv("SOURCELAB_PUBLIC_URL", origin)
	manager, err := instanceconfig.Open(filepath.Join(root, "sourcelab.toml"), instanceconfig.Options{})
	if err != nil {
		t.Fatal(err)
	}
	state := &serviceState{usage: instanceusage.Start(ctx, root)}
	server.Config.Handler = state.usage.WrapHTTP(applicationWithRepoOptions(lore.CLI{}, db, web, root, state, repoapi.Options{Root: root}, manager))
	server.Start()
	defer server.Close()
	seedStatsBrowserRows(t, db, server.URL)
	orm, err := store.OpenGORMFromDB(db)
	if err != nil {
		t.Fatal(err)
	}
	var repo string
	if err := db.QueryRow("SELECT id FROM repositories WHERE slug = 'ranked-10'").Scan(&repo); err != nil {
		t.Fatal(err)
	}
	if err := orm.Create(&cijob.PoolRun{ID: "fixture-pipeline", RepositoryID: repo, State: "queued", Created: time.Now().Unix(), Lease: "private-fixture-lease"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := orm.Create(&mergejob.Job{ID: "fixture-merge", PullID: "fixture-pull", RepositoryID: repo, State: "publishing", RequestedAt: time.Now().Unix()}).Error; err != nil {
		t.Fatal(err)
	}

	if err := orm.Create(&mirrorjob.Job{ID: "fixture-mirror", RepositoryID: repo, Enabled: true, Status: "local_publish_candidate_lore_stage_failed", NextDue: time.Now().Unix()}).Error; err != nil {
		t.Fatal(err)
	}

	cmd := exec.CommandContext(ctx, "node", script, server.URL)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("Chromium stats test: %v\n%s", err, output)
	}
	t.Log(string(output))
}

func seedStatsBrowserRows(t *testing.T, db *sql.DB, base string) {
	t.Helper()
	for _, username := range []string{"stats-admin", "stats-member"} {
		register, err := http.NewRequest(http.MethodPost, base+"/api/v1/auth/register",
			strings.NewReader(fmt.Sprintf(`{"email":"%s@fixture.test","username":"%s","password":"disposable-stats-fixture-password"}`, username, username)))
		if err != nil {
			t.Fatal(err)
		}
		register.Header.Set("Content-Type", "application/json")
		register.Header.Set("Origin", base)
		response, err := (&http.Client{Timeout: 5 * time.Second}).Do(register)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(response.Body)
		_ = response.Body.Close()
		if response.StatusCode != http.StatusCreated {
			t.Fatalf("register %s: %d %s", username, response.StatusCode, body)
		}
	}
	execSQL := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now().UTC()
	teamNamespace, project := uuid.NewString(), uuid.NewString()
	execSQL("INSERT INTO teams (id, slug, name, created_at) VALUES (?, 'stats-org', 'Stats Org', ?)", teamNamespace, now.Format(time.RFC3339Nano))
	execSQL("INSERT INTO projects (id, team_id, slug, name, created_at) VALUES (?, ?, 'test', 'Test', ?)", project, teamNamespace, now.Format(time.RFC3339Nano))
	var owner string
	if err := db.QueryRow("SELECT id FROM users WHERE username = 'stats-member'").Scan(&owner); err != nil {
		t.Fatal(err)
	}

	// Use snapshots stamped by the same migrated repository columns as the
	// actual measurement path. The stock Lore integration separately exercises
	// real native measurements and publication.
	for i := range 13 {
		slug := fmt.Sprintf("ranked-%02d", i)
		observed, logical := now.UnixMilli(), any(i*1024)
		when, revision := strings.Repeat("a", 32), strings.Repeat("b", 64)
		if i == 11 {
			observed, logical = now.Add(-25*time.Hour).UnixMilli(), 999*1024
		}
		if i == 12 {
			observed, logical = 0, nil
			when, revision = "", ""
		}
		execSQL(`INSERT INTO repositories (
			id, project_id, storage_id, owner_id, slug, visibility, archived, lore_repository_id, lore_remote_name,
			provisioning_state, created_at, usage_logical_bytes, usage_branch_id, usage_revision, usage_observed_at)
			VALUES (?, ?, ?, ?, ?, 'private', ?, ?, ?, 'active', ?, ?, ?, ?, ?)`,
			uuid.NewString(), project, uuid.NewString(), owner, slug, i == 10, fmt.Sprintf("%032x", i+1),
			"stats-member/"+slug, now.Format(time.RFC3339Nano), logical, when, revision, observed)
	}
}
