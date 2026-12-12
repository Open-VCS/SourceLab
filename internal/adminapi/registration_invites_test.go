package adminapi

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Open-VCS/VersionLab/internal/authapi"
	"github.com/Open-VCS/VersionLab/internal/instance"
	"github.com/Open-VCS/VersionLab/internal/instanceconfig"
	"github.com/Open-VCS/VersionLab/internal/store"
)

func TestRegistrationInvitationIsPrivateEmailBoundAndSingleUse(t *testing.T) {
	e := newTestEnv(t)
	admin := e.register("admin", "admin@example.test", "password-long-enough")
	member := e.register("member", "member@example.test", "password-long-enough")
	if !admin.IsAdmin || member.IsAdmin {
		t.Fatal("bootstrap changed")
	}
	manager, err := instanceconfig.Open(filepath.Join(t.TempDir(), "versionlab.toml"), instanceconfig.Options{Getenv: func(string) (string, bool) { return "", false }})
	if err != nil {
		t.Fatal(err)
	}
	e.mux = http.NewServeMux()
	proof := authapi.Register(e.mux, e.db, manager)
	Register(e.mux, e.db, func(r *http.Request) (string, error) { return authapi.UserID(r, e.db, manager) }, Options{Configuration: manager, ReauthenticateAdmin: proof})
	const path = "/api/v1/admin/registration-invitations"
	const signup = "/api/v1/auth/register"
	check := func(method, url string, actor testClient, body any, status int) string {
		t.Helper()
		got := e.request(method, url, actor, body)
		if got.Code != status {
			t.Fatalf("%s %s got %d want %d: %s", method, url, got.Code, status, got.Body)
		}
		return got.Body.String()
	}
	type issuedInvite struct {
		registrationInviteResponse
		Code string
	}
	create := func(email string) issuedInvite {
		t.Helper()
		got := e.request("POST", path, admin, map[string]string{"email": email})
		var row issuedInvite
		if got.Code != 201 || got.Header().Get("Cache-Control") != "private, no-store" || json.Unmarshal(got.Body.Bytes(), &row) != nil || len(row.Code) != 43 {
			t.Fatalf("unsafe creation response code %d", got.Code)
		}
		return row
	}
	reg := func(username, email, code string) map[string]string {
		return map[string]string{"username": username, "email": email, "password": "password-long-enough", "invite_code": code}
	}
	configure := func(enabled string) {
		t.Helper()
		_, err := manager.Update(manager.Snapshot().Revision, map[string]json.RawMessage{instance.ConfigPublicRegistration: json.RawMessage("false"), instanceconfig.AllowInvitationRegistrationKey: json.RawMessage(enabled)})
		if err != nil {
			t.Fatal(err)
		}
	}
	check("GET", path, testClient{}, nil, 401)
	check("GET", path, member, nil, 403)
	check("POST", path, admin, map[string]string{"email": "new@example.test"}, 409)
	configure("true")
	check("POST", path, member, map[string]string{"email": "new@example.test"}, 403)
	noCSRF := admin
	noCSRF.CSRF = ""
	check("POST", path, noCSRF, map[string]string{"email": "new@example.test"}, 403)
	check("POST", path, admin, map[string]string{"email": "Display <new@example.test>"}, 422)
	check("POST", signup, testClient{}, reg("uninvited", "new@example.test", ""), 403)
	invite := create(" NEW@Example.Test ")
	if invite.ExpiresUnix-invite.CreatedUnix != int64((24*time.Hour)/time.Second) {
		t.Fatal("existing 24-hour default changed")
	}
	setLifetime := func(actor testClient, hours, want int) {
		t.Helper()
		check("PATCH", "/api/v1/admin/configuration", actor, map[string]any{
			"revision": manager.Snapshot().Revision,
			"changes":  map[string]any{instanceconfig.RegistrationInvitationLifetimeKey: hours},
		}, want)
	}
	setLifetime(member, 3, 403)
	setLifetime(admin, 0, 422)
	setLifetime(admin, 721, 422)
	setLifetime(admin, 3, 200)
	short := create("short@example.test")
	if short.ExpiresUnix-short.CreatedUnix != int64((3*time.Hour)/time.Second) {
		t.Fatal("new invitation did not use the saved lifetime")
	}
	var storedExpiry int64
	if err := e.db.QueryRow("SELECT expires_unix FROM instance_registration_invites WHERE id=?", invite.ID).Scan(&storedExpiry); err != nil || storedExpiry != invite.ExpiresUnix {
		t.Fatalf("existing invite expiry changed: %d, %v", storedExpiry, err)
	}
	if manager.TeamInvitationLifetime() != 7*24*time.Hour {
		t.Fatal("changing account invitation lifetime changed Team invitations")
	}
	var digest string
	if err := e.db.QueryRow("SELECT digest FROM instance_registration_invites WHERE id=?", invite.ID).Scan(&digest); err != nil || digest == invite.Code || digest != store.RegistrationInviteDigest(invite.Code) {
		t.Fatal("invalid at-rest token storage")
	}
	got := check("GET", path, admin, nil, 200)
	if strings.Contains(got, invite.Code) || strings.Contains(got, digest) || strings.Contains(got, "digest") || !strings.Contains(got, "new@example.test") {
		t.Fatal("invalid listing redaction")
	}
	wrong := check("POST", signup, testClient{}, reg("changed", "different@example.test", invite.Code), 403)
	unknown := check("POST", signup, testClient{}, reg("changed", "member@example.test", strings.Repeat("A", 43)), 403)
	if wrong != unknown || strings.Contains(wrong, invite.Code) {
		t.Fatal("validation leaked private data")
	}
	var wg sync.WaitGroup
	results := make(chan int, 2)
	for _, user := range []string{"first-invite", "second-invite"} {
		wg.Go(func() {
			results <- e.request("POST", signup, testClient{}, reg(user, "NEW@EXAMPLE.TEST", " "+invite.Code+" ")).Code
		})
	}
	wg.Wait()
	a, b := <-results, <-results
	if !((a == 201 && (b == 403 || b == 409)) || (b == 201 && (a == 403 || a == 409))) {
		t.Fatalf("concurrent redemption %d %d", a, b)
	}
	var count int
	if err := e.db.QueryRow("SELECT COUNT(*) FROM users WHERE email='new@example.test' AND is_admin=FALSE").Scan(&count); err != nil || count != 1 {
		t.Fatalf("wanted one ordinary account: %d %v", count, err)
	}
	check("POST", signup, testClient{}, reg("third", "new@example.test", invite.Code), 403)
	check("DELETE", path+"/"+invite.ID, admin, nil, 409)
	rollback := create("rollback@example.test")
	check("POST", signup, testClient{}, reg(admin.Email, "rollback@example.test", rollback.Code), 409)
	check("POST", signup, testClient{}, reg("retry", "rollback@example.test", rollback.Code), 201)
	revoked := create("revoked@example.test")
	check("DELETE", path+"/"+revoked.ID, member, nil, 403)
	check("DELETE", path+"/"+revoked.ID, admin, nil, 204)
	check("POST", signup, testClient{}, reg("revoked", "revoked@example.test", revoked.Code), 403)
	expired := create("expired@example.test")
	if _, err := e.db.Exec("UPDATE instance_registration_invites SET expires_unix=1 WHERE id=?", expired.ID); err != nil {
		t.Fatal(err)
	}
	check("POST", signup, testClient{}, reg("expired", "expired@example.test", expired.Code), 403)
	configure("false")
	check("POST", signup, testClient{}, reg("waiting", "expired@example.test", expired.Code), 403)
	check("POST", path, admin, map[string]string{"email": "new@example.test"}, 409)
	check("POST", "/api/v1/auth/login", admin, map[string]string{"email": admin.Email, "password": "password-long-enough"}, 200)
}
