package adminapi

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/authapi"
	"github.com/Open-VCS/SourceLab/internal/instance"
	"github.com/Open-VCS/SourceLab/internal/store"
	"github.com/Open-VCS/SourceLab/internal/websession"
)

const testOrigin = "http://localhost:8080"

const (
	sessionCookie = "sourcelab_session"
	csrfCookie    = "sourcelab_csrf"
)

type testEnv struct {
	t   *testing.T
	db  *sql.DB
	mux *http.ServeMux
}

type testClient struct {
	UserID   string
	Username string
	Email    string
	IsAdmin  bool
	Session  string
	CSRF     string
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	t.Setenv("SOURCELAB_PUBLIC_URL", testOrigin)
	ctx := context.Background()
	db, err := store.Open(ctx, "sqlite://"+filepath.Join(t.TempDir(), "admin.db")+"?mode=rwc")
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := store.Migrate(ctx, db); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	mux := http.NewServeMux()
	proof := authapi.Register(mux, db)
	Register(mux, db, func(r *http.Request) (string, error) {
		return authapi.UserID(r, db)
	}, Options{
		ReauthenticateAdmin: proof,
		Version:             "test-version",
		LoreStatus: func(context.Context) LoreStatus {
			return LoreStatus{Status: "available", Version: "0.15.0", Message: "test"}
		},
	})
	return &testEnv{t: t, db: db, mux: mux}
}

func (e *testEnv) request(method, path string, client testClient, body any) *httptest.ResponseRecorder {
	e.t.Helper()
	var reader *bytes.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			e.t.Fatalf("marshal body: %v", err)
		}
		reader = bytes.NewReader(encoded)
	} else {
		reader = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, path, reader)
	req.Header.Set("Origin", testOrigin)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if client.Session != "" {
		req.AddCookie(&http.Cookie{Name: sessionCookie, Value: client.Session})
	}
	if client.CSRF != "" {
		req.Header.Set("X-CSRF-Token", client.CSRF)
	}
	rec := httptest.NewRecorder()
	e.mux.ServeHTTP(rec, req)
	return rec
}

type userPayload struct {
	User struct {
		ID       string `json:"id"`
		Username string `json:"username"`
		Email    string `json:"email"`
		IsAdmin  bool   `json:"is_admin"`
	} `json:"user"`
}

func decodeUserPayload(t *testing.T, rec *httptest.ResponseRecorder) userPayload {
	t.Helper()
	var payload userPayload
	if err := json.NewDecoder(rec.Body).Decode(&payload); err != nil {
		t.Fatalf("decode user payload: %v", err)
	}
	return payload
}

func cookieFrom(rec *httptest.ResponseRecorder, name string) string {
	for _, cookie := range rec.Result().Cookies() {
		if cookie.Name == name {
			return cookie.Value
		}
	}
	return ""
}

func (e *testEnv) register(username, email, password string) testClient {
	e.t.Helper()
	rec := e.request(http.MethodPost, "/api/v1/auth/register", testClient{}, map[string]string{
		"username": username,
		"email":    email,
		"password": password,
	})
	if rec.Code != http.StatusCreated {
		e.t.Fatalf("register %s status = %d: %s", username, rec.Code, rec.Body.String())
	}
	payload := decodeUserPayload(e.t, rec)
	return testClient{
		UserID:   payload.User.ID,
		Username: payload.User.Username,
		Email:    payload.User.Email,
		IsAdmin:  payload.User.IsAdmin,
		Session:  cookieFrom(rec, sessionCookie),
		CSRF:     cookieFrom(rec, csrfCookie),
	}
}

func (e *testEnv) login(email, password string) (*httptest.ResponseRecorder, testClient) {
	e.t.Helper()
	rec := e.request(http.MethodPost, "/api/v1/auth/login", testClient{}, map[string]string{
		"email":    email,
		"password": password,
	})
	payload := userPayload{}
	if rec.Code == http.StatusOK {
		payload = decodeUserPayload(e.t, rec)
	}
	return rec, testClient{
		UserID:   payload.User.ID,
		Username: payload.User.Username,
		Email:    payload.User.Email,
		IsAdmin:  payload.User.IsAdmin,
		Session:  cookieFrom(rec, sessionCookie),
		CSRF:     cookieFrom(rec, csrfCookie),
	}
}

