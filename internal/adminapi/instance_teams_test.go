package adminapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/authapi"
	"github.com/Open-VCS/SourceLab/internal/projectapi"
	"github.com/google/uuid"
)

func TestInstanceTeamManagementAndOrdinaryOwnerSeparation(t *testing.T) {
	env := newTestEnv(t)
	admin := env.register("operator", "operator@example.test", "disposable-password")
	owner := env.register("team-owner", "owner@example.test", "disposable-password")
	member := env.register("teammate", "teammate@example.test", "disposable-password")
	outsider := env.register("outsider", "outsider@example.test", "disposable-password")
	projectapi.Register(env.mux, env.db, func(r *http.Request) (string, error) { return authapi.UserID(r, env.db) })
	org, team, origin, next, other, rev := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := env.db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec("INSERT INTO teams(id,name,slug,created_at) VALUES (?,'Sound Studio','sound',?)", org, "2026-12-10T00:00:00Z")
	for _, m := range []struct{ ID, User, Role string }{{origin, owner.UserID, "owner"}, {next, member.UserID, "developer"}, {other, outsider.UserID, "developer"}} {
		exec("INSERT INTO memberships(id,team_id,user_id,role,created_at) VALUES (?,?,?,?,?)", m.ID, org, m.User, m.Role, "2026-12-10T00:00:00Z")
	}
	exec("INSERT INTO access_groups(id,team_id,name,name_key,owner_membership_id,revision) VALUES (?,?,'Audio','audio',?,?)", team, org, origin, rev)
	for _, m := range []string{origin, next} {
		exec("INSERT INTO access_group_members(access_group_id,membership_id) VALUES (?,?)", team, m)
	}
	path := adminTeamsPath + "/" + team
	expect := func(method, path string, client testClient, body any, want int) []byte {
		t.Helper()
		rec := env.request(method, path, client, body)
		if rec.Code != want {
			t.Fatalf("%s %s = %d want %d: %s", method, path, rec.Code, want, rec.Body)
		}
		return rec.Body.Bytes()
	}
	expect("GET", adminTeamsPath, testClient{}, nil, 401)
	expect("GET", adminTeamsPath, owner, nil, 403)
	expect("GET", path+"/owners", owner, nil, 403)
	expect("PATCH", path, owner, map[string]string{"revision": rev, "name": "NotAllowed"}, 403)
	expect("PATCH", path, testClient{Session: admin.Session}, map[string]string{"revision": rev, "name": "NoCSRF"}, 403)
	raw := expect("GET", adminTeamsPath+"?q=studio", admin, nil, 200)
	var list struct {
		Items []adminTeam
		Next  *string `json:"next_after"`
	}
	if json.Unmarshal(raw, &list) != nil || len(list.Items) != 1 || list.Items[0].MemberCount != 2 || list.Items[0].ActiveMemberCount != 2 || list.Items[0].OwnerUsername == nil || *list.Items[0].OwnerUsername != owner.Username || !list.Items[0].OwnerActive {
		t.Fatalf("wrong list: %s", raw)
	}
	if strings.Contains(string(raw), owner.Email) {
		t.Fatal("email leaked")
	}
	if got := string(expect("GET", adminTeamsPath+"?q=%25", admin, nil, 200)); !strings.Contains(got, `"items":[]`) {
		t.Fatalf("search wildcard not literal: %s", got)
	}
	raw = expect("GET", path+"/owners", admin, nil, 200)
	if !strings.Contains(string(raw), next) || strings.Contains(string(raw), other) {
		t.Fatalf("wrong candidate set: %s", raw)
	}
	expect("PATCH", path, admin, map[string]string{"revision": rev, "owner_membership_id": other}, 409)
	expect("PATCH", path, admin, map[string]string{"revision": rev, "owner_membership_id": ""}, 422)
	expect("PATCH", path, admin, map[string]string{"revision": rev, "name": "Has whitespace"}, 422)
	out := expect("PATCH", path, admin, map[string]string{"revision": rev, "name": "Sound-Design"}, 200)
	var result adminTeam
	if json.Unmarshal(out, &result) != nil || result.Name != "Sound-Design" || result.Revision == rev {
		t.Fatalf("rename not persisted: %s", out)
	}
	expect("PATCH", path, admin, map[string]string{"revision": rev, "owner_membership_id": next}, 409)
	exec("UPDATE users SET suspended=TRUE WHERE id=?", member.UserID)
	expect("PATCH", path, admin, map[string]string{"revision": result.Revision, "owner_membership_id": next}, 409)
	exec("UPDATE users SET suspended=FALSE WHERE id=?", member.UserID)
	// Fail the audit insert and require rollback of the actual team update.
	exec("CREATE TRIGGER reject_admin_access_group_audit BEFORE INSERT ON admin_access_group_audit BEGIN SELECT RAISE(ABORT,'fixture'); END")
	expect("PATCH", path, admin, map[string]string{"revision": result.Revision, "owner_membership_id": next}, 500)
	exec("DROP TRIGGER reject_admin_access_group_audit")
	raw = expect("PATCH", path, admin, map[string]string{"revision": result.Revision, "owner_membership_id": next}, 200)
	if json.Unmarshal(raw, &result) != nil || result.OwnerMembershipID == nil || *result.OwnerMembershipID != next || result.MemberCount != 2 {
		t.Fatalf("wrong ownership or changed grants: %s", raw)
	}
	if env.count("SELECT COUNT(*) FROM admin_access_group_audit WHERE actor_id=? AND access_group_id=?", admin.UserID, team) != 2 ||
		env.count("SELECT COUNT(*) FROM admin_access_group_audit WHERE action='transfer_owner' AND previous_owner=? AND next_owner=?", origin, next) != 1 {
		t.Fatal("audit missing")
	}
	hist := path + "/history"
	for _, client := range []testClient{owner, member, outsider} {
		expect("GET", hist, client, nil, 403)
	}
	expect("GET", hist, testClient{}, nil, 401)
	expect("GET", adminTeamsPath+"/"+uuid.NewString()+"/history", admin, nil, 404)
	expect("GET", adminTeamsPath+"/invalid/history", admin, nil, 404)
	normal := "/api/v1/teams/" + org + "/access-groups/" + team + "/name"
	expect("PATCH", normal, owner, map[string]string{"revision": result.Revision, "name": "NoLongerOwner"}, 403)
	expect("PATCH", normal, member, map[string]string{"revision": result.Revision, "name": "OwnedTeam"}, 200)
	noStore := env.request("GET", hist, admin, nil)
	if noStore.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatal("admin history must not be cached")
	}
	history := string(noStore.Body.Bytes())
	for _, value := range []string{admin.Email, origin, next, "Sound-Design", "OwnedTeam", "previous_owner", "next_owner", "membership_id"} {
		if strings.Contains(history, value) {
			t.Fatalf("history included non-projected data: %s", history)
		}
	}
	var page struct {
		Items []accessGroupHistoryEntry `json:"items"`
	}
	if err := json.Unmarshal([]byte(history), &page); err != nil || len(page.Items) != 2 {
		t.Fatalf("administrative changes only: %v %s", err, history)
	}
	actions := map[string]bool{}
	for _, item := range page.Items {
		if item.ActorID != admin.UserID || item.ActorUsername == nil || *item.ActorUsername != admin.Username {
			t.Fatalf("incorrect actor: %+v", item)
		}
		actions[item.Action] = true
	}
	if !actions["transfer_owner"] || !actions["rename"] {
		t.Fatal("missing change")
	}
	// A legacy NULL owner is visible, never fabricated, and can be repaired
	// only to a member already assigned to the same team.
	legacy := uuid.NewString()
	exec("INSERT INTO access_groups(id,team_id,name,name_key,revision) VALUES (?,?,'Legacy','legacy',?)", legacy, org, rev)
	exec("INSERT INTO access_group_members(access_group_id,membership_id) VALUES (?,?)", legacy, next)
	legacyHist := adminTeamsPath + "/" + legacy + "/history"
	if got := string(expect("GET", legacyHist, admin, nil, 200)); !strings.Contains(got, `"items":[]`) {
		t.Fatalf("expected empty history: %s", got)
	}
	expect("GET", legacyHist+"?before="+page.Items[0].ID, admin, nil, 400)
	expect("PATCH", adminTeamsPath+"/"+legacy, admin, map[string]string{"revision": rev, "owner_membership_id": origin}, 409)
	expect("PATCH", adminTeamsPath+"/"+legacy, admin, map[string]string{"revision": rev, "owner_membership_id": next}, 200)
	if env.count("SELECT COUNT(*) FROM admin_access_group_audit WHERE action='repair_owner' AND access_group_id=?", legacy) != 1 {
		t.Fatal("repair not audited")
	}
	raw = expect("GET", legacyHist, admin, nil, 200)
	if err := json.Unmarshal(raw, &page); err != nil || len(page.Items) != 1 || page.Items[0].Action != "repair_owner" {
		t.Fatalf("wrong repair history %v %s", err, raw)
	}
}

