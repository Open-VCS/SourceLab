package projectapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/store"
)

func TestAtomicOrganisationOwnershipTransfer(t *testing.T) {
	db, err := store.Open(t.Context(), "sqlite:"+filepath.Join(t.TempDir(), "org.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := store.Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	for _, actor := range []struct{ id, name string }{{userA, "alice"}, {userB, "bob"}, {userC, "charlie"}} {
		if _, err := db.Exec("INSERT INTO users(id, username, email, created_at, suspended) VALUES (?,?,?,?,FALSE)",
			actor.id, actor.name, actor.name+"@fixture.test", nowUTC()); err != nil {
			t.Fatal(err)
		}
	}
	mux := http.NewServeMux()
	Register(mux, db, func(r *http.Request) (string, error) { return r.Header.Get("X-Test-User"), nil })
	add := func(path, who string) string {
		t.Helper()
		r := do(t, mux, http.MethodPost, path+"/members", userA, `{"username":"`+who+`","role":"developer"}`)
		if r.Code != 201 {
			t.Fatalf("add %s = %d: %s", who, r.Code, r.Body)
		}
		return decodeObject(t, r)["id"].(string)
	}
	organisation := func(name string) string {
		return "/api/v1/organisations/" + createOrg(t, mux, userA, name)["id"].(string)
	}
	body := func(member, username string) string {
		raw, _ := json.Marshal(ownershipTransferRequest{MembershipID: member, ConfirmUsername: username})
		return string(raw)
	}
	path, other := organisation("transfer"), organisation("other")
	bob, charlie, cross := add(path, "bob"), add(path, "charlie"), add(other, "bob")
	roster := decodeArray(t, do(t, mux, http.MethodGet, path+"/members", userA, ""))
	var alice string
	for _, member := range roster {
		if member["username"] == "alice" {
			alice = member["id"].(string)
		}
	}

	if _, err := db.Exec("UPDATE users SET suspended=TRUE WHERE id=?", userC); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		actor, payload string
		want           int
	}{
		{"", body(bob, "bob"), 401},
		{userB, body(charlie, "charlie"), 403},
		{userA, body(cross, "bob"), 404},
		{userA, body(bob, "Bob"), 409},
		{userA, body(charlie, "charlie"), 409},
		{userA, body(alice, "alice"), 422},
		{userA, body(bob, ""), 422},
		{userA, body(bob, "bob") + "{}", 400},
	} {
		r := do(t, mux, http.MethodPost, path+"/ownership-transfer", tc.actor, tc.payload)
		if r.Code != tc.want || r.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatalf("transfer case %s = %d, want %d: %s", tc.payload, r.Code, tc.want, r.Body)
		}
	}
	r := do(t, mux, http.MethodPost, path+"/ownership-transfer", userA, body(bob, "bob"))
	var transferred ownershipTransferResponse
	if err := json.NewDecoder(r.Body).Decode(&transferred); r.Code != 200 || err != nil ||
		transferred.PreviousOwner.ID != alice || transferred.PreviousOwner.Role != string(roleGuest) ||
		transferred.NewOwner.ID != bob || transferred.NewOwner.Role != string(roleOwner) {
		t.Fatalf("transfer = %d: %+v (%v)", r.Code, transferred, err)
	}
	for _, action := range []struct{ verb, suffix, payload string }{
		{http.MethodPut, "", `{"name":"Unauthorized","slug":"transfer"}`},
		{http.MethodDelete, "", ""},
		{http.MethodPost, "/projects", `{"name":"Unauthorized","slug":"unauthorized"}`},
		{http.MethodPost, "/teams", `{"name":"Unauthorized"}`},
		{http.MethodPost, "/ownership-transfer", body(charlie, "charlie")},
		{http.MethodDelete, "/members/" + bob, ""},
	} {
		if r := do(t, mux, action.verb, path+action.suffix, userA, action.payload); r.Code != 403 {
			t.Fatalf("same former-owner session retained %s %s: %d %s", action.verb, action.suffix, r.Code, r.Body)
		}
	}
	if r := do(t, mux, http.MethodGet, path+"/teams", userB, ""); r.Code != 200 {
		t.Fatalf("same successor session lacks owner access: %d %s", r.Code, r.Body)
	}
	if r := do(t, mux, http.MethodGet, "/api/v1/organisations?ownership=owned", userA, ""); r.Code != 200 || strings.Contains(r.Body.String(), `"slug":"transfer"`) || !strings.Contains(r.Body.String(), `"slug":"other"`) {
		t.Fatalf("owned organisation filter: %d %s", r.Code, r.Body)
	}

	for i := 0; i < 12; i++ {
		racePath := organisation("race-" + newUUID())
		target := add(racePath, "bob")
		start := make(chan struct{})
		codes := make(chan int, 2)
		send := func(method, path, payload string) {
			<-start
			r := httptest.NewRequest(method, path, strings.NewReader(payload))
			r.Header.Set("X-Test-User", userA)
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, r)
			codes <- w.Code
		}
		go send(http.MethodPost, racePath+"/ownership-transfer", body(target, "bob"))
		go send(http.MethodDelete, racePath+"/members/"+target, "")
		close(start)
		x, y := <-codes, <-codes
		if !((x == 200 && y == 403) || (y == 200 && x == 403) || (x == 204 && y == 404) || (y == 204 && x == 404)) {
			t.Fatalf("concurrent transfer/removal: %d %d", x, y)
		}
		var count int
		if err := db.QueryRowContext(context.Background(), "SELECT COUNT(*) FROM memberships WHERE organisation_id=? AND role='owner'", strings.TrimPrefix(racePath, "/api/v1/organisations/")).Scan(&count); err != nil || count != 1 {
			t.Fatalf("owner invariant after concurrent requests: %d %v", count, err)
		}
	}
}
