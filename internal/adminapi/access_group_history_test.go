package adminapi

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/google/uuid"
)

func TestAccessGroupHistoryPagination(t *testing.T) {
	env := newTestEnv(t)
	admin := env.register("audit-admin", "audit-admin@example.test", "disposable-password")
	group, team, other, actor := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := env.db.Exec(sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{team, other} {
		exec("INSERT INTO teams(id,name,slug,created_at) VALUES (?,?,?,?)", id, id, id, "2026-12-12T00:00:00Z")
	}
	exec("INSERT INTO access_groups(id,team_id,name,name_key,revision) VALUES (?,?,'UI','ui',?)", group, team, uuid.NewString())
	id := func(i int) string { return fmt.Sprintf("00000000-0000-4000-8000-%012d", i) }
	add := func(i int, ts, namespace, action string) {
		exec("INSERT INTO admin_access_group_audit(id,actor_id,team_id,access_group_id,action,previous_owner,next_owner,occurred_at) VALUES (?,?,?,?,?,'','',?)",
			id(i), actor, namespace, group, action, ts)
	}
	for i := range adminTeamPage + 3 {
		stamp := "2026-12-12T14:00:00.1Z"
		if i == 0 {
			stamp = "2026-12-12T14:00:00Z"
		} else if i == 1 {
			stamp = "2026-12-12T14:00:00.01Z"
		}
		add(i, stamp, team, "rename")
	}
	add(97, "2026-12-17T00:00:00Z", other, "rename")
	add(98, "2026-12-17T00:00:00Z", team, "unexpected")
	fetch := func(before string, want int) ([]accessGroupHistoryEntry, *string) {
		t.Helper()
		r := env.request("GET", adminTeamsPath+"/"+group+"/history?before="+before, admin, nil)
		if r.Code != want {
			t.Fatalf("status %d: %s", r.Code, r.Body)
		}
		if want != 200 {
			return nil, nil
		}
		var p struct {
			Items []accessGroupHistoryEntry
			Next  *string `json:"next_before"`
		}
		if err := json.Unmarshal(r.Body.Bytes(), &p); err != nil {
			t.Fatal(err)
		}
		return p.Items, p.Next
	}
	first, next := fetch("", 200)
	if len(first) != adminTeamPage || next == nil || *next != first[len(first)-1].ID {
		t.Fatalf("bad first page: %+v %v", first, next)
	}
	add(99, "2026-12-18T00:00:00Z", team, "rename")
	second, end := fetch(*next, 200)
	if len(second) != 3 || end != nil {
		t.Fatalf("bad next page: %+v", second)
	}
	for i, row := range append(first, second...) {
		if row.ID != id(adminTeamPage+2-i) || row.ActorUsername != nil || row.ActorID != actor {
			t.Fatalf("bad order or deleted actor handling: %d %+v", i, row)
		}
	}
	for _, bad := range []string{"invalid", id(97), id(98), uuid.NewString()} {
		fetch(bad, 400)
	}
	legacy := env.register("legacy-auditor", "legacy-auditor@example.test", "disposable-password")
	exec("UPDATE users SET username=? WHERE id=?", "former.email@example.test", legacy.UserID)
	exec("UPDATE admin_access_group_audit SET actor_id=? WHERE id=?", legacy.UserID, id(99))
	withLegacy, _ := fetch("", 200)
	if withLegacy[0].ActorID != legacy.UserID || withLegacy[0].ActorUsername != nil {
		t.Fatal("email-shaped historical account handle was not redacted")
	}

}
