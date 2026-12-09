package projectapi

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"path/filepath"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/store"
)

func TestTeamRepositoryAssignmentEpochLifecycle(t *testing.T) {
	db, err := store.Open(t.Context(), "sqlite:"+filepath.Join(t.TempDir(), "assignments.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.ExecContext(t.Context(), query, args...); err != nil {
			t.Fatal(err)
		}
	}
	legacyTeam, legacyRepo := newUUID(), newUUID()
	// Start with the deployed pre-epoch schema and an existing grant. Migration
	// must not discard it and must give older rows a stable default epoch.
	exec(`CREATE TABLE organisation_team_repositories (
		team_id varchar(36), repository_id varchar(36), generation integer not null,
		PRIMARY KEY(team_id,repository_id))`)
	exec("INSERT INTO organisation_team_repositories VALUES (?,?,0)", legacyTeam, legacyRepo)
	for range 2 {
		if err := store.Migrate(t.Context(), db); err != nil {
			t.Fatal(err)
		}
	}

	for _, user := range []struct{ id, name string }{{userA, "alice"}, {userB, "bob"}} {
		exec("INSERT INTO users(id,username,email,created_at,suspended) VALUES(?,?,?,?,FALSE)",
			user.id, user.name, user.name+"@example.test", nowUTC())
	}
	mux := http.NewServeMux()
	Register(mux, db, func(r *http.Request) (string, error) { return r.Header.Get("X-Test-User"), nil })
	org := createOrg(t, mux, userA, "teams-epoch")["id"].(string)
	path := "/api/v1/organisations/" + org + "/teams"
	project, repo, otherRepo, member := newUUID(), newUUID(), newUUID(), newUUID()
	stamp := formatTime(nowUTC())
	exec("INSERT INTO projects(id,organisation_id,slug,name,created_at) VALUES (?,?,'p','Project',?)", project, org, stamp)
	for _, id := range []string{repo, otherRepo, legacyRepo} {
		exec(`INSERT INTO repositories(id,project_id,storage_id,owner_id,slug,visibility,lore_remote_name,provisioning_state,created_at)
			VALUES (?,?,?,?,?,'private',?,'active',?)`, id, project, newUUID(), userA, id, "alice/"+id, stamp)
	}
	exec("INSERT INTO memberships(id,organisation_id,user_id,role,created_at) VALUES (?,?,?,'guest',?)", member, org, userB, stamp)
	legacyRevision := newUUID()
	exec("INSERT INTO organisation_teams(id,organisation_id,name,name_key,revision) VALUES (?,?,'Legacy','legacy',?)", legacyTeam, org, legacyRevision)
	epoch := func(team, repo string) (string, error) {
		t.Helper()
		var out string
		err := db.QueryRowContext(t.Context(), "SELECT assignment_epoch FROM organisation_team_repositories WHERE team_id=? AND repository_id=?", team, repo).Scan(&out)
		return out, err
	}
	wantEpoch := func(team, repo, want string) {
		t.Helper()
		if got, err := epoch(team, repo); err != nil || got != want {
			t.Fatalf("epoch=%q, want %q (error %v)", got, want, err)
		}
	}
	wantFresh := func(team, repo, old string) string {
		t.Helper()
		got, err := epoch(team, repo)
		if err != nil || !validUUID(got) || got == old {
			t.Fatalf("epoch=%q, want a new UUID distinct from %q (error %v)", got, old, err)
		}
		return got
	}
	save := func(team, revision, name string, repositories []teamRepoSelection, members []string, status int) teamResponse {
		t.Helper()
		body, err := json.Marshal(teamInput{Name: name, Revision: revision, Repositories: repositories, MembershipIDs: members})
		if err != nil {
			t.Fatal(err)
		}
		method, target := http.MethodPost, path
		if team != "" {
			method, target = http.MethodPut, path+"/"+team
		}
		res := do(t, mux, method, target, userA, string(body))
		if res.Code != status {
			t.Fatalf("%s %s: status %d, want %d: %s", method, target, res.Code, status, res.Body)
		}
		var out teamResponse
		if status < http.StatusBadRequest {
			if err := json.Unmarshal(res.Body.Bytes(), &out); err != nil {
				t.Fatal(err)
			}
		}
		return out
	}
	legacy := []teamRepoSelection{{ID: legacyRepo}}
	wantEpoch(legacyTeam, legacyRepo, "")
	legacyState := save(legacyTeam, legacyRevision, "Renamed legacy", legacy, []string{member}, http.StatusOK)
	wantEpoch(legacyTeam, legacyRepo, "")
	legacyState = save(legacyTeam, legacyState.Revision, legacyState.Name, nil, nil, http.StatusOK)
	save(legacyTeam, legacyState.Revision, legacyState.Name, legacy, nil, http.StatusOK)
	wantFresh(legacyTeam, legacyRepo, "")

	repos := []teamRepoSelection{{ID: repo}, {ID: otherRepo}}
	team := save("", "", "Builds", repos, nil, http.StatusCreated)
	oldEpoch := wantFresh(team.ID, repo, "")
	otherEpoch := wantFresh(team.ID, otherRepo, oldEpoch)
	staleRevision := team.Revision
	team = save(team.ID, team.Revision, "Renamed builds", repos, []string{member}, http.StatusOK)
	wantEpoch(team.ID, repo, oldEpoch)
	wantEpoch(team.ID, otherRepo, otherEpoch)
	// A stale edit must not recreate a removed link or change its epoch.
	team = save(team.ID, team.Revision, team.Name, repos[1:], nil, http.StatusOK)
	save(team.ID, staleRevision, team.Name, repos, nil, http.StatusConflict)
	if _, err := epoch(team.ID, repo); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("removed link still present: %v", err)
	}
	team = save(team.ID, team.Revision, team.Name, repos, nil, http.StatusOK)
	current := wantFresh(team.ID, repo, oldEpoch)
	wantEpoch(team.ID, otherRepo, otherEpoch)
	// A repository lifecycle event invalidates the old assignment even if
	// its stale team row has not yet been cleaned up.
	exec("UPDATE repositories SET team_grant_generation=1 WHERE id=?", repo)
	save(team.ID, team.Revision, team.Name, repos, nil, http.StatusConflict)
	wantEpoch(team.ID, repo, current) // stale validation rolls back the complete edit
	repos[0].Generation = 1
	save(team.ID, team.Revision, team.Name, repos, nil, http.StatusOK)
	wantFresh(team.ID, repo, current)
	wantEpoch(team.ID, otherRepo, otherEpoch)
}
