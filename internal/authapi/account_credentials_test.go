package authapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Open-VCS/VersionLab/internal/mfa"
	"github.com/Open-VCS/VersionLab/internal/store"
)

func credentialRequest(mux http.Handler, method, path, raw, origin string, cookies []*http.Cookie, includeCSRF bool) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(raw))
	r.Header.Set("Origin", origin)
	for _, cookie := range cookies {
		r.AddCookie(cookie)
		if includeCSRF && cookie.Name == csrfCookieName {
			r.Header.Set("X-CSRF-Token", cookie.Value)
		}
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	return w
}

func TestAccountCredentialChangesAreAtomicAndKeepOnlyReplacementSession(t *testing.T) {
	s := newTestServer(t)
	key, err := mfa.Key(strings.Repeat("7b", 32))
	if err != nil {
		t.Fatal(err)
	}
	s.totpCipher = key
	mux := newTestMux(s)
	now := time.Now()
	s.loginGuard.now = func() time.Time { now = now.Add(time.Minute); return now }
	const (
		path     = "/api/v1/auth/credentials"
		me       = "/api/v1/auth/me"
		oldEmail = "before@example.test"
		oldPass  = "test-private-original-password"
		newPass  = "test-private-replacement-password"
	)
	require := func(w *httptest.ResponseRecorder, status int, body string) {
		t.Helper()
		if w.Code != status || (body != "" && !strings.Contains(w.Body.String(), body)) {
			t.Fatalf("got %d, want %d with %q: %s", w.Code, status, body, w.Body)
		}
	}
	hit := func(method, path string, v any, cookies []*http.Cookie) *httptest.ResponseRecorder {
		t.Helper()
		raw, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return credentialRequest(mux, method, path, string(raw), testPublicURL, cookies, true)
	}
	makeCookies := func() []*http.Cookie {
		t.Helper()
		session, csrf, err := s.startSession(t.Context(), accountID(t, s, oldEmail))
		if err != nil {
			t.Fatal(err)
		}
		w := httptest.NewRecorder()
		setAuthCookies(w, s.cfg, session.token, csrf, session.expiresAt)
		return w.Result().Cookies()
	}
	signup := postJSON(t, mux, "/api/v1/auth/register", registerRequest{Username: "Alice", Email: oldEmail, Password: oldPass})
	require(signup, 201, oldEmail)
	first := signup.Result().Cookies()
	second := makeCookies()
	userID := accountID(t, s, oldEmail)
	if _, err := s.db.Exec("INSERT INTO users (id,username,email,password_hash,created_at) VALUES ('legacy','legacy','USED@EXAMPLE.TEST','',?)", formatDBTime(time.Now())); err != nil {
		t.Fatal(err)
	}

	require(hit("GET", path, nil, nil), 401, "")
	require(hit("GET", path, nil, first), 200, `"has_local_password":true`)
	withoutCSRF := credentialRequest(mux, "PATCH", path, `{}`, testPublicURL, first, false)
	require(withoutCSRF, 403, "CSRF")
	alienOrigin := credentialRequest(mux, "PATCH", path, `{}`, "https://unrelated.example", first, true)
	require(alienOrigin, 403, "")
	read := func() userRecord {
		t.Helper()
		account, err := s.findUserByID(t.Context(), userID)
		if err != nil {
			t.Fatal(err)
		}
		return account
	}
	before := read()
	codes, hashes := mfa.RecoveryCodes()
	encoded, err := json.Marshal(hashes)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.orm.Create(&store.WebTOTP{UserID: userID, Active: true, EncryptedSecret: "unused-in-recovery-fixture", RecoveryDigests: string(encoded)}).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := createLoreTokenRecord(t.Context(), s.orm, userID, "Existing native automation", "personal-test-jti", "lore:read", time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	require(hit("GET", path, nil, first), 200, `"requires_factor":true`)
	change := func(cookies []*http.Cookie, password, proof string, email, replacement *string) *httptest.ResponseRecorder {
		t.Helper()
		return hit("PATCH", path, accountCredentialChange{CurrentPassword: password, Factor: proof, Email: email, Password: replacement}, cookies)
	}
	desired := "  NEW.ALIAS@Example.TEST  "
	inUse := "used@example.test"
	untrusted := "Display Name <new.alias@example.test>"
	replacement := newPass
	require(change(first, oldPass, codes[0], &untrusted, nil), 422, "")
	require(change(first, "wrong", codes[0], &desired, nil), 401, "")
	require(change(first, oldPass, "", &desired, nil), 401, "mfa_required")
	require(change(first, oldPass, "invalid-code", &desired, nil), 401, "mfa_invalid")
	require(change(first, oldPass, codes[0], &inUse, nil), 409, "unavailable")
	if _, err := s.db.Exec(`CREATE TRIGGER reject_credential_session BEFORE INSERT ON sessions
		BEGIN SELECT RAISE(ABORT, 'deliberate transaction test'); END`); err != nil {
		t.Fatal(err)
	}
	failed := change(first, oldPass, codes[0], &desired, nil)
	require(failed, 500, "")
	if strings.Contains(failed.Body.String(), "deliberate") {
		t.Fatal("credential failure leaked a store diagnostic")
	}
	if _, err := s.db.Exec("DROP TRIGGER reject_credential_session"); err != nil {
		t.Fatal(err)
	}
	if after := read(); after.email != before.email || after.passwordHash != before.passwordHash {
		t.Fatal("failed transaction changed credentials")
	}
	require(hit("GET", me, nil, first), 200, oldEmail)
	require(hit("GET", me, nil, second), 200, oldEmail)
	emailChanged := change(first, oldPass, codes[0], &desired, nil)
	require(emailChanged, 200, "new.alias@example.test")
	newCookies := emailChanged.Result().Cookies()
	if len(newCookies) != 2 || newCookies[0].Value == first[0].Value || len(emailChanged.Header().Values("Set-Cookie")) != 2 {
		t.Fatal("current session was not rotated")
	}
	require(hit("GET", me, nil, first), 401, "")
	require(hit("GET", me, nil, second), 401, "")
	require(hit("GET", me, nil, newCookies), 200, "new.alias@example.test")
	require(change(newCookies, oldPass, codes[0], nil, &replacement), 401, "mfa_invalid")

	changed := change(newCookies, oldPass, codes[1], nil, &replacement)
	require(changed, 200, "new.alias@example.test")
	require(hit("GET", me, nil, newCookies), 401, "")
	require(hit("GET", me, nil, changed.Result().Cookies()), 200, "new.alias@example.test")
	require(hit("POST", "/api/v1/auth/login", loginRequest{Email: oldEmail, Password: newPass, MFACode: codes[2]}, nil), 401, "invalid credentials")
	require(hit("POST", "/api/v1/auth/login", loginRequest{Email: "new.alias@example.test", Password: oldPass, MFACode: codes[2]}, nil), 401, "invalid credentials")
	require(hit("POST", "/api/v1/auth/login", loginRequest{Email: "new.alias@example.test", Password: newPass, MFACode: codes[2]}, nil), 200, "new.alias@example.test")
	tokens, err := listLoreTokenRecords(t.Context(), s.orm, userID)
	if err != nil || len(tokens) != 1 || tokens[0].revokedAt != nil {
		t.Fatal("account credentials changed independent native automation")
	}
}

func accountID(t *testing.T, s *server, email string) string {
	t.Helper()
	account, err := s.findUserByLogin(t.Context(), email)
	if err != nil {
		t.Fatal(err)
	}
	return account.id
}

func TestAccountCredentialsNeverCreatesAPasswordForAnExternalOnlyAccount(t *testing.T) {
	s := newTestServer(t)
	mux := newTestMux(s)
	account, err := s.createUser(t.Context(), "sso", "sso@example.test", "")
	if err != nil {
		t.Fatal(err)
	}
	session, csrf, err := s.startSession(t.Context(), account.id)
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	setAuthCookies(w, s.cfg, session.token, csrf, session.expiresAt)
	cookies := w.Result().Cookies()
	const path = "/api/v1/auth/credentials"
	status := credentialRequest(mux, "GET", path, "", testPublicURL, cookies, true)
	if status.Code != 200 || !strings.Contains(status.Body.String(), `"has_local_password":false`) {
		t.Fatalf("external-only capability: %d %s", status.Code, status.Body)
	}
	for _, raw := range []string{
		`{"current_password":"any","new_password":"new-local-password"}`,
		`{"current_password":"any","email":"other@example.test"}`,
	} {
		w := credentialRequest(mux, "PATCH", path, raw, testPublicURL, cookies, true)
		if w.Code != 409 || len(w.Result().Cookies()) != 0 {
			t.Fatalf("external-only credential change: %d %s", w.Code, w.Body)
		}
	}
	if current, err := s.findUserByID(t.Context(), account.id); err != nil || current != account {
		t.Fatal("external-only account was changed")
	}
}