type adminUserJSON struct {
	ID                   string `json:"id"`
	Username             string `json:"username"`
	Email                string `json:"email"`
	IsAdmin              bool   `json:"is_admin"`
	Suspended            bool   `json:"suspended"`
	OwnedRepositoryCount int64  `json:"owned_repository_count"`
}

type userListJSON struct {
	Users []adminUserJSON `json:"users"`
	Total int64           `json:"total"`
}

func decodeJSONBody[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var body T
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	return body
}

func assertError(t *testing.T, rec *httptest.ResponseRecorder, status int, contains string) {
	t.Helper()
	if rec.Code != status {
		t.Fatalf("status = %d, want %d: %s", rec.Code, status, rec.Body.String())
	}
	if contains != "" && !strings.Contains(rec.Body.String(), contains) {
		t.Fatalf("body = %s, want it to contain %q", rec.Body.String(), contains)
	}
}

func (e *testEnv) count(query string, args ...any) int {
	e.t.Helper()
	var n int
	if err := e.db.QueryRow(query, args...).Scan(&n); err != nil {
		e.t.Fatalf("count query: %v", err)
	}
	return n
}

func TestFirstUserIsAdminAndAdminChecksAreEnforced(t *testing.T) {
	env := newTestEnv(t)

	alice := env.register("alice", "alice@example.com", "password-alice")
	if !alice.IsAdmin {
		t.Fatal("first registered user is not an administrator")
	}
	bob := env.register("bob", "bob@example.com", "password-bob")
	if bob.IsAdmin {
		t.Fatal("second registered user unexpectedly became an administrator")
	}

	// /auth/me exposes the administrator flag consumed by the UI.
	me := env.request(http.MethodGet, "/api/v1/auth/me", alice, nil)
	if me.Code != http.StatusOK {
		t.Fatalf("me status = %d: %s", me.Code, me.Body.String())
	}
	if !decodeUserPayload(t, me).User.IsAdmin {
		t.Fatal("me response is missing is_admin=true")
	}

	if rec := env.request(http.MethodGet, "/api/v1/admin/settings", alice, nil); rec.Code != http.StatusOK {
		t.Fatalf("admin settings as admin = %d: %s", rec.Code, rec.Body.String())
	}
	if rec := env.request(http.MethodGet, "/api/v1/admin/settings", bob, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("admin settings as regular user = %d, want 403", rec.Code)
	}
	if rec := env.request(http.MethodGet, "/api/v1/admin/users", bob, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("admin users as regular user = %d, want 403", rec.Code)
	}
	if rec := env.request(http.MethodGet, "/api/v1/admin/stats", testClient{}, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("admin stats without a session = %d, want 401", rec.Code)
	}
	if rec := env.request(http.MethodPost, "/api/v1/admin/users", bob, map[string]string{
		"username": "mallory", "email": "mallory@example.com", "password": "password",
	}); rec.Code != http.StatusForbidden {
		t.Fatalf("admin create user as regular user = %d, want 403", rec.Code)
	}

	// Unsafe admin methods still require CSRF, like every other API.
	noCSRF := alice
	noCSRF.CSRF = ""
	if rec := env.request(http.MethodPatch, "/api/v1/admin/settings", noCSRF, map[string]any{
		"instance_name": "Hijacked",
	}); rec.Code != http.StatusForbidden {
		t.Fatalf("admin settings without CSRF = %d, want 403", rec.Code)
	}
}

