package projectapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Open-VCS/VersionLab/internal/instanceconfig"
	"github.com/Open-VCS/VersionLab/internal/store"
)

func TestTeamInvitationLifecycle(t *testing.T) {
	db, err := store.Open(t.Context(), "sqlite:"+filepath.Join(t.TempDir(), "invitations.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := store.Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	for _, u := range []struct{ id, name string }{{userA, "alice"}, {userB, "bob"}, {userC, "charlie"}} {
		if _, err := db.Exec("INSERT INTO users(id,username,email,created_at,suspended) VALUES(?,?,?,?,FALSE)",
			u.id, u.name, u.name+"@fixture.test", nowUTC()); err != nil {
			t.Fatal(err)
		}
	}
	config, err := instanceconfig.Open(filepath.Join(t.TempDir(), "versionlab.toml"), instanceconfig.Options{})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	Register(mux, db, func(r *http.Request) (string, error) { return r.Header.Get("X-Test-User"), nil }, config)
	org := createOrg(t, mux, userA, "invite-fixture")["id"].(string)
	orgPath := "/api/v1/teams/" + org
	invites := orgPath + "/invitations"
	teams := orgPath + "/access-groups"
	inbox := "/api/v1/user/team-invitations"
	check := func(method, path, actor, payload string, want int) string {
		t.Helper()
		r := do(t, mux, method, path, actor, payload)
		if r.Code != want || r.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatalf("%s %s: %d want %d: %s", method, path, r.Code, want, r.Body)
		}
		return r.Body.String()
	}
	receive := func(actor string) invitationResponse {
		t.Helper()
		raw := check(http.MethodGet, inbox, actor, "", 200)
		var found []invitationResponse
		if err := json.Unmarshal([]byte(raw), &found); err != nil || len(found) != 1 || found[0].ID == "" || strings.Contains(raw, "@fixture.test") {
			t.Fatalf("invalid received invitation: %s %v", raw, err)
		}
		return found[0]
	}
	countMemberships := func(user string, want int, target string) {
		t.Helper()
		var n int
		err := db.QueryRow("SELECT COUNT(*) FROM memberships WHERE team_id=? AND user_id=?", target, user).Scan(&n)
		if err != nil || n != want {
			t.Fatalf("membership count for %s=%d, want %d (%v)", user, n, want, err)
		}
	}
	send := func(account, proposed, team, revision string) string {
		raw, _ := json.Marshal(invitationInput{Username: account, Role: role(proposed), AccessGroupID: team, AccessGroupRevision: revision})
		return string(raw)
	}
	const charlie = `{"username":"charlie","role":"developer"}`
	check(http.MethodGet, inbox, "", "", 401)
	check(http.MethodPost, invites, userB, charlie, 403)
	check(http.MethodGet, invites, userB, "", 403)
	check(http.MethodPost, invites, userA, `{"username":"bob","role":"owner"}`, 422)

	var team store.AccessGroup
	if err := json.Unmarshal([]byte(check(http.MethodPost, teams, userA, `{"name":"Art"}`, 201)), &team); err != nil {
		t.Fatal(err)
	}
	assertExpiry := func(inv invitationResponse, sentAfter, sentBefore time.Time, lifetime time.Duration) {
		t.Helper()
		if inv.ExpiresAt < sentAfter.Add(lifetime).Unix() || inv.ExpiresAt > sentBefore.Add(lifetime).Unix() {
			t.Fatalf("unexpected expiry %d for lifetime %s", inv.ExpiresAt, lifetime)
		}
	}
	sentAt := nowUTC()
	check(http.MethodPost, invites, userA, send("bob", "reporter", team.ID, team.Revision), 204)
	bobPending := receive(userB)
	assertExpiry(bobPending, sentAt, nowUTC(), 7*24*time.Hour)
	if _, err := config.Update(config.Snapshot().Revision, map[string]json.RawMessage{instanceconfig.TeamInvitationLifetimeKey: json.RawMessage("1")}); err != nil {
		t.Fatal(err)
	}
	sentAt = nowUTC()
	check(http.MethodPost, invites, userA, send("charlie", "guest", team.ID, team.Revision), 204)
	charliePending := receive(userC)
	assertExpiry(charliePending, sentAt, nowUTC(), time.Hour)
	check(http.MethodPost, invites, userA, send("bob", "developer", team.ID, team.Revision), 409)
	if stillPending := receive(userB); stillPending != bobPending {
		t.Fatalf("new policy or duplicate issuance changed an existing invitation: %+v", stillPending)
	}
	if bobPending.Recipient != "bob" || bobPending.Inviter != "alice" || bobPending.AccessGroupName != "Art" || bobPending.Role != "reporter" {
		t.Fatalf("incorrect pending scope: %+v", bobPending)
	}
	outgoing := check(http.MethodGet, invites, userA, "", 200)
	for _, id := range []string{bobPending.ID, charliePending.ID} {
		if !strings.Contains(outgoing, id) {
			t.Fatalf("missing owner view of pending invitation: %s", outgoing)
		}
	}
	countMemberships(userB, 0, org)
	check(http.MethodGet, orgPath+"/members", userB, "", 403)
	check(http.MethodPost, inbox+"/"+bobPending.ID+"/accept", userC, "", 404)
	check(http.MethodDelete, inbox+"/"+bobPending.ID, userC, "", 404)
	check(http.MethodPost, inbox+"/"+bobPending.ID+"/accept", userB, "", 204)
	check(http.MethodPost, inbox+"/"+bobPending.ID+"/accept", userB, "", 404)
	check(http.MethodPost, inbox+"/"+charliePending.ID+"/accept", userC, "", 204)
	for id, role := range map[string]string{userB: "reporter", userC: "guest"} {
		var got string
		err := db.QueryRow("SELECT m.role FROM memberships m JOIN access_group_members t ON t.membership_id=m.id WHERE m.user_id=? AND t.access_group_id=?", id, team.ID).Scan(&got)
		if err != nil || got != role {
			t.Fatalf("accepted team membership=%q want %q: %v", got, role, err)
		}
	}

	if err := json.Unmarshal([]byte(check(http.MethodPost, teams, userA, `{"name":"Design"}`, 201)), &team); err != nil {
		t.Fatal(err)
	}
	check(http.MethodPost, invites, userA, send("bob", "maintainer", team.ID, team.Revision), 204)
	existing := receive(userB)
	if existing.Role != "" {
		t.Fatalf("role grant changed on team invitation: %+v", existing)
	}
	check(http.MethodPost, inbox+"/"+existing.ID+"/accept", userB, "", 204)
	var role string
	if err := db.QueryRow("SELECT role FROM memberships WHERE team_id=? AND user_id=?", org, userB).Scan(&role); err != nil || role != "reporter" {
		t.Fatalf("team invitation changed existing role to %s (%v)", role, err)
	}

	other := createOrg(t, mux, userA, "other-invites")["id"].(string)
	otherPath := "/api/v1/teams/" + other
	otherInvites := otherPath + "/invitations"
	check(http.MethodPost, otherInvites, userA, charlie, 204)
	declined := receive(userC)
	check(http.MethodDelete, inbox+"/"+declined.ID, userC, "", 204)
	check(http.MethodPost, inbox+"/"+declined.ID+"/accept", userC, "", 404)

	check(http.MethodPost, otherInvites, userA, charlie, 204)
	expired := receive(userC)
	if _, err := db.Exec("UPDATE team_invitations SET expires_at=? WHERE id=?", nowUTC().Unix(), expired.ID); err != nil {
		t.Fatal(err)
	}
	check(http.MethodPost, inbox+"/"+expired.ID+"/accept", userC, "", 409)
	check(http.MethodPost, otherInvites, userA, charlie, 204)
	revoked := receive(userC)
	check(http.MethodDelete, invites+"/"+revoked.ID, userA, "", 404)
	check(http.MethodDelete, otherInvites+"/"+revoked.ID, userA, "", 204)
	check(http.MethodPost, inbox+"/"+revoked.ID+"/accept", userC, "", 404)
	countMemberships(userC, 0, other)

	var otherTeam store.AccessGroup
	if err := json.Unmarshal([]byte(check(http.MethodPost, otherPath+"/access-groups", userA, `{"name":"QA"}`, 201)), &otherTeam); err != nil {
		t.Fatal(err)
	}
	check(http.MethodPost, otherInvites, userA, send("charlie", "guest", otherTeam.ID, otherTeam.Revision), 204)
	stale := receive(userC)
	// Change the stored set of live repository grants through the same
	// tables the team settings mutation writes. The pending scope cannot expand silently.
	project := newUUID()
	repo := newUUID()
	stamp := formatTime(nowUTC())
	for _, stmt := range []struct {
		query string
		args  []any
	}{
		{"INSERT INTO projects(id,team_id,slug,name,created_at) VALUES (?,?,'p','P',?)", []any{project, other, stamp}},
		{"INSERT INTO repositories(id,project_id,storage_id,owner_id,slug,visibility,lore_remote_name,provisioning_state,created_at) VALUES (?,?,?,?,'qa','private','alice/qa','active',?)", []any{repo, project, newUUID(), userA, stamp}},
		{"INSERT INTO access_group_repositories(access_group_id,repository_id,generation) VALUES (?,?,0)", []any{otherTeam.ID, repo}},
	} {
		if _, err := db.Exec(stmt.query, stmt.args...); err != nil {
			t.Fatal(err)
		}
	}
	check(http.MethodPost, inbox+"/"+stale.ID+"/accept", userC, "", 409)
	countMemberships(userC, 0, other)

	var bob struct{ ID string }
	if err := json.Unmarshal([]byte(check(http.MethodPost, otherPath+"/members", userA, `{"username":"bob","role":"guest"}`, 201)), &bob); err != nil {
		t.Fatal(err)
	}
	check(http.MethodPost, otherPath+"/ownership-transfer", userA, `{"membership_id":"`+bob.ID+`","confirm_username":"bob"}`, 200)
	check(http.MethodPost, inbox+"/"+stale.ID+"/accept", userC, "", 404)
	countMemberships(userC, 0, other)

	check(http.MethodPost, otherInvites, userB, charlie, 204)
	pending := receive(userC)
	// Either explicit answer may win if two browser tabs race. It must never
	// appear declined while granting a membership.
	decision := make(chan int, 2)
	start := make(chan struct{})
	go func() {
		<-start
		r := httptest.NewRequest(http.MethodPost, inbox+"/"+pending.ID+"/accept", nil)
		r.Header.Set("X-Test-User", userC)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		decision <- w.Code
	}()
	go func() {
		<-start
		r := httptest.NewRequest(http.MethodDelete, inbox+"/"+pending.ID, nil)
		r.Header.Set("X-Test-User", userC)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		decision <- w.Code
	}()
	close(start)
	first, second := <-decision, <-decision
	if !((first == 204 && second == 404) || (first == 404 && second == 204)) {
		t.Fatalf("concurrent invitation answers were not exclusive: %d, %d", first, second)
	}
	check(http.MethodPost, inbox+"/"+pending.ID+"/accept", userC, "", 404)

}
