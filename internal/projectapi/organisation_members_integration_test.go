package projectapi

import (
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/store"
)

func TestOrganisationNamedMembersOnMigratedDatabase(t *testing.T) {
	db, err := store.Open(t.Context(), "sqlite:"+filepath.Join(t.TempDir(), "org.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := store.Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	for _, actor := range []struct {
		id, name string
		blocked  bool
	}{{userA, "alice", false}, {userB, "bob", false}, {userC, "charlie", true}} {
		if _, err := db.Exec(`INSERT INTO users(id,username,email,created_at,suspended) VALUES(?,?,?,?,?)`, actor.id, actor.name, actor.name+"@secret.example", nowUTC(), actor.blocked); err != nil {
			t.Fatal(err)
		}
	}
	mux := http.NewServeMux()
	Register(mux, db, func(r *http.Request) (string, error) { return r.Header.Get("X-Test-User"), nil })
	org := createOrg(t, mux, userA, "fixture-org")
	another := createOrg(t, mux, userA, "other-org")
	orgID := org["id"].(string)
	path := "/api/v1/organisations/" + orgID + "/members"
	for i, tc := range []struct {
		actor, body string
		code        int
	}{
		{"", `{"username":"bob","role":"developer"}`, 401},
		{userB, `{"username":"missing","role":"developer"}`, 403},
		{userA, `{"username":"charlie","role":"developer"}`, 404},
		{userA, `{"user_id":"` + userC + `","role":"developer"}`, 404},
		{userA, `{"username":"bob","user_id":"` + userB + `","role":"developer"}`, 422},
		{userA, `{"username":"bob"}`, 422},
		{userA, `{"username":"bob","role":"owner"}`, 422},
	} {
		rec := do(t, mux, http.MethodPost, path, tc.actor, tc.body)
		if rec.Code != tc.code || rec.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatalf("case %d: %d %s", i, rec.Code, rec.Body)
		}
	}
	if rec := do(t, mux, http.MethodPost, "/api/v1/organisations", userA, `{"slug":"fixture-org","name":"Duplicate"}`); rec.Code != 409 {
		t.Fatalf("duplicate slug did not receive conflict: %d %s", rec.Code, rec.Body)
	}
	joined := do(t, mux, http.MethodPost, path, userA, `{"username":"bob","role":"developer"}`)
	if joined.Code != 201 {
		t.Fatalf("adding member: %d %s", joined.Code, joined.Body)
	}
	member := decodeObject(t, joined)
	memberPath := path + "/" + member["id"].(string)
	cross := "/api/v1/organisations/" + another["id"].(string) + "/members/" + member["id"].(string)
	if member["user_id"] != userB || member["username"] != "bob" {
		t.Fatalf("member response lacks account identity: %v", member)
	}
	rec := do(t, mux, http.MethodGet, path, userB, "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"username":"alice"`) ||
		!strings.Contains(rec.Body.String(), `"username":"bob"`) || strings.Contains(rec.Body.String(), "secret.example") {
		t.Fatalf("member directory: %d %s", rec.Code, rec.Body)
	}
	for _, method := range []string{http.MethodPut, http.MethodDelete} {
		if rec := do(t, mux, method, memberPath, userB, `{"role":"maintainer"}`); rec.Code != 403 {
			t.Fatalf("non-owner mutated %s: %d %s", method, rec.Code, rec.Body)
		}
		if rec := do(t, mux, method, cross, userA, `{"role":"reporter"}`); rec.Code != 404 {
			t.Fatalf("cross-org mutated %s: %d %s", method, rec.Code, rec.Body)
		}
	}
	if rec := do(t, mux, http.MethodPut, memberPath, userA, `{"role":"reporter"}`); rec.Code != 200 {
		t.Fatalf("role change: %d %s", rec.Code, rec.Body)
	}
	if rec := do(t, mux, http.MethodDelete, memberPath, userA, ""); rec.Code != 204 {
		t.Fatalf("membership removal: %d %s", rec.Code, rec.Body)
	}
	if rec := do(t, mux, http.MethodGet, path, userB, ""); rec.Code != 403 {
		t.Fatalf("removed member still sees members: %d %s", rec.Code, rec.Body)
	}
}