func TestSettingsControlRegistrationAndDoNotBreakSignIn(t *testing.T) {
	env := newTestEnv(t)
	alice := env.register("alice", "alice@example.com", "password-alice")
	env.register("bob", "bob@example.com", "password-bob")

	rec := env.request(http.MethodPatch, "/api/v1/admin/settings", alice, map[string]any{
		"instance_name":                 "Acme SourceLab",
		"allow_public_registration":     false,
		"require_authentication":        true,
		"default_repository_visibility": "public",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("patch settings = %d: %s", rec.Code, rec.Body.String())
	}
	settings := decodeJSONBody[settingsResponse](t, rec)
	if settings.InstanceName != "Acme SourceLab" ||
		settings.AllowPublicRegistration ||
		!settings.RequireAuthentication ||
		settings.DefaultRepositoryVisibility != "public" {
		t.Fatalf("unexpected settings response: %+v", settings)
	}

	// The change is persisted and read fresh on the next request.
	stored, err := instance.LoadSettingsFromDB(context.Background(), env.db)
	if err != nil {
		t.Fatalf("load stored settings: %v", err)
	}
	if stored.InstanceName != "Acme SourceLab" || stored.AllowPublicRegistration {
		t.Fatalf("stored settings = %+v", stored)
	}
	if got := decodeJSONBody[settingsResponse](t, env.request(http.MethodGet, "/api/v1/admin/settings", alice, nil)); got != settings {
		t.Fatalf("settings read back = %+v, want %+v", got, settings)
	}

	// Public registration is refused while the setting is off.
	if rec := env.request(http.MethodPost, "/api/v1/auth/register", testClient{}, map[string]string{
		"username": "carol", "email": "carol@example.com", "password": "password-carol",
	}); rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "registration is disabled") {
		t.Fatalf("disabled registration = %d: %s", rec.Code, rec.Body.String())
	}

	// Existing accounts still sign in.
	if login, _ := env.login("bob@example.com", "password-bob"); login.Code != http.StatusOK {
		t.Fatalf("existing user login while registration is disabled = %d: %s", login.Code, login.Body.String())
	}

	// The admin create-user path replaces public registration.
	create := env.request(http.MethodPost, "/api/v1/admin/users", alice, map[string]any{
		"username": "carol",
		"email":    "carol@example.com",
		"password": "password-carol",
		"is_admin": false,
	})
	if create.Code != http.StatusCreated {
		t.Fatalf("admin create user = %d: %s", create.Code, create.Body.String())
	}
	carol := decodeJSONBody[adminUserJSON](t, create)
	if carol.Username != "carol" || carol.IsAdmin {
		t.Fatalf("created user = %+v", carol)
	}
	if login, _ := env.login("carol@example.com", "password-carol"); login.Code != http.StatusOK {
		t.Fatalf("created user login = %d: %s", login.Code, login.Body.String())
	}

	// Duplicate accounts are conflicts.
	if rec := env.request(http.MethodPost, "/api/v1/admin/users", alice, map[string]any{
		"username": "carol2", "email": "carol@example.com", "password": "password",
	}); rec.Code != http.StatusConflict {
		t.Fatalf("duplicate admin create user = %d, want 409", rec.Code)
	}
	if rec := env.request(http.MethodPost, "/api/v1/admin/users", alice, map[string]any{
		"username": "nopass", "email": "nopass@example.com", "password": "",
	}); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("empty password admin create user = %d, want 422", rec.Code)
	}

	// Invalid settings values are rejected.
	if rec := env.request(http.MethodPatch, "/api/v1/admin/settings", alice, map[string]any{
		"default_repository_visibility": "internal",
	}); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("invalid visibility = %d, want 422", rec.Code)
	}
	if rec := env.request(http.MethodPatch, "/api/v1/admin/settings", alice, map[string]any{
		"instance_name": "   ",
	}); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("empty instance name = %d, want 422", rec.Code)
	}

	// Turning registration back on restores the public path.
	if rec := env.request(http.MethodPatch, "/api/v1/admin/settings", alice, map[string]any{
		"allow_public_registration": true,
	}); rec.Code != http.StatusOK {
		t.Fatalf("re-enable registration = %d: %s", rec.Code, rec.Body.String())
	}
	if dave := env.register("dave", "dave@example.com", "password-dave"); dave.IsAdmin {
		t.Fatal("later user became an administrator")
	}
}

