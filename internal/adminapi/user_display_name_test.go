package adminapi

import (
	"net/http"
	"strings"
	"testing"
)

func TestAdminDisplayNameChangesOnlyDisplayMetadata(t *testing.T) {
	env := newTestEnv(t)
	admin := env.register("namespaceadmin", "admin@fixture.example", "fixture-admin-password")
	member := env.register("canonical", "member@fixture.example", "fixture-member-password")
	path := "/api/v1/admin/users/" + member.UserID + "/display-name"
	patch := func(caller testClient, name string, want int) {
		t.Helper()
		rec := env.request(http.MethodPatch, path, caller, map[string]string{"display_name": name})
		if rec.Code != want {
			t.Fatalf("PATCH display name %q: %d %s", name, rec.Code, rec.Body)
		}
	}
	patch(member, "Unauthorized", http.StatusForbidden)
	missingCSRF := admin
	missingCSRF.CSRF = ""
	patch(missingCSRF, "No CSRF", http.StatusForbidden)
	patch(admin, "bad\nname", http.StatusUnprocessableEntity)
	patch(admin, strings.Repeat("x", 81), http.StatusUnprocessableEntity)
	patch(admin, "  First Display Name  ", http.StatusNoContent)
	var display, username, email, bio string
	var published bool
	lookup := func() {
		t.Helper()
		if err := env.db.QueryRow("SELECT p.display_name, p.published, p.bio, u.username, u.email FROM personal_profiles p JOIN users u ON u.id = p.user_id WHERE p.user_id = ?", member.UserID).Scan(&display, &published, &bio, &username, &email); err != nil {
			t.Fatal(err)
		}
	}
	lookup()
	if display != "First Display Name" || published || bio != "" || username != member.Username || email != member.Email {
		t.Fatal("display-name create changed identity or unlisted-profile defaults")
	}
	if _, err := env.db.Exec("UPDATE personal_profiles SET published=TRUE, bio=? WHERE user_id=?", "Original bio", member.UserID); err != nil {
		t.Fatal(err)
	}
	patch(admin, "New Display Name", http.StatusNoContent)
	lookup()
	if display != "New Display Name" || !published || bio != "Original bio" || username != member.Username || email != member.Email {
		t.Fatal("display-name edit mutated profile content or login identity")
	}
	rec := env.request(http.MethodGet, "/api/v1/admin/users?query=canonical", admin, nil)
	if got := rec.Header().Get("Cache-Control"); got != "private, no-store" {
		t.Fatalf("private directory cache control = %q", got)
	}
	list := decodeJSONBody[userListResponse](t, rec)
	if len(list.Users) != 1 || list.Users[0].DisplayName != "New Display Name" || list.Users[0].Username != member.Username {
		t.Fatalf("directory did not return display metadata: %+v", list)
	}
	patch(admin, "", http.StatusNoContent)
	lookup()
	if display != "" || !published || bio != "Original bio" {
		t.Fatal("clearing display name changed unrelated profile fields")
	}
}
