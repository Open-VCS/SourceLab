package repoapi

import (
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/accountnamespace"
	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/projectapi"
	"github.com/google/uuid"
)

func TestTeamRepositoryQuotaCannotOverrideInstanceAndCountsArchived(t *testing.T) {
	db := newPullSettingsDB(t)
	seed := seedBase(t, db)
	config := teamQuotaConfig(t, "1")
	mux := registerQuotaServer(t, db, &remoteCLI{}, config)
	projectapi.Register(mux, db, testUserID, config)
	path := "/api/v1/teams/" + seed.TeamNamespaceID + "/repository-quota"
	want := func(method, route, actor string, payload any, status int, contains string) {
		t.Helper()
		rec := request(t, mux, method, route, actor, payload)
		if rec.Code != status || !strings.Contains(rec.Body.String(), contains) {
			t.Fatalf("%s %s: got %d %s, want %d %q", method, route, rec.Code, rec.Body, status, contains)
		}
	}
	existing, _ := insertActiveRepository(t, db, seed, "private")
	if _, err := db.Exec("UPDATE repositories SET archived=TRUE WHERE id=?", existing); err != nil {
		t.Fatal(err)
	}
	want(http.MethodGet, path, seed.OutsiderID, nil, 403, "")
	want(http.MethodPut, path, seed.OwnerID, map[string]int{"limit": 4}, 200, `"effective":1`)
	want(http.MethodGet, path, seed.OwnerID, nil, 200, `"used":1`)
	want(http.MethodPost, "/api/v1/projects/"+seed.ProjectID+"/repos", seed.OwnerID, map[string]string{"slug": "over-cap"}, 409, "Team has reached")
	want(http.MethodPut, path, seed.OwnerID, map[string]int{"limit": 0}, 200, `"effective":1`)

	if _, err := db.Exec("UPDATE teams SET slug=? WHERE id=?", accountnamespace.DefaultNamespaceSlug(seed.OwnerID), seed.TeamNamespaceID); err != nil {
		t.Fatal(err)
	}
	want(http.MethodGet, path, seed.OwnerID, nil, 200, `"applicable":false`)
	want(http.MethodPut, path, seed.OwnerID, map[string]int{"limit": 1}, 403, "")
	want(http.MethodPost, "/api/v1/projects/"+seed.ProjectID+"/repos", seed.OwnerID, map[string]string{"slug": "personal"}, 201, "")
}

func teamQuotaConfig(t *testing.T, limit string) *instanceconfig.Manager {
	t.Helper()
	m, err := instanceconfig.Open(filepath.Join(t.TempDir(), "instance.toml"), instanceconfig.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = m.Update(m.Snapshot().Revision, map[string]json.RawMessage{instanceconfig.TeamRepositoryLimitKey: json.RawMessage(limit)}); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestTeamRepositoryQuotaCountsPendingWorkAcrossProjects(t *testing.T) {
	db := newPullSettingsDB(t)
	seed := seedBase(t, db)
	config := teamQuotaConfig(t, "3")
	if _, err := db.Exec("UPDATE teams SET repository_limit=1 WHERE id=?", seed.TeamNamespaceID); err != nil {
		t.Fatal(err)
	}
	sibling := uuid.NewString()
	if _, err := db.Exec("INSERT INTO projects(id,team_id,slug,name,created_at) VALUES (?,?,'sibling','Sibling',?)", sibling, seed.TeamNamespaceID, nowTimestamp()); err != nil {
		t.Fatal(err)
	}
	cli := &remoteCLI{}
	started, release := make(chan struct{}), make(chan struct{})
	var releaseOnce sync.Once
	resume := func() { releaseOnce.Do(func() { close(release) }) }
	defer resume()
	wrapped := creationIntercept{LoreCLI: cli, intercept: func(ctx context.Context, dir string, offline bool, args ...string) (string, error) {
		command := strings.Join(args, " ")
		if strings.Contains(command, "repository create") && strings.Contains(command, "/held") {
			close(started)
			select {
			case <-release:
			case <-ctx.Done():
				return "", ctx.Err()
			}
		}
		return cli.Run(ctx, dir, offline, args...)
	}}
	mux := registerQuotaServer(t, db, wrapped, config)
	done := make(chan int, 1)
	go func() {
		done <- request(t, mux, "POST", "/api/v1/projects/"+seed.ProjectID+"/repos", seed.OwnerID, map[string]string{"slug": "held"}).Code
	}()
	select {
	case <-started:
	case status := <-done:
		t.Fatalf("first create stopped before native provisioning: %d", status)
	case <-time.After(5 * time.Second):
		t.Fatal("did not reach held native provisioning")
	}
	blocked := request(t, mux, "POST", "/api/v1/projects/"+sibling+"/repos", seed.OwnerID, map[string]string{"slug": "second"})
	resume()
	if blocked.Code != 409 || !strings.Contains(blocked.Body.String(), "Team has reached its managed repository limit (1)") {
		t.Errorf("in-flight Team reservation was not counted: %d %s", blocked.Code, blocked.Body)
	}
	select {
	case status := <-done:
		if status != 201 {
			t.Fatalf("original reservation did not publish: %d", status)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("creation did not finish")
	}
}

func TestTeamRepositoryQuotaRechecksBeforePublishingExistingReservation(t *testing.T) {
	db := newPullSettingsDB(t)
	seed := seedBase(t, db)
	config := teamQuotaConfig(t, "2")
	insertActiveRepository(t, db, seed, "private")
	cli := &remoteCLI{}
	started, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	resume := func() { once.Do(func() { close(release) }) }
	defer resume()
	wrapper := creationIntercept{LoreCLI: cli, intercept: func(ctx context.Context, dir string, offline bool, args ...string) (string, error) {
		command := strings.Join(args, " ")
		if strings.Contains(command, "repository create") && strings.Contains(command, "/pending") {
			close(started)
			select {
			case <-release:
			case <-ctx.Done():
				return "", ctx.Err()
			}
		}
		return cli.Run(ctx, dir, offline, args...)
	}}
	mux := registerQuotaServer(t, db, wrapper, config)
	projectapi.Register(mux, db, testUserID, config)
	url := "/api/v1/projects/" + seed.ProjectID + "/repos"
	result := make(chan int, 1)
	go func() {
		result <- request(t, mux, http.MethodPost, url, seed.OwnerID, map[string]string{"slug": "pending"}).Code
	}()
	select {
	case <-started:
	case status := <-result:
		t.Fatalf("create stopped before native callback: %d", status)
	case <-time.After(5 * time.Second):
		t.Fatal("native callback not called")
	}
	set := request(t, mux, http.MethodPut, "/api/v1/teams/"+seed.TeamNamespaceID+"/repository-quota", seed.OwnerID, map[string]int{"limit": 1})
	resume()
	if set.Code != 200 {
		t.Errorf("could not tighten policy: %d %s", set.Code, set.Body)
	}
	select {
	case status := <-result:
		if status != 409 {
			t.Fatalf("pending creation published with stricter Team policy: %d", status)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("creation did not stop")
	}
	var active, receipts int
	if err := db.QueryRow("SELECT COUNT(*) FROM repositories WHERE project_id=?", seed.ProjectID).Scan(&active); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT COUNT(*) FROM repository_creations WHERE project_id=? AND slug='pending'", seed.ProjectID).Scan(&receipts); err != nil {
		t.Fatal(err)
	}
	if active != 1 || receipts != 1 {
		t.Fatalf("stricter limit altered existing rows or discarded native recovery claim: %d active, %d receipts", active, receipts)
	}
}