func TestSuspensionInvalidatesSessionsAndBlocksLogin(t *testing.T) {
	env := newTestEnv(t)
	alice := env.register("alice", "alice@example.com", "password-alice")
	bob := env.register("bob", "bob@example.com", "password-bob")

	now := time.Now().UTC()
	if _, err := env.db.Exec(
		`INSERT INTO lore_tokens (id, user_id, name, jti, scopes, created_at, expires_at, revoked_at, last_used_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, NULL, NULL)`,
		"33333333-3333-3333-3333-333333333333", bob.UserID, "laptop", "44444444-4444-4444-4444-444444444444",
		"read", now.Format(time.RFC3339Nano), now.Add(24*time.Hour).Format(time.RFC3339Nano),
	); err != nil {
		t.Fatalf("insert lore token: %v", err)
	}

	rec := env.request(http.MethodPatch, "/api/v1/admin/users/"+bob.UserID, alice, map[string]any{
		"suspended": true,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("suspend user = %d: %s", rec.Code, rec.Body.String())
	}
	if !decodeJSONBody[adminUserJSON](t, rec).Suspended {
		t.Fatal("suspend response is missing suspended=true")
	}

	// The previously issued session no longer resolves.
	if rec := env.request(http.MethodGet, "/api/v1/auth/me", bob, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("suspended user's old session = %d, want 401", rec.Code)
	}
	if got := env.count(`SELECT COUNT(*) FROM sessions WHERE user_id = ?`, bob.UserID); got != 0 {
		t.Fatalf("sessions after suspension = %d, want 0", got)
	}

	// Even a session inserted out-of-band (for example by another process
	// between suspension and cleanup) is ignored by /me.
	insertSession(t, env.db, bob.UserID, "CCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCA")
	stale := testClient{Session: "CCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCA"}
	if rec := env.request(http.MethodGet, "/api/v1/auth/me", stale, nil); rec.Code != http.StatusForbidden ||
		!strings.Contains(rec.Body.String(), "suspended") {
		t.Fatalf("stale session for suspended user = %d: %s", rec.Code, rec.Body.String())
	}
	if got := env.count(`SELECT COUNT(*) FROM sessions WHERE user_id = ?`, bob.UserID); got != 0 {
		t.Fatalf("sessions after refused me = %d, want 0", got)
	}

	// Login is refused and the managed Lore token was revoked.
	if rec, _ := env.login("bob@example.com", "password-bob"); rec.Code != http.StatusForbidden ||
		!strings.Contains(rec.Body.String(), "suspended") {
		t.Fatalf("suspended login = %d: %s", rec.Code, rec.Body.String())
	}
	var revoked sql.NullString
	if err := env.db.QueryRow(`SELECT revoked_at FROM lore_tokens WHERE user_id = ?`, bob.UserID).Scan(&revoked); err != nil {
		t.Fatalf("read lore token: %v", err)
	}
	if !revoked.Valid {
		t.Fatal("lore token was not revoked on suspension")
	}

	// Admin endpoints also refuse a suspended administrator.
	if rec := env.request(http.MethodPatch, "/api/v1/admin/users/"+bob.UserID, alice, map[string]any{
		"is_admin": true,
	}); rec.Code != http.StatusOK {
		t.Fatalf("promote suspended user = %d: %s", rec.Code, rec.Body.String())
	}
	insertSession(t, env.db, bob.UserID, "DDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDA")
	suspendedAdmin := testClient{Session: "DDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDA"}
	if rec := env.request(http.MethodGet, "/api/v1/admin/settings", suspendedAdmin, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("suspended admin session = %d, want 403: %s", rec.Code, rec.Body.String())
	}

	// Unsuspend restores sign-in.
	if rec := env.request(http.MethodPatch, "/api/v1/admin/users/"+bob.UserID, alice, map[string]any{
		"suspended": false,
	}); rec.Code != http.StatusOK {
		t.Fatalf("unsuspend user = %d: %s", rec.Code, rec.Body.String())
	}
	if rec, _ := env.login("bob@example.com", "password-bob"); rec.Code != http.StatusOK {
		t.Fatalf("login after unsuspend = %d: %s", rec.Code, rec.Body.String())
	}
}

func TestLastActiveAdminCannotBeRemoved(t *testing.T) {
	env := newTestEnv(t)
	alice := env.register("alice", "alice@example.com", "password-alice")
	bob := env.register("bob", "bob@example.com", "password-bob")

	if rec := env.request(http.MethodPatch, "/api/v1/admin/users/"+alice.UserID, alice, map[string]any{
		"is_admin": false,
	}); rec.Code != http.StatusConflict {
		t.Fatalf("demote last admin = %d, want 409: %s", rec.Code, rec.Body.String())
	}
	if rec := env.request(http.MethodPatch, "/api/v1/admin/users/"+alice.UserID, alice, map[string]any{
		"suspended": true,
	}); rec.Code != http.StatusConflict {
		t.Fatalf("suspend last admin = %d, want 409: %s", rec.Code, rec.Body.String())
	}
	if rec := env.request(http.MethodDelete, "/api/v1/admin/users/"+alice.UserID, alice, nil); rec.Code != http.StatusConflict {
		t.Fatalf("delete last admin = %d, want 409: %s", rec.Code, rec.Body.String())
	}

	// With a second administrator the first can step down.
	if rec := env.request(http.MethodPatch, "/api/v1/admin/users/"+bob.UserID, alice, map[string]any{
		"is_admin": true,
	}); rec.Code != http.StatusOK {
		t.Fatalf("promote bob = %d: %s", rec.Code, rec.Body.String())
	}
	if rec := env.request(http.MethodPatch, "/api/v1/admin/users/"+alice.UserID, alice, map[string]any{
		"is_admin": false,
	}); rec.Code != http.StatusOK {
		t.Fatalf("demote alice = %d: %s", rec.Code, rec.Body.String())
	}
	if rec := env.request(http.MethodGet, "/api/v1/admin/settings", alice, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("demoted alice admin access = %d, want 403", rec.Code)
	}

	// Bob is now the last active administrator.
	if rec := env.request(http.MethodPatch, "/api/v1/admin/users/"+bob.UserID, bob, map[string]any{
		"is_admin": false,
	}); rec.Code != http.StatusConflict {
		t.Fatalf("demote last remaining admin = %d, want 409", rec.Code)
	}
	if rec := env.request(http.MethodPatch, "/api/v1/admin/users/"+bob.UserID, bob, map[string]any{
		"suspended": true,
	}); rec.Code != http.StatusConflict {
		t.Fatalf("suspend last remaining admin = %d, want 409", rec.Code)
	}
	if rec := env.request(http.MethodDelete, "/api/v1/admin/users/"+bob.UserID, bob, nil); rec.Code != http.StatusConflict {
		t.Fatalf("delete last remaining admin = %d, want 409", rec.Code)
	}
}

func TestDeleteUserRefusesOwnedRepositories(t *testing.T) {
	env := newTestEnv(t)
	alice := env.register("alice", "alice@example.com", "password-alice")
	bob := env.register("bob", "bob@example.com", "password-bob")

	insertRepository(t, env.db, bob.UserID, "bob-repo")
	rec := env.request(http.MethodDelete, "/api/v1/admin/users/"+bob.UserID, alice, map[string]string{"confirmation": bob.Username, "current_password": "password-alice"})
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "owns 1 repositories") {
		t.Fatalf("delete user with repositories = %d: %s", rec.Code, rec.Body.String())
	}
	if got := env.count(`SELECT COUNT(*) FROM users WHERE id = ?`, bob.UserID); got != 1 {
		t.Fatalf("user was deleted despite owning a repository")
	}

	if _, err := env.db.Exec(`DELETE FROM repositories WHERE owner_id = ?`, bob.UserID); err != nil {
		t.Fatalf("delete repository: %v", err)
	}
	if rec := env.request(http.MethodDelete, "/api/v1/admin/users/"+bob.UserID, alice, map[string]string{"confirmation": bob.Username, "current_password": "password-alice"}); rec.Code != http.StatusNoContent {
		t.Fatalf("delete user = %d: %s", rec.Code, rec.Body.String())
	}
	if got := env.count(`SELECT COUNT(*) FROM users WHERE id = ?`, bob.UserID); got != 0 {
		t.Fatalf("user still exists after delete")
	}
	if got := env.count(`SELECT COUNT(*) FROM sessions WHERE user_id = ?`, bob.UserID); got != 0 {
		t.Fatalf("sessions still exist after delete")
	}

	if rec := env.request(http.MethodDelete, "/api/v1/admin/users/"+bob.UserID, alice, map[string]string{"confirmation": bob.Username, "current_password": "password-alice"}); rec.Code != http.StatusNotFound {
		t.Fatalf("delete missing user = %d, want 404", rec.Code)
	}
	if rec := env.request(http.MethodDelete, "/api/v1/admin/users/not-a-uuid", alice, nil); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("delete invalid user ID = %d, want 422", rec.Code)
	}
}

