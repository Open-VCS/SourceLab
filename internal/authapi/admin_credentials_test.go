package authapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/mfa"
	"github.com/Open-VCS/SourceLab/internal/store"
	"github.com/google/uuid"
)

func TestAdminSecurityActionsRequireFreshFactorAndRevokeTargetSessions(t *testing.T) {
	db, err := store.Open(t.Context(), "sqlite://"+filepath.Join(t.TempDir(), "admin-credentials.db")+"?mode=rwc")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := store.Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	s := newServer(db, testConfig())
	key, err := mfa.Key(strings.Repeat("7a", 32))
	if err != nil {
		t.Fatal(err)
	}
	s.totpCipher = key
	mux := newTestMux(s)
	now := time.Now()
	s.loginGuard.now = func() time.Time { now = now.Add(time.Minute); return now }
	const (
		adminEmail    = "admin@fixture.example"
		adminPass     = "private-admin-passphrase"
		memberEmail   = "member@fixture.example"
		memberPass    = "private-member-passphrase"
		memberNewPass = "private-new-member-passphrase"
	)
	require := func(w *httptest.ResponseRecorder, status int, body string) {
		t.Helper()
		if w.Code != status || (body != "" && !strings.Contains(w.Body.String(), body)) {
			t.Fatalf("got %d, want %d with %q: %s", w.Code, status, body, w.Body)
		}
		for _, secret := range []string{adminPass, memberPass, memberNewPass, "password_hash", "recovery_digests", "encrypted_secret"} {
			if strings.Contains(w.Body.String(), secret) {
				t.Fatal("admin security response leaked protected credential data")
			}
		}
	}
	signup := func(name, email, password string) (string, []*http.Cookie) {
		t.Helper()
		w := postJSON(t, mux, "/api/v1/auth/register", registerRequest{Username: name, Email: email, Password: password})
		require(w, http.StatusCreated, email)
		return accountID(t, s, email), w.Result().Cookies()
	}
	adminID, admin := signup("fixtureadmin", adminEmail, adminPass)
	targetID, member := signup("fixturemember", memberEmail, memberPass)
	_, _ = signup("conflicting@example.test", "other@fixture.example", "private-other-passphrase")
	verified := store.AccountEmailVerification{
		UserID: targetID, Generation: 3, AddressDigest: store.EmailVerificationAddressDigest(memberEmail),
		VerifiedUnix: time.Now().Unix(), RequestedUnix: time.Now().Unix() - 25,
	}
	if err := s.orm.Create(&verified).Error; err != nil {
		t.Fatal(err)
	}

	actorFactor := func(id string) []string {
		t.Helper()
		codes, hashes := mfa.RecoveryCodes()
		raw, err := json.Marshal(hashes)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.orm.Create(&store.WebTOTP{UserID: id, Active: true, EncryptedSecret: "unused-in-recovery-fixture", RecoveryDigests: string(raw)}).Error; err != nil {
			t.Fatal(err)
		}
		return codes
	}
	adminCodes, targetCodes := actorFactor(adminID), actorFactor(targetID)
	if _, err := createLoreTokenRecord(t.Context(), s.orm, targetID, "Existing native access", "admin-security-fixture-jti", "lore:read", time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	base := "/api/v1/admin/users/"
	path := base + targetID + "/credentials"
	call := func(method, path string, in any, cookies []*http.Cookie, csrf bool) *httptest.ResponseRecorder {
		t.Helper()
		raw, err := json.Marshal(in)
		if err != nil {
			t.Fatal(err)
		}
		return credentialRequest(mux, method, path, string(raw), testPublicURL, cookies, csrf)
	}
	require(call("GET", path, nil, nil, false), 401, "")
	require(call("GET", path, nil, member, false), 403, "")
	require(call("GET", base+adminID+"/credentials", nil, admin, false), 200, `"target_is_actor":true`)
	require(call("GET", path, nil, admin, false), 200, `"actor_requires_factor":true`)
	require(call("GET", path, nil, admin, false), 200, `"target_has_web_factor":true`)
	var in = adminCredentialChange{CurrentPassword: "incorrect", Code: adminCodes[0], NewPassword: ptrTestValue(memberNewPass)}
	change := func(want int, msg string) { t.Helper(); require(call("PATCH", path, in, admin, true), want, msg) }
	require(call("PATCH", path, in, admin, false), 403, "")
	change(401, "invalid credentials")
	in.CurrentPassword, in.Code = adminPass, ""
	change(401, "mfa_required")
	in.Code = "wrong"
	change(401, "mfa_invalid")
	in.Code = adminCodes[0]
	change(204, "")
	require(call("GET", "/api/v1/auth/me", nil, member, false), 401, "")
	tokens, err := listLoreTokenRecords(t.Context(), s.orm, targetID)
	if err != nil || len(tokens) != 0 {
		t.Fatal("native token was not revoked")
	}
	login := func(email, password, code string) *httptest.ResponseRecorder {
		t.Helper()
		return call("POST", "/api/v1/auth/login", loginRequest{Email: email, Password: password, MFACode: code}, nil, false)
	}
	require(login(memberEmail, memberPass, targetCodes[0]), 401, "invalid credentials")
	afterReset := login(memberEmail, memberNewPass, targetCodes[0])
	require(afterReset, 200, memberEmail)
	if row, err := readVerificationState(s.orm, targetID); err != nil || row != verified {
		t.Fatal("a password reset changed mailbox verification")
	}

	in = adminCredentialChange{CurrentPassword: adminPass, Code: adminCodes[0], Email: ptrTestValue("new@fixture.example")}
	change(401, "mfa_invalid") // a consumed one-shot recovery code cannot authorize another action
	in.Code, in.Email = adminCodes[1], ptrTestValue("CONFLICTING@example.test")
	change(409, "unavailable") // conflicts against other usernames as well as email addresses
	in.Email = ptrTestValue("  NEW@fixture.EXAMPLE  ")
	change(204, "")
	if row, err := readVerificationState(s.orm, targetID); err != nil || row.Generation != verified.Generation+1 ||
		row.AddressDigest != "" || row.CodeDigest != "" || row.VerifiedUnix != 0 || row.RequestedUnix != verified.RequestedUnix {
		t.Fatal("an administrator email change did not revoke mailbox verification")
	}

	require(call("GET", "/api/v1/auth/me", nil, afterReset.Result().Cookies(), false), 401, "")
	require(login(memberEmail, memberNewPass, targetCodes[1]), 401, "invalid credentials")
	afterEmail := login("new@fixture.example", memberNewPass, targetCodes[1])
	require(afterEmail, 200, "new@fixture.example")
	in = adminCredentialChange{CurrentPassword: adminPass, Code: adminCodes[2], DisableTOTP: true}
	change(204, "")
	require(call("GET", "/api/v1/auth/me", nil, afterEmail.Result().Cookies(), false), 401, "")
	require(login("new@fixture.example", memberNewPass, ""), 200, "new@fixture.example")
	require(call("GET", path, nil, admin, false), 200, `"target_has_web_factor":false`)
	if err := s.orm.Create(&store.WebOIDCIdentity{ID: uuid.NewString(), UserID: targetID, Realm: "fixture-realm", Subject: "fixture-subject"}).Error; err != nil {
		t.Fatal(err)
	}
	in = adminCredentialChange{CurrentPassword: adminPass, Code: adminCodes[3], Email: ptrTestValue("blocked@fixture.example")}
	change(409, "external provider")
	require(call("GET", "/api/v1/auth/me", nil, admin, false), 200, adminEmail)
}

func ptrTestValue(value string) *string { return &value }
