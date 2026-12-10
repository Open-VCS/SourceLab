package adminapi

import (
	"net/http"
	"strings"
	"testing"
)

func TestAdminUsersDirectorySearchPagingAndRedaction(t *testing.T) {
	env := newTestEnv(t)
	admin := env.register("directoryadmin", "admin@fixture.example", "fixture-admin-password")
	member := env.register("directorymember", "member@fixture.example", "fixture-member-password")
	env.register("unrelated", "elsewhere@example.test", "fixture-unrelated-password")
	const api = "/api/v1/admin/users"
	if got := env.request(http.MethodGet, api, member, nil); got.Code != http.StatusForbidden {
		t.Fatalf("member directory access: %d", got.Code)
	}
	for _, page := range []struct {
		query, wantID string
		page          int
	}{
		{"?query=MEMBER%40FIXTURE.EXAMPLE&per_page=1", member.UserID, 1},
		{"?query=DIRECTORY&per_page=1&page=2", member.UserID, 2},
		{"?query=DIRECTORY&per_page=1", admin.UserID, 1},
	} {
		rec := env.request(http.MethodGet, api+page.query, admin, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("users directory: %d %s", rec.Code, rec.Body)
		}
		raw := rec.Body.String()
		for _, secret := range []string{"password_hash", "$argon2", "fixture-member-password", member.Session, member.CSRF} {
			if strings.Contains(raw, secret) {
				t.Fatal("users directory included a credential")
			}
		}
		result := decodeJSONBody[userListResponse](t, rec)
		if len(result.Users) != 1 || result.Users[0].ID != page.wantID || result.PerPage != 1 || result.Page != page.page {
			t.Fatalf("unexpected page: %+v", result)
		}
	}
}