func TestDeleteUserProtectsTeamOwnerAndLastLegacyMember(t *testing.T) {
	env := newTestEnv(t)
	alice := env.register("alice", "alice@example.com", "password-alice")
	bob := env.register("bob", "bob@example.com", "password-bob")
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := env.db.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	org, aliceMember, bobMember := "org", "alice-member", "bob-member"
	stamp := time.Now().UTC().Format(time.RFC3339Nano)
	exec("INSERT INTO organisations(id,slug,name,created_at) VALUES(?,'test','Test',?)", org, stamp)
	exec("INSERT INTO memberships(id,organisation_id,user_id,role,created_at) VALUES(?,?,?,'owner',?),(?,?,?,'guest',?)",
		aliceMember, org, alice.UserID, stamp, bobMember, org, bob.UserID, stamp)
	exec("INSERT INTO organisation_teams(id,organisation_id,name,name_key,revision,owner_membership_id) VALUES('team',?,'Team','team','v1',?)", org, bobMember)
	exec("INSERT INTO organisation_team_members(team_id,membership_id) VALUES('team',?),('team',?)", aliceMember, bobMember)
	assertProtected := func() {
		t.Helper()
		rec := env.request(http.MethodDelete, "/api/v1/admin/users/"+bob.UserID, alice, map[string]string{"confirmation": bob.Username, "current_password": "password-alice"})
		if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "transfer team ownership") {
			t.Fatalf("deleting a protected team member: %d %s", rec.Code, rec.Body)
		}
		if got := env.count("SELECT COUNT(*) FROM users WHERE id=?", bob.UserID); got != 1 {
			t.Fatalf("protected user was deleted")
		}
	}
	assertProtected()
	exec("UPDATE organisation_teams SET owner_membership_id=? WHERE id='team'", aliceMember)
	exec("INSERT INTO organisation_teams(id,organisation_id,name,name_key,revision) VALUES('legacy',?,'Legacy','legacy','v1')", org)
	exec("INSERT INTO organisation_team_members(team_id,membership_id) VALUES('legacy',?)", bobMember)
	assertProtected()
	exec("INSERT INTO organisation_team_members(team_id,membership_id) VALUES('legacy',?)", aliceMember)
	if rec := env.request(http.MethodDelete, "/api/v1/admin/users/"+bob.UserID, alice, map[string]string{"confirmation": bob.Username, "current_password": "password-alice"}); rec.Code != http.StatusNoContent {
		t.Fatalf("delete user after transferring ownership and repairing legacy team: %d %s", rec.Code, rec.Body)
	}
	if got := env.count("SELECT COUNT(*) FROM organisation_team_members WHERE membership_id=?", aliceMember); got != 2 {
		t.Fatalf("wrong number of retained team memberships: %d", got)
	}
}

