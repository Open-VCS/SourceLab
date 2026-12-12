package repoapi

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Open-VCS/VersionLab/internal/cijob"
	"github.com/Open-VCS/VersionLab/internal/revisionstatus"
	"github.com/Open-VCS/VersionLab/internal/store"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type ciSharedAdminFixture struct {
	s                                       *Server
	mux                                     *http.ServeMux
	orm                                     *gorm.DB
	seed                                    testSeed
	repoID, siblingID, teamID, membershipID string
	nativeID, teamEpoch                     string
}

func newCISharedAdminFixture(t *testing.T) ciSharedAdminFixture {
	t.Helper()
	db, err := store.Open(t.Context(), "sqlite:"+filepath.Join(t.TempDir(), "pool.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := store.Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	orm, err := store.OpenGORMFromDB(db)
	if err != nil {
		t.Fatal(err)
	}
	seed := seedBase(t, db)
	repo, _ := insertActiveRepository(t, db, seed, "private")
	sibling, _ := insertActiveRepository(t, db, seed, "private")
	f := ciSharedAdminFixture{orm: orm, seed: seed, repoID: repo, siblingID: sibling, teamID: uuid.NewString(), nativeID: strings.Repeat("a", 32), teamEpoch: uuid.NewString()}
	f.exec(t, "UPDATE repositories SET lore_repository_id=? WHERE id=?", f.nativeID, repo)
	f.exec(t, "UPDATE repositories SET lore_repository_id=? WHERE id=?", strings.Repeat("b", 32), sibling)
	f.exec(t, "INSERT INTO access_groups(id,team_id,name,name_key,revision) VALUES (?,?, 'Build', 'build', ?)", f.teamID, seed.TeamNamespaceID, uuid.NewString())
	f.exec(t, "INSERT INTO access_group_repositories(access_group_id,repository_id,generation,assignment_epoch) VALUES (?,?,0,?)", f.teamID, repo, f.teamEpoch)
	if err := db.QueryRow("SELECT id FROM memberships WHERE user_id=? AND team_id=?", seed.OwnerID, seed.TeamNamespaceID).Scan(&f.membershipID); err != nil {
		t.Fatal(err)
	}
	f.s = &Server{orm: orm, userID: testUserID, remote: "lore://test.invalid", lore: &fakeCLI{}, tokens: TokenProviderFunc(nil)}
	f.mux = http.NewServeMux()
	f.s.registerCISharedAdministration(f.mux)
	return f
}

func (f ciSharedAdminFixture) exec(t *testing.T, sql string, params ...any) {
	t.Helper()
	if err := f.orm.Exec(sql, params...).Error; err != nil {
		t.Fatal(err)
	}
}

func (f ciSharedAdminFixture) request(t *testing.T, method, path, actor string, body any, status int) string {
	t.Helper()
	reply := request(t, f.mux, method, path, actor, body)
	if reply.Code != status || reply.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatalf("%s %s status %d, want %d: %s", method, path, reply.Code, status, reply.Body)
	}
	return reply.Body.String()
}

func TestCISharedRunnerAdministration(t *testing.T) {
	f := newCISharedAdminFixture(t)
	instance := "/api/v1/admin/ci-shared-runners"
	team := "/api/v1/teams/" + f.seed.TeamNamespaceID + "/access-groups/" + f.teamID + "/ci-shared-runners"
	repo := "/api/v1/repos/" + f.repoID + "/ci-shared-runners"
	sibling := "/api/v1/repos/" + f.siblingID + "/ci-shared-runners"
	f.request(t, "GET", instance, "", nil, 401)
	f.request(t, "GET", instance, f.seed.OwnerID, nil, 403)
	f.request(t, "GET", repo, f.seed.OutsiderID, nil, 403)
	f.request(t, "GET", team, f.seed.OutsiderID, nil, 403)
	f.exec(t, "UPDATE users SET is_admin=TRUE WHERE id=?", f.seed.OutsiderID)
	f.request(t, "GET", instance, f.seed.OutsiderID, nil, 200)
	f.request(t, "GET", repo, f.seed.OutsiderID, nil, 403)
	f.request(t, "GET", team, f.seed.OutsiderID, nil, 403)

	valid := ciSharedRunnerInput{Name: "Build", ExpiresInDays: 2, Executor: "docker", OS: "linux", Arch: "arm64", Tags: []string{"fast"}, RunUntagged: true}
	invalid := valid
	invalid.Executor = "kubernetes"
	f.request(t, "POST", team, f.seed.OwnerID, invalid, 422)
	invalid.Arch = "amd64"
	f.request(t, "POST", team, f.seed.OwnerID, invalid, 201)
	invalid = valid
	invalid.OS = "windows"
	f.request(t, "POST", team, f.seed.OwnerID, invalid, 422)
	invalid = valid
	invalid.Tags = []string{"fast", "fast"}
	f.request(t, "POST", team, f.seed.OwnerID, invalid, 422)
	invalid = valid
	invalid.Tags, invalid.RunUntagged = nil, false
	f.request(t, "POST", team, f.seed.OwnerID, invalid, 422)
	f.request(t, "POST", team, f.seed.OwnerID, map[string]any{"scope": "instance"}, 400)

	create := func(path, actor string) cijob.SharedPoolRunner {
		t.Helper()
		body := f.request(t, "POST", path, actor, valid, 201)
		var out struct {
			ID    string   `json:"id"`
			Token string   `json:"token"`
			Tags  []string `json:"tags"`
		}
		if err := json.Unmarshal([]byte(body), &out); err != nil || len(out.Tags) != 1 || out.Tags[0] != "fast" || !strings.HasPrefix(out.Token, ciSharedRunnerPrefix) {
			t.Fatalf("invalid registration: %s (%v)", body, err)
		}
		id, secret, ok := revisionstatus.ParseBearer("Bearer sl_status_" + strings.TrimPrefix(out.Token, ciSharedRunnerPrefix))
		var worker cijob.SharedPoolRunner
		err := f.orm.Take(&worker, "id=?", out.ID).Error
		if !ok || id != out.ID || err != nil || !revisionstatus.Matches(secret, worker.Digest) || worker.Digest == out.Token {
			t.Fatalf("registration did not persist only its digest (error %v)", err)
		}
		list := f.request(t, "GET", path, actor, nil, 200)
		if !strings.Contains(list, out.ID) || !strings.Contains(list, "\"tags\":[\"fast\"]") || strings.Contains(list, out.Token) || strings.Contains(list, worker.Digest) {
			t.Fatalf("invalid registration list: %s", list)
		}
		return worker
	}
	inst := create(instance, f.seed.OutsiderID)
	tWorker := create(team, f.seed.OwnerID)
	rWorker := create(repo, f.seed.OwnerID)
	if inst.ScopeID != "" || inst.Scope != ciSharedInstance || tWorker.ScopeID != f.teamID || tWorker.MembershipID != f.membershipID || tWorker.TeamID != f.seed.TeamNamespaceID ||
		rWorker.Scope != ciSharedRepository || rWorker.ScopeID != f.repoID || rWorker.NativeID != f.nativeID {
		t.Fatal("incorrect authority binding")
	}
	f.request(t, "DELETE", sibling+"/"+rWorker.ID, f.seed.OwnerID, nil, 404)
	f.request(t, "DELETE", repo+"/"+tWorker.ID, f.seed.OwnerID, nil, 404)
	f.exec(t, "UPDATE users SET suspended=TRUE WHERE id=?", f.seed.OutsiderID)
	f.request(t, "DELETE", instance+"/"+inst.ID, f.seed.OutsiderID, nil, 403)
	f.exec(t, "UPDATE memberships SET id=? WHERE id=?", uuid.NewString(), f.membershipID)
	if err := f.s.ciSharedAuthority(t.Context(), f.orm, tWorker); err != errStatusScope {
		t.Fatalf("stored runner escaped previous membership binding: %v", err)
	}
	for _, finished := range []int64{0, 7} {
		f.exec(t, "INSERT INTO ci_pool_runs(id,repository_id,native_id,branch,revision,runner_id,lease,lease_until,attempts,state,created,finished) VALUES (?,?,?,?,?,?,?,?,1,'running',?,?)",
			uuid.NewString(), f.repoID, f.nativeID, strings.Repeat("c", 32), strings.Repeat("d", 64), rWorker.ID, uuid.NewString(), time.Now().Unix()+100, time.Now().Unix(), finished)
	}
	f.request(t, "DELETE", repo+"/"+rWorker.ID, f.seed.OwnerID, nil, 204)
	f.request(t, "DELETE", repo+"/"+rWorker.ID, f.seed.OwnerID, nil, 404)
	var runs []cijob.PoolRun
	if err := f.orm.Order("finished").Find(&runs).Error; err != nil || len(runs) != 2 {
		t.Fatalf("runs: %v", err)
	}
	if runs[0].State != "queued" || runs[0].Lease != "" || runs[0].RunnerID != "" || runs[1].RunnerID != rWorker.ID {
		t.Fatal("revocation did not release only the active attempt")
	}
}

func TestCISharedRunnerGrantDirectory(t *testing.T) {
	f := newCISharedAdminFixture(t)
	path := "/api/v1/repos/" + f.repoID + "/ci-shared-runner-grants"
	sibling := "/api/v1/repos/" + f.siblingID + "/ci-shared-runner-grants"
	instance := ciSharedGrantInput{Scope: ciSharedInstance}
	team := ciSharedGrantInput{Scope: ciSharedTeam, ScopeID: f.teamID}
	read := func() []ciSharedGrantView {
		t.Helper()
		body := f.request(t, "GET", path, f.seed.OwnerID, nil, 200)
		var view struct {
			Grants []ciSharedGrantView     `json:"grants"`
			Teams  []ciSharedAvailableTeam `json:"available_access_groups"`
		}
		if err := json.Unmarshal([]byte(body), &view); err != nil || len(view.Teams) != 1 || view.Teams[0].ID != f.teamID {
			t.Fatalf("incorrect grant directory: %s (%v)", body, err)
		}
		return view.Grants
	}
	grant := func(scope ciSharedGrantInput, status int) ciSharedGrantView {
		t.Helper()
		body := f.request(t, "POST", path, f.seed.OwnerID, scope, status)
		var result ciSharedGrantView
		if err := json.Unmarshal([]byte(body), &result); err != nil || !isUUID(result.ID) || !result.Active || result.Scope != scope.Scope || result.ScopeID != scope.ScopeID {
			t.Fatalf("incorrect consent: %s (%v)", body, err)
		}
		return result
	}
	if len(read()) != 0 {
		t.Fatal("repositories must not opt in implicitly")
	}
	f.request(t, "POST", path, f.seed.OutsiderID, instance, 403)
	f.request(t, "POST", sibling, f.seed.OwnerID, team, 422)
	f.request(t, "POST", path, f.seed.OwnerID, ciSharedGrantInput{Scope: ciSharedInstance, ScopeID: f.teamID}, 422)
	f.request(t, "POST", path, f.seed.OwnerID, ciSharedGrantInput{Scope: ciSharedRepository, ScopeID: f.repoID}, 422)

	inst := grant(instance, 201)
	old := grant(team, 201)
	if grant(team, 200).ID != old.ID {
		t.Fatal("duplicate request changed a current grant")
	}
	var stored cijob.PoolShareGrant
	if err := f.orm.Take(&stored, "id=?", old.ID).Error; err != nil || stored.AccessGroupEpoch != f.teamEpoch || stored.NativeID != f.nativeID {
		t.Fatalf("grant lost exact team epoch or repo native ID: %+v (%v)", stored, err)
	}
	runningID := uuid.NewString()
	f.exec(t, "INSERT INTO ci_pool_runs(id,repository_id,native_id,branch,revision,runner_id,lease,lease_until,attempts,state,created,finished,grant_id) VALUES (?,?,?,?,?,?,?,?,1,'running',?,0,?)",
		runningID, f.repoID, f.nativeID, strings.Repeat("c", 32), strings.Repeat("d", 64), uuid.NewString(), uuid.NewString(), time.Now().Unix()+100, time.Now().Unix(), old.ID)
	f.request(t, "DELETE", sibling+"/"+old.ID, f.seed.OwnerID, nil, 404)
	f.exec(t, "UPDATE access_group_repositories SET assignment_epoch=? WHERE access_group_id=? AND repository_id=?", uuid.NewString(), f.teamID, f.repoID)
	rows := read()
	if len(rows) != 2 || rows[1].ID != inst.ID || !rows[1].Active || rows[0].ID != old.ID || rows[0].Active {
		t.Fatalf("changed link epoch did not invalidate team-only consent: %+v", rows)
	}
	replacement := grant(team, 201)
	if replacement.ID == old.ID {
		t.Fatal("relinked assignment restored an old grant")
	}
	var run cijob.PoolRun
	if err := f.orm.Take(&run, "id=?", runningID).Error; err != nil || run.GrantID != "" || run.Lease != "" || run.State != "queued" {
		t.Fatalf("grant replacement did not release the stale attempt: %+v (%v)", run, err)
	}
	f.request(t, "DELETE", path+"/"+replacement.ID, f.seed.OwnerID, nil, 204)
	if grant(team, 201).ID == replacement.ID {
		t.Fatal("re-enabling consent revived a revoked grant")
	}
}
