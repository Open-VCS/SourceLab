package repoapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/google/uuid"
)

func quotaConfig(t *testing.T, limit string) *instanceconfig.Manager {
	t.Helper()
	m, err := instanceconfig.Open(filepath.Join(t.TempDir(), "instance.toml"), instanceconfig.Options{})
	if err != nil {
		t.Fatal(err)
	}
	configureQuota(t, m, limit)
	return m
}

func configureQuota(t *testing.T, m *instanceconfig.Manager, limit string) {
	t.Helper()
	if _, err := m.Update(m.Snapshot().Revision, map[string]json.RawMessage{
		instanceconfig.UserOwnedRepositoryLimitKey: json.RawMessage(limit),
	}); err != nil {
		t.Fatal(err)
	}
}

func registerQuotaServer(t *testing.T, db *sql.DB, cli LoreCLI, m *instanceconfig.Manager) *http.ServeMux {
	t.Helper()
	mux := http.NewServeMux()
	RegisterWithOptions(mux, db, testUserID, cli, Options{Root: t.TempDir(), RemoteBaseURL: "lore://127.0.0.1:41337", Configuration: m})
	return mux
}

func TestRepositoryQuotaCountsArchivedAndBlocksOwnershipTransfer(t *testing.T) {
	db := newPullSettingsDB(t)
	seed := seedBase(t, db)
	m := quotaConfig(t, "1")
	mux := registerQuotaServer(t, db, &remoteCLI{}, m)
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	owned, _ := insertRepositoryWithSlug(t, db, seed, "already-owned", "private")
	exec("UPDATE repositories SET owner_id=? WHERE id=?", seed.OutsiderID, owned)
	expect := func(method, route, actor string, body any, status int, detail string) {
		t.Helper()
		rec := request(t, mux, method, route, actor, body)
		if rec.Code != status || !strings.Contains(rec.Body.String(), detail) {
			t.Fatalf("%s %s: got %d want %d %q: %s", method, route, rec.Code, status, detail, rec.Body)
		}
	}
	path := "/api/v1/projects/" + seed.ProjectID + "/repos"
	ordinary, _ := insertRepositoryWithSlug(t, db, seed, "ordinary", "private")
	transfer := "/api/v1/repos/" + ordinary + "/transfer"
	expect("POST", transfer, seed.OwnerID, map[string]string{"user_id": seed.OutsiderID}, http.StatusConflict, "limit (1)")
	expect("POST", "/api/v1/repos/"+owned+"/archive", seed.OutsiderID, nil, http.StatusOK, "")
	expect("POST", transfer, seed.OwnerID, map[string]string{"user_id": seed.OutsiderID}, http.StatusConflict, "Archiving does not free a slot")
	// Exempt repositories may still use either path while the user's slots
	// are full. Their per-user owner field is not governance ownership.
	teamRepo, _ := insertRepositoryWithSlug(t, db, seed, "governed", "private")
	exec("INSERT INTO team_repository_lineage(repository_id,team_id,organisation_id,project_id) VALUES (?,?,?,?)",
		teamRepo, uuid.NewString(), seed.OrgID, seed.ProjectID)
	expect("POST", "/api/v1/repos/"+teamRepo+"/transfer", seed.OwnerID, map[string]string{"user_id": seed.OutsiderID}, http.StatusOK, "")
	expect("POST", path, seed.OwnerID, map[string]string{"slug": ".sourcelab-private"}, http.StatusCreated, "")
	expect("POST", path, seed.OwnerID, map[string]string{"slug": "denied"}, http.StatusConflict, "limit (1)")

	exec("DELETE FROM repositories WHERE id=?", owned)
	expect("POST", transfer, seed.OwnerID, map[string]string{"user_id": seed.OutsiderID}, http.StatusOK, "")
	expect("POST", path, seed.OwnerID, map[string]string{"slug": "accepted"}, http.StatusCreated, "")
	configureQuota(t, m, "0")
	expect("POST", path, seed.OwnerID, map[string]string{"slug": "unlimited"}, http.StatusCreated, "")
}

func TestRepositoryQuotaReservesInFlightSlotsAcrossOrganisations(t *testing.T) {
	db := newPullSettingsDB(t)
	seed := seedBase(t, db)
	m := quotaConfig(t, "1")
	secondOrg, secondProject := uuid.NewString(), uuid.NewString()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec("INSERT INTO organisations(id,slug,name,created_at) VALUES (?,'second','Second',?)", secondOrg, nowTimestamp())
	exec("INSERT INTO projects(id,organisation_id,slug,name,created_at) VALUES (?,?,'second','Second',?)", secondProject, secondOrg, nowTimestamp())
	exec("INSERT INTO memberships(id,organisation_id,user_id,role,created_at) VALUES (?,?,?,'owner',?)", uuid.NewString(), secondOrg, seed.OwnerID, nowTimestamp())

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
	mux := registerQuotaServer(t, db, wrapped, m)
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
	blocked := request(t, mux, "POST", "/api/v1/projects/"+secondProject+"/repos", seed.OwnerID, map[string]string{"slug": "other"})
	if blocked.Code != 409 || !strings.Contains(blocked.Body.String(), "limit (1)") {
		t.Fatalf("in-flight reservation did not count across organisations: %d %s", blocked.Code, blocked.Body)
	}
	// A transfer to the same account must also respect the in-flight slot.
	other := seed
	other.OwnerID = seed.OutsiderID
	id, _ := insertRepositoryWithSlug(t, db, other, "incoming", "private")
	blocked = request(t, mux, "POST", "/api/v1/repos/"+id+"/transfer", seed.OutsiderID, map[string]string{"user_id": seed.OwnerID})
	if blocked.Code != 409 || !strings.Contains(blocked.Body.String(), "limit (1)") {
		t.Fatalf("transfer ignored in-flight reservation: %d %s", blocked.Code, blocked.Body)
	}
	// Let the goroutine complete before closing the DB.
	resume()
	select {
	case status := <-done:
		if status != http.StatusCreated {
			t.Fatalf("reservation could not publish: %d", status)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("in-flight request did not publish")
	}
}

func TestRepositoryQuotaSerializesTwoTransfersForLastSlot(t *testing.T) {
	db := newPullSettingsDB(t)
	seed := seedBase(t, db)
	first, _ := insertRepositoryWithSlug(t, db, seed, "first-transfer", "private")
	second, _ := insertRepositoryWithSlug(t, db, seed, "second-transfer", "private")
	mux := registerQuotaServer(t, db, &remoteCLI{}, quotaConfig(t, "1"))
	start := make(chan struct{})
	results := make(chan int, 2)
	for _, repo := range []string{first, second} {
		go func() {
			<-start
			rec := request(t, mux, http.MethodPost, "/api/v1/repos/"+repo+"/transfer", seed.OwnerID, map[string]string{"user_id": seed.OutsiderID})
			if rec.Code != http.StatusOK && (rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "limit (1)")) {
				t.Errorf("concurrent transfer: %d %s", rec.Code, rec.Body)
			}
			results <- rec.Code
		}()
	}
	close(start)
	a, b := <-results, <-results
	if !(a == 200 && b == 409 || a == 409 && b == 200) {
		t.Fatalf("concurrent transfers got %d and %d", a, b)
	}
	var stored int
	if err := db.QueryRow("SELECT COUNT(*) FROM repositories WHERE owner_id=?", seed.OutsiderID).Scan(&stored); err != nil || stored != 1 {
		t.Fatalf("quota after concurrent transfers: count %d: %v", stored, err)
	}
}
