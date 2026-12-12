package adminapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/Open-VCS/VersionLab/internal/mfa"
)

func TestUserDeleteReauthenticatesAndConsumesOnlySuccessfulProof(t *testing.T) {
	env := newTestEnv(t)
	admin := env.register("reauthowner", "admin@fixture.example", "fixture-admin-password")
	first := env.register("first-delete-target", "first@fixture.example", "fixture-target-password")
	second := env.register("second-delete-target", "second@fixture.example", "fixture-target-password")
	codes, hashes := mfa.RecoveryCodes()
	digests, err := json.Marshal(hashes)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := env.db.Exec("INSERT INTO web_totp (user_id, active, encrypted_secret, setup_session_id, setup_expires_at, last_step, recovery_digests) VALUES (?,TRUE,'unused-recovery-fixture','',0,0,?)", admin.UserID, string(digests)); err != nil {
		t.Fatal(err)
	}
	path := func(account testClient) string { return "/api/v1/admin/users/" + account.UserID }
	check := func(target, actor testClient, body any, status int, reason string) {
		t.Helper()
		rec := env.request(http.MethodDelete, path(target), actor, body)
		if rec.Code != status || reason != "" && !strings.Contains(rec.Body.String(), reason) {
			t.Fatalf("delete got %d, want %d with %q: %s", rec.Code, status, reason, rec.Body)
		}
	}
	proof := func(name, pass, code string) map[string]string {
		return map[string]string{"confirmation": name, "current_password": pass, "code": code}
	}
	check(first, admin, nil, http.StatusBadRequest, "")
	check(first, first, proof(first.Username, "fixture-target-password", ""), http.StatusForbidden, "")
	check(admin, admin, proof(admin.Username, "fixture-admin-password", codes[0]), http.StatusConflict, "own account")
	check(first, admin, proof(first.Username, "incorrect", codes[0]), http.StatusUnauthorized, "")
	check(first, admin, proof(first.Username, "fixture-admin-password", ""), http.StatusUnauthorized, "mfa_required")
	check(first, admin, proof("wrong confirmation", "fixture-admin-password", codes[0]), http.StatusUnprocessableEntity, "exact username")
	// The denied mutation must not spend the recovery code or delete anyone.
	if n := env.count("SELECT COUNT(*) FROM users WHERE id=?", first.UserID); n != 1 {
		t.Fatal("incorrect typed name changed the account")
	}
	check(first, admin, proof(first.Username, "fixture-admin-password", codes[0]), http.StatusNoContent, "")
	check(second, admin, proof(second.Username, "fixture-admin-password", codes[0]), http.StatusUnauthorized, "mfa_invalid")
	if n := env.count("SELECT COUNT(*) FROM users WHERE id=?", second.UserID); n != 1 {
		t.Fatal("replayed administrator proof removed another account")
	}
	if n := env.count("SELECT COUNT(*) FROM sessions WHERE user_id=?", first.UserID); n != 0 {
		t.Fatal("deleted user retained browser sessions")
	}
}