func TestAdminStats(t *testing.T) {
	env := newTestEnv(t)
	alice := env.register("alice", "alice@example.com", "password-alice")
	bob := env.register("bob", "bob@example.com", "password-bob")
	for _, client := range []struct {
		user testClient
		want int
	}{
		{testClient{}, http.StatusUnauthorized}, {bob, http.StatusForbidden},
	} {
		rec := env.request(http.MethodGet, "/api/v1/admin/stats", client.user, nil)
		if rec.Code != client.want || rec.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatalf("access = %d, cache = %q, body = %s", rec.Code, rec.Header().Get("Cache-Control"), rec.Body.String())
		}
	}

	insertRepository(t, env.db, alice.UserID, "stats-repo")
	repoID := "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"
	if _, err := env.db.Exec("UPDATE repositories SET archived=?, visibility=? WHERE id=?", true, "private", repoID); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	for i, pkg := range []struct {
		bytes   int
		removed *string
	}{{1024, nil}, {2048, nil}, {4096, &now}} {
		key := strconv.Itoa(i)
		if _, err := env.db.Exec(`INSERT INTO repository_packages
			(id, repository_id, name, version, version_key, filename, sha256, size_bytes, storage_backend, created_at, removed_at)
			VALUES (?, ?, 'secret-package', ?, ?, 'private.zip', ?, ?, 'database', ?, ?)`,
			key, repoID, key, key, strings.Repeat("a", 64), pkg.bytes, now, pkg.removed); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := env.db.Exec(
		`INSERT INTO issues (id, repository_id, author_id, title, body, state, created_at, closed_at)
		 VALUES (?, ?, ?, 'issue', 'body', 'open', ?, NULL)`,
		"55555555-5555-5555-5555-555555555555", "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa",
		alice.UserID, time.Now().UTC().Format(time.RFC3339Nano),
	); err != nil {
		t.Fatalf("insert issue: %v", err)
	}
	if _, err := env.db.Exec(
		`INSERT INTO pull_requests (id, repository_id, author_id, title, description, state, source_branch, target_branch, created_at, updated_at)
		 VALUES (?, ?, ?, 'pr', 'body', 'open', 'feature', 'main', ?, ?)`,
		"66666666-6666-6666-6666-666666666666", "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa",
		alice.UserID, time.Now().UTC().Format(time.RFC3339Nano), time.Now().UTC().Format(time.RFC3339Nano),
	); err != nil {
		t.Fatalf("insert pull request: %v", err)
	}

	rec := env.request(http.MethodGet, "/api/v1/admin/stats", alice, nil)
	if rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatalf("stats = %d: %s", rec.Code, rec.Body.String())
	}
	for _, private := range []string{"stats-repo", "private.zip", "secret-package", bob.Email, repoID} {
		if strings.Contains(rec.Body.String(), private) {
			t.Fatalf("stats exposed %s", private)
		}
	}
	stats := decodeJSONBody[statsResponse](t, rec)
	if stats.Users != 2 || stats.Admins != 1 || stats.ActiveAdmins != 1 || stats.SuspendedUsers != 0 {
		t.Fatalf("user stats = %+v", stats)
	}
	if stats.Repositories != 1 || stats.Issues != 1 || stats.PullRequests != 1 || stats.OpenIssues != 1 || stats.OpenPullRequests != 1 {
		t.Fatalf("content stats = %+v", stats)
	}
	if stats.PublicRepositories != 0 || stats.PrivateRepositories != 1 || stats.ArchivedRepositories != 1 ||
		stats.ActivePackageVersions != 2 || stats.PackagePayloadBytes != 3072 || stats.SampledAt.IsZero() {
		t.Fatalf("usage stats = %+v", stats)
	}
	if stats.Database.Backend != "sqlite" {
		t.Fatalf("database backend = %q, want sqlite", stats.Database.Backend)
	}
	if stats.Lore.Status != "available" || stats.Lore.Version != "0.15.0" {
		t.Fatalf("lore stats = %+v", stats.Lore)
	}
	if stats.Version != "test-version" {
		t.Fatalf("version = %q", stats.Version)
	}
}

