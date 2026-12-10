package repoapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/projectapi"
	"github.com/Open-VCS/SourceLab/internal/store"
	"github.com/google/uuid"
)

type heldCreateLore struct {
	fakeCLI
	entered chan struct{}
	release chan struct{}
}

func (f *heldCreateLore) Create(ctx context.Context, dir, name string) (string, error) {
	close(f.entered)
	select {
	case <-f.release:
		return strings.Repeat("a", 32), nil
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

func TestGovernedCreateAndTeamDeletionFences(t *testing.T) {
	db, err := store.Open(t.Context(), "sqlite:"+filepath.Join(t.TempDir(), "governed.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err = store.Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	seed := seedBase(t, db)
	team, rev, member := uuid.NewString(), uuid.NewString(), uuid.NewString()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec("INSERT INTO memberships(id,organisation_id,user_id,role,created_at) VALUES (?,?,?,'developer',?)", member, seed.OrgID, seed.OutsiderID, nowTimestamp())
	exec("INSERT INTO organisation_teams(id,organisation_id,name,name_key,revision,owner_membership_id) VALUES (?,?,'Tools','tools',?,?)", team, seed.OrgID, rev, member)
	exec("INSERT INTO organisation_team_members(team_id,membership_id) VALUES (?,?)", team, member)
	cli := &heldCreateLore{entered: make(chan struct{}), release: make(chan struct{}, 1)}
	defer func() {
		select {
		case cli.release <- struct{}{}:
		default:
		}
	}()
	mux := http.NewServeMux()
	projectapi.Register(mux, db, testUserID)
	cfg, err := instanceconfig.Open(filepath.Join(t.TempDir(), "instance.toml"), instanceconfig.Options{})
	if err != nil {
		t.Fatal(err)
	}
	RegisterWithOptions(mux, db, testUserID, cli, Options{Root: t.TempDir(), Configuration: cfg})
	projectPath := "/api/v1/organisations/" + seed.OrgID + "/projects/" + seed.ProjectID
	teamsPath := "/api/v1/organisations/" + seed.OrgID + "/teams/" + team + "?revision=" + rev
	policyPath := projectPath + "/repository-creation-policy"
	createPath := "/api/v1/projects/" + seed.ProjectID + "/repos"
	expect := func(method, path, actor string, body any, want int) *httptest.ResponseRecorder {
		t.Helper()
		rec := request(t, mux, method, path, actor, body)
		if rec.Code != want {
			t.Fatalf("%s %s=%d want %d: %s", method, path, rec.Code, want, rec.Body)
		}
		return rec
	}
	resp := expect("GET", policyPath+"?team_id="+team, seed.OwnerID, nil, 200)
	if !strings.Contains(resp.Body.String(), member) || !strings.Contains(resp.Body.String(), `"can_choose_team":true`) {
		t.Fatalf("owner policy view missing exact active selection: %s", resp.Body)
	}
	expect("GET", policyPath, seed.OutsiderID, nil, 403)
	expect("PUT", policyPath, seed.OutsiderID, map[string]any{"team_id": team, "revision": "", "allowed_membership_ids": []string{member}}, 403)
	expect("PUT", policyPath, seed.OwnerID, map[string]any{"team_id": team, "revision": "", "allowed_membership_ids": []string{member}}, 204)
	if _, err = cfg.Update(cfg.Snapshot().Revision, map[string]json.RawMessage{instanceconfig.AllowUserRepositoryCreationKey: json.RawMessage("false")}); err != nil {
		t.Fatal(err)
	}
	denied := expect("POST", createPath, seed.OutsiderID, map[string]string{"slug": "instance-denied", "governing_team_id": team}, 403)
	if !strings.Contains(denied.Body.String(), "only instance administrators") {
		t.Fatal("scope did not preserve higher instance gate")
	}
	if _, err = cfg.Update(cfg.Snapshot().Revision, map[string]json.RawMessage{instanceconfig.AllowUserRepositoryCreationKey: json.RawMessage("true")}); err != nil {
		t.Fatal(err)
	}
	for _, actor := range []string{seed.OwnerID, seed.OutsiderID} {
		r := expect("GET", "/api/v1/user/repository-destinations", actor, nil, 200)
		if got := strings.Contains(r.Body.String(), team); got != (actor == seed.OutsiderID) {
			t.Fatalf("incorrect destination eligibility for %s: %s", actor, r.Body)
		}
	}
	var policyRevision string
	if err := db.QueryRow("SELECT revision FROM team_repository_creation_policies WHERE project_id=?", seed.ProjectID).Scan(&policyRevision); err != nil {
		t.Fatal(err)
	}
	expect("POST", createPath, seed.OwnerID, map[string]string{"slug": "unlisted", "governing_team_id": team}, 403)
	expect("POST", createPath, seed.OutsiderID, map[string]string{"slug": "unconfirmed"}, 409)
	expect("POST", createPath, seed.OutsiderID, map[string]string{"slug": "foreign-scope", "governing_team_id": uuid.NewString()}, 409)
	done := make(chan *httptest.ResponseRecorder, 1)
	payload, _ := json.Marshal(map[string]string{"slug": "created-by-team", "governing_team_id": team})
	go func() {
		r := httptest.NewRequest("POST", createPath, bytes.NewReader(payload))
		r.Header.Set("X-Test-User", seed.OutsiderID)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		done <- w
	}()
	select {
	case <-cli.entered:
	case result := <-done:
		t.Fatalf("creation aborted early: %d %s", result.Code, result.Body)
	case <-time.After(5 * time.Second):
		t.Fatal("native creation did not start")
	}
	blocked := expect("DELETE", teamsPath, seed.OwnerID, nil, 409)
	if !strings.Contains(blocked.Body.String(), "creation must complete") {
		t.Fatalf("ambiguous error: %s", blocked.Body)
	}
	expect("DELETE", projectPath, seed.OwnerID, nil, 409)
	expect("DELETE", "/api/v1/organisations/"+seed.OrgID, seed.OwnerID, nil, 409)
	cli.release <- struct{}{}
	var repo repositoryResponse
	select {
	case r := <-done:
		if r.Code != 201 || json.Unmarshal(r.Body.Bytes(), &repo) != nil || repo.ID == "" {
			t.Fatalf("create %d: %s", r.Code, r.Body)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("durable creation did not finish")
	}
	var actualTeam string
	if err := db.QueryRow("SELECT team_id FROM team_repository_lineage WHERE repository_id=?", repo.ID).Scan(&actualTeam); err != nil || actualTeam != team {
		t.Fatal("not durably owned by governing team")
	}
	var teamGrants int
	if err := db.QueryRow("SELECT COUNT(*) FROM organisation_team_repositories WHERE repository_id=?", repo.ID).Scan(&teamGrants); err != nil || teamGrants != 0 {
		t.Fatalf("creation silently added grants: %d %v", teamGrants, err)
	}
	repoPath := "/api/v1/repos/" + repo.ID
	expect("PATCH", repoPath, seed.OutsiderID, map[string]bool{"archived": true}, 200)
	expect("DELETE", teamsPath, seed.OwnerID, nil, 409)
	expect("PUT", policyPath, seed.OwnerID, map[string]any{"team_id": "", "revision": policyRevision, "allowed_membership_ids": []string{}}, 204)
	expect("DELETE", teamsPath, seed.OwnerID, nil, 409)
	expect("DELETE", repoPath, seed.OutsiderID, map[string]string{"confirm": repo.Slug}, 204)
	expect("DELETE", teamsPath, seed.OwnerID, nil, 204)
}

func TestOrdinaryTeamGrantIsNotGovernedOwnership(t *testing.T) {
	db, err := store.Open(t.Context(), "sqlite:"+filepath.Join(t.TempDir(), "ordinary.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err = store.Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	seed := seedBase(t, db)
	repo, _ := insertActiveRepository(t, db, seed, "private")
	team, rev := uuid.NewString(), uuid.NewString()
	if _, err = db.Exec("INSERT INTO organisation_teams(id,organisation_id,name,name_key,revision) VALUES (?,?,'Access','access',?)", team, seed.OrgID, rev); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("INSERT INTO organisation_team_repositories(team_id,repository_id,generation) VALUES (?,?,0)", team, repo); err != nil {
		t.Fatal(err)
	}
	// A startup upgrade must not infer ownership from existing grants.
	if err = store.Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	projectapi.Register(mux, db, testUserID)
	r := request(t, mux, "DELETE", "/api/v1/organisations/"+seed.OrgID+"/teams/"+team+"?revision="+rev, seed.OwnerID, nil)
	if r.Code != 204 {
		t.Fatalf("ordinary grant blocked unrelated deletion: %d %s", r.Code, r.Body)
	}
	var count int
	if err = db.QueryRow("SELECT COUNT(*) FROM repositories WHERE id=?", repo).Scan(&count); err != nil || count != 1 {
		t.Fatal("team deletion cascaded to repo")
	}
}

type uncertainGovernedDeleteLore struct {
	fakeCLI
	last []string
}

func (f *uncertainGovernedDeleteLore) RunWithAccessToken(_ context.Context, _ string, _ string, args ...string) (string, error) {
	f.last = append([]string(nil), args...)
	return "", errors.New("fixture native outcome is unknown")
}

func TestGovernedRepositoryRetainsLineageOnUncertainNativeRetry(t *testing.T) {
	db, err := store.Open(t.Context(), "sqlite:"+filepath.Join(t.TempDir(), "uncertain.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err = store.Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	seed := seedBase(t, db)
	id, _ := insertActiveRepository(t, db, seed, "private")
	native := strings.Repeat("a", 32)
	if _, err = db.Exec("UPDATE repositories SET lore_repository_id=?,provisioning_state='deleting' WHERE id=?", native, id); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("INSERT INTO team_repository_lineage(repository_id,team_id,organisation_id,project_id) VALUES (?,?,?,?)", id, uuid.NewString(), seed.OrgID, seed.ProjectID); err != nil {
		t.Fatal(err)
	}
	var storage, slug string
	if err = db.QueryRow("SELECT storage_id,slug FROM repositories WHERE id=?", id).Scan(&storage, &slug); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	loreDir := filepath.Join(root, storage, ".lore")
	if err = os.MkdirAll(loreDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(loreDir, "id"), bytes.Repeat([]byte{0xaa}, 16), 0600); err != nil {
		t.Fatal(err)
	}
	cli := &uncertainGovernedDeleteLore{}
	mux := http.NewServeMux()
	RegisterWithOptions(mux, db, testUserID, cli, Options{Root: root, RemoteBaseURL: "lores://127.0.0.1:41337"})
	r := request(t, mux, "DELETE", "/api/v1/repos/"+id, seed.OwnerID, map[string]string{"confirm": slug})
	if r.Code != 502 || strings.Join(cli.last, " ") != "--json repository delete "+native {
		t.Fatalf("did not require exact native proof: %d %s args=%v", r.Code, r.Body, cli.last)
	}
	for _, table := range []string{"repositories WHERE id=?", "team_repository_lineage WHERE repository_id=?"} {
		var n int
		if err = db.QueryRow("SELECT COUNT(*) FROM "+table, id).Scan(&n); err != nil || n != 1 {
			t.Fatalf("ambiguous retry released %s: %d %v", table, n, err)
		}
	}
}
