package projectapi

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-VCS/VersionLab/internal/instanceconfig"
	"github.com/Open-VCS/VersionLab/internal/store"
)

func TestTeamCreationPolicyLeavesManagementAndOwnerPermissionsIntact(t *testing.T) {
	db, err := store.Open(t.Context(), "sqlite:"+filepath.Join(t.TempDir(), "teams.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := store.Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	for _, user := range []struct {
		id, name string
		admin    bool
	}{{userA, "alice", false}, {userB, "bob", true}} {
		if _, err := db.ExecContext(t.Context(), "INSERT INTO users(id,username,email,created_at,is_admin) VALUES (?,?,?,?,?)", user.id, user.name, user.name+"@example.test", nowUTC(), user.admin); err != nil {
			t.Fatal(err)
		}
	}
	m, err := instanceconfig.Open(filepath.Join(t.TempDir(), "instance.toml"), instanceconfig.Options{})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	Register(mux, db, func(r *http.Request) (string, error) { return r.Header.Get("X-Test-User"), nil }, m)
	org := createOrg(t, mux, userA, "team-creation-policy")["id"].(string)
	path := "/api/v1/teams/" + org + "/access-groups"
	call := func(method, target, user, body string, want int, text string) map[string]any {
		t.Helper()
		resp := do(t, mux, method, target, user, body)
		if resp.Code != want || !strings.Contains(resp.Body.String(), text) {
			t.Fatalf("%s %s = %d: %s", method, target, resp.Code, resp.Body)
		}
		var out map[string]any
		_ = json.Unmarshal(resp.Body.Bytes(), &out)
		return out
	}
	if _, err := m.Update(m.Snapshot().Revision, map[string]json.RawMessage{instanceconfig.AllowUserTeamCreationKey: json.RawMessage("false")}); err != nil {
		t.Fatal(err)
	}
	call("POST", "/api/v1/teams", userA, `{"name":"Denied team","slug":"denied-team"}`, 403, "restricted by instance policy")
	call("POST", "/api/v1/teams", userB, `{"name":"Admin team","slug":"admin-team"}`, 201, "Admin team")
	team := call("POST", path, userA, `{"name":"Existing"}`, 201, "Existing")
	if _, err := m.Update(m.Snapshot().Revision, map[string]json.RawMessage{instanceconfig.AllowUserAccessGroupCreationKey: json.RawMessage("false")}); err != nil {
		t.Fatal(err)
	}
	call("POST", path, userA, `{"name":"Denied"}`, 403, "only instance administrators")
	call("POST", path, userB, `{"name":"Not-owner"}`, 403, "only team owners")
	input, err := json.Marshal(map[string]any{"name": "Renamed", "revision": team["revision"], "membership_ids": team["membership_ids"]})
	if err != nil {
		t.Fatal(err)
	}
	call("PUT", path+"/"+team["id"].(string), userA, string(input), 200, "Renamed")
	call("GET", path, userA, "", 200, "Renamed")
	if _, err := db.ExecContext(t.Context(), "UPDATE users SET is_admin=TRUE WHERE id=?", userA); err != nil {
		t.Fatal(err)
	}
	call("POST", path, userA, `{"name":"Administrator-owned"}`, 201, "Administrator-owned")
}