func TestAdminCreateUserCanCreateAdministrator(t *testing.T) {
	env := newTestEnv(t)
	alice := env.register("alice", "alice@example.com", "password-alice")

	rec := env.request(http.MethodPost, "/api/v1/admin/users", alice, map[string]any{
		"username": "operator",
		"email":    "operator@example.com",
		"password": "password-operator",
		"is_admin": true,
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create admin = %d: %s", rec.Code, rec.Body.String())
	}
	created := decodeJSONBody[adminUserJSON](t, rec)
	if !created.IsAdmin || created.Suspended {
		t.Fatalf("created administrator = %+v", created)
	}
	if got := env.count(`SELECT COUNT(*) FROM users WHERE is_admin = ?`, true); got != 2 {
		t.Fatalf("admins = %d, want 2", got)
	}
}

func TestConcurrentRegistrationsCreateExactlyOneAdmin(t *testing.T) {
	env := newTestEnv(t)

	const registrations = 4
	var wg sync.WaitGroup
	codes := make(chan int, registrations)
	for i := 0; i < registrations; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			body, _ := json.Marshal(map[string]string{
				"username": fmt.Sprintf("user%d", i),
				"email":    fmt.Sprintf("user%d@example.com", i),
				"password": fmt.Sprintf("password-%d", i),
			})
			req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", bytes.NewReader(body))
			req.Header.Set("Origin", testOrigin)
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			env.mux.ServeHTTP(rec, req)
			codes <- rec.Code
		}(i)
	}
	wg.Wait()
	close(codes)
	for code := range codes {
		if code != http.StatusCreated {
			t.Fatalf("concurrent registration status = %d, want 201", code)
		}
	}

	if got := env.count(`SELECT COUNT(*) FROM users WHERE is_admin = ?`, true); got != 1 {
		t.Fatalf("admins = %d, want exactly 1", got)
	}
	if got := env.count(`SELECT COUNT(*) FROM app_metadata WHERE key = ?`, "instance.bootstrap_admin_user_id"); got != 1 {
		t.Fatalf("bootstrap markers = %d, want 1", got)
	}
}