func TestInstanceTeamsStablePagination(t *testing.T) {
	env := newTestEnv(t)
	admin := env.register("team-admin", "teams@example.test", "disposable-password")
	org := uuid.NewString()
	if _, err := env.db.Exec("INSERT INTO teams(id,name,slug,created_at) VALUES (?,'Studio','studio',?)", org, "2026-12-10T00:00:00Z"); err != nil {
		t.Fatal(err)
	}
	for i := range adminTeamPage + 2 {
		name := fmt.Sprintf("Audio-%02d", i)
		if _, err := env.db.Exec("INSERT INTO access_groups(id,team_id,name,name_key,revision) VALUES (?,?,?,?,?)", uuid.NewString(), org, name, strings.ToLower(name), uuid.NewString()); err != nil {
			t.Fatal(err)
		}
	}
	fetch := func(after string) ([]adminTeam, *string) {
		t.Helper()
		rec := env.request("GET", adminTeamsPath+"?q=AuDIo&after="+after, admin, nil)
		var page struct {
			Items []adminTeam
			Next  *string `json:"next_after"`
		}
		if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &page) != nil {
			t.Fatalf("team page: %d %s", rec.Code, rec.Body)
		}
		return page.Items, page.Next
	}
	first, cursor := fetch("")
	if len(first) != adminTeamPage || cursor == nil || *cursor != first[len(first)-1].ID {
		t.Fatal("bad first page or cursor")
	}
	rest, end := fetch(*cursor)
	if len(rest) != 2 || end != nil || rest[0].ID <= *cursor || rest[1].ID <= rest[0].ID {
		t.Fatal("page omitted or repeated a team")
	}
}