func insertSession(t *testing.T, db *sql.DB, userID, token string) {
	t.Helper()
	now := time.Now().UTC()
	if _, err := db.Exec(
		`INSERT INTO sessions (id, user_id, session_token, csrf_token, created_at, expires_at, last_rotated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
		"77777777-7777-7777-7777-777777777777", userID, websession.IDDigest(token), websession.CSRFDigest(token),
		now.Format(time.RFC3339Nano), now.Add(24*time.Hour).Format(time.RFC3339Nano), now.Format(time.RFC3339Nano),
	); err != nil {
		t.Fatalf("insert session: %v", err)
	}
}

func insertRepository(t *testing.T, db *sql.DB, ownerID, slug string) {
	t.Helper()
	if _, err := db.Exec(
		`INSERT INTO repositories
		 (id, project_id, storage_id, owner_id, slug, description, visibility, archived,
		  issues_enabled, pulls_enabled, lore_repository_id, lore_remote_name, provisioning_state, created_at)
		 VALUES (?, ?, ?, ?, ?, '', 'private', FALSE, TRUE, TRUE, NULL, ?, 'ready', ?)`,
		"aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa",
		"bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb",
		"cccccccc-cccc-cccc-cccc-cccccccccccc",
		ownerID, slug, "test/"+slug, time.Now().UTC().Format(time.RFC3339Nano),
	); err != nil {
		t.Fatalf("insert repository: %v", err)
	}
}
