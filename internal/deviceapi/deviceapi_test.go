package deviceapi

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Open-VCS/VersionLab/internal/authapi"
	"github.com/Open-VCS/VersionLab/internal/loreauth"
	"github.com/Open-VCS/VersionLab/internal/store"
)

const testPublicURL = "http://localhost:8080"

type fakeService struct {
	record       loreauth.DeviceAuthorization
	found        bool
	lookupErr    error
	approveErr   error
	denyErr      error
	approvedUser string
	approvedCode string
	deniedCode   string
}

func (f *fakeService) DeviceAuthorizationByUserCode(_ context.Context, _ string) (loreauth.DeviceAuthorization, bool, error) {
	return f.record, f.found, f.lookupErr
}

func (f *fakeService) ApproveDeviceCode(_ context.Context, userCode, userID string) error {
	if f.approveErr != nil {
		return f.approveErr
	}
	f.approvedCode = userCode
	f.approvedUser = userID
	return nil
}

func (f *fakeService) DenyDeviceCode(_ context.Context, userCode string) error {
	if f.denyErr != nil {
		return f.denyErr
	}
	f.deniedCode = userCode
	return nil
}

type testEnv struct {
	mux      *http.ServeMux
	service  *fakeService
	db       *sql.DB
	session  *http.Cookie
	csrf     *http.Cookie
	userID   string
	userCode string
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	t.Setenv("VERSIONLAB_PUBLIC_URL", testPublicURL)

	ctx := context.Background()
	db, err := store.Open(ctx, "sqlite::memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := store.Migrate(ctx, db); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	service := &fakeService{
		found: true,
		record: loreauth.DeviceAuthorization{
			UserCode:  "ABCD-EFGH",
			ClientID:  "versionlab",
			Scopes:    "lore:read lore:write",
			Status:    loreauth.DeviceStatusPending,
			ExpiresAt: time.Now().UTC().Add(5 * time.Minute),
		},
	}

	mux := http.NewServeMux()
	authapi.Register(mux, db)
	Register(mux, db, service)

	rec := doJSON(t, mux, http.MethodPost, "/api/v1/auth/register", map[string]string{
		"username": "alice",
		"email":    "alice@example.com",
		"password": "strong-test-password",
	}, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("register status = %d: %s", rec.Code, rec.Body.String())
	}
	var registered authResponse
	if err := json.NewDecoder(rec.Body).Decode(&registered); err != nil {
		t.Fatalf("decode register response: %v", err)
	}

	return &testEnv{
		mux:      mux,
		service:  service,
		db:       db,
		session:  responseCookie(t, rec, "versionlab_session"),
		csrf:     responseCookie(t, rec, "versionlab_csrf"),
		userID:   registered.User.ID,
		userCode: "ABCD-EFGH",
	}
}

type authResponse struct {
	User struct {
		ID string `json:"id"`
	} `json:"user"`
}

func doJSON(t *testing.T, mux *http.ServeMux, method, path string, body any, cookies []*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	var reader *bytes.Reader
	if body == nil {
		reader = bytes.NewReader(nil)
	} else {
		encoded, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal body: %v", err)
		}
		reader = bytes.NewReader(encoded)
	}
	req := httptest.NewRequest(method, path, reader)
	req.Header.Set("Content-Type", "application/json")
	if method != http.MethodGet {
		req.Header.Set("Origin", testPublicURL)
	}
	for _, cookie := range cookies {
		req.AddCookie(cookie)
		if cookie.Name == "versionlab_csrf" {
			req.Header.Set("X-CSRF-Token", cookie.Value)
		}
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func responseCookie(t *testing.T, rec *httptest.ResponseRecorder, name string) *http.Cookie {
	t.Helper()
	for _, cookie := range rec.Result().Cookies() {
		if cookie.Name == name {
			return cookie
		}
	}
	t.Fatalf("cookie %q was not set", name)
	return nil
}

func decodeError(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var body map[string]string
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode error body: %v", err)
	}
	return body["error"]
}

func TestLookupReturnsPendingAuthorizationWithoutSecrets(t *testing.T) {
	env := newTestEnv(t)

	rec := doJSON(t, env.mux, http.MethodGet, "/api/v1/auth/device?user_code=ABCD-EFGH", nil, []*http.Cookie{env.session})
	if rec.Code != http.StatusOK {
		t.Fatalf("lookup status = %d: %s", rec.Code, rec.Body.String())
	}
	var body deviceAuthorizationResponse
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode lookup: %v", err)
	}
	if body.UserCode != "ABCD-EFGH" || body.ClientID != "versionlab" || body.Status != loreauth.DeviceStatusPending {
		t.Fatalf("unexpected authorization: %+v", body)
	}
	if len(body.Scopes) != 2 || body.Scopes[0] != "lore:read" || body.Scopes[1] != "lore:write" {
		t.Fatalf("unexpected scopes: %v", body.Scopes)
	}
	raw := rec.Body.String()
	for _, secret := range []string{"device_code_hash", "user_id", "jti"} {
		if strings.Contains(raw, secret) {
			t.Fatalf("response leaked %q: %s", secret, raw)
		}
	}
}

func TestLookupRequiresAuthentication(t *testing.T) {
	env := newTestEnv(t)

	rec := doJSON(t, env.mux, http.MethodGet, "/api/v1/auth/device?user_code=ABCD-EFGH", nil, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401: %s", rec.Code, rec.Body.String())
	}
	if message := decodeError(t, rec); message != "authentication required" {
		t.Fatalf("error = %q", message)
	}
}

func TestLookupMissingUserCode(t *testing.T) {
	env := newTestEnv(t)

	rec := doJSON(t, env.mux, http.MethodGet, "/api/v1/auth/device", nil, []*http.Cookie{env.session})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400: %s", rec.Code, rec.Body.String())
	}
}

func TestLookupUnknownCode(t *testing.T) {
	env := newTestEnv(t)
	env.service.found = false

	rec := doJSON(t, env.mux, http.MethodGet, "/api/v1/auth/device?user_code=NOPE-NOPE", nil, []*http.Cookie{env.session})
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404: %s", rec.Code, rec.Body.String())
	}
	if message := decodeError(t, rec); message != "device code not found" {
		t.Fatalf("error = %q", message)
	}
}

func TestLookupExpiredCode(t *testing.T) {
	env := newTestEnv(t)
	env.service.record.ExpiresAt = time.Now().UTC().Add(-time.Minute)

	rec := doJSON(t, env.mux, http.MethodGet, "/api/v1/auth/device?user_code=ABCD-EFGH", nil, []*http.Cookie{env.session})
	if rec.Code != http.StatusGone {
		t.Fatalf("status = %d, want 410: %s", rec.Code, rec.Body.String())
	}
	if message := decodeError(t, rec); message != "device code has expired" {
		t.Fatalf("error = %q", message)
	}
}

func TestApproveBindsCurrentUser(t *testing.T) {
	env := newTestEnv(t)

	rec := doJSON(t, env.mux, http.MethodPost, "/api/v1/auth/device/approve", map[string]string{
		"user_code": "ABCD-EFGH",
	}, []*http.Cookie{env.session, env.csrf})
	if rec.Code != http.StatusOK {
		t.Fatalf("approve status = %d: %s", rec.Code, rec.Body.String())
	}
	if env.service.approvedCode != "ABCD-EFGH" {
		t.Fatalf("approved code = %q", env.service.approvedCode)
	}
	if env.service.approvedUser != env.userID {
		t.Fatalf("approved user = %q, want %q", env.service.approvedUser, env.userID)
	}
	var body deviceDecisionResponse
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode approve: %v", err)
	}
	if body.Status != loreauth.DeviceStatusApproved {
		t.Fatalf("status = %q", body.Status)
	}
}

func TestApproveRequiresCSRF(t *testing.T) {
	env := newTestEnv(t)

	rec := doJSON(t, env.mux, http.MethodPost, "/api/v1/auth/device/approve", map[string]string{
		"user_code": "ABCD-EFGH",
	}, []*http.Cookie{env.session})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403: %s", rec.Code, rec.Body.String())
	}
	if env.service.approvedCode != "" {
		t.Fatal("service approved a code without a CSRF token")
	}
}

func TestApproveRejectsWrongCSRF(t *testing.T) {
	env := newTestEnv(t)
	wrong := &http.Cookie{Name: "versionlab_csrf", Value: "wrong-token"}

	rec := doJSON(t, env.mux, http.MethodPost, "/api/v1/auth/device/approve", map[string]string{
		"user_code": "ABCD-EFGH",
	}, []*http.Cookie{env.session, wrong})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403: %s", rec.Code, rec.Body.String())
	}
	if env.service.approvedCode != "" {
		t.Fatal("service approved a code with the wrong CSRF token")
	}
}

func TestApproveRejectsForeignOrigin(t *testing.T) {
	env := newTestEnv(t)
	body := strings.NewReader(`{"user_code":"ABCD-EFGH"}`)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/device/approve", body)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "http://evil.example")
	req.Header.Set("X-CSRF-Token", env.csrf.Value)
	req.AddCookie(env.session)
	req.AddCookie(env.csrf)
	rec := httptest.NewRecorder()
	env.mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403: %s", rec.Code, rec.Body.String())
	}
	if env.service.approvedCode != "" {
		t.Fatal("service approved a code from a foreign origin")
	}
}

func TestApproveRequiresAuthentication(t *testing.T) {
	env := newTestEnv(t)

	rec := doJSON(t, env.mux, http.MethodPost, "/api/v1/auth/device/approve", map[string]string{
		"user_code": "ABCD-EFGH",
	}, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401: %s", rec.Code, rec.Body.String())
	}
}

func TestApproveErrorMapping(t *testing.T) {
	cases := []struct {
		name   string
		err    error
		status int
	}{
		{"not found", loreauth.ErrDeviceCodeNotFound, http.StatusNotFound},
		{"expired", loreauth.ErrDeviceCodeExpired, http.StatusGone},
		{"decided", loreauth.ErrDeviceCodeDecided, http.StatusConflict},
		{"internal", errors.New("boom"), http.StatusInternalServerError},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := newTestEnv(t)
			env.service.approveErr = tc.err

			rec := doJSON(t, env.mux, http.MethodPost, "/api/v1/auth/device/approve", map[string]string{
				"user_code": "ABCD-EFGH",
			}, []*http.Cookie{env.session, env.csrf})
			if rec.Code != tc.status {
				t.Fatalf("status = %d, want %d: %s", rec.Code, tc.status, rec.Body.String())
			}
			if tc.status == http.StatusInternalServerError {
				if message := decodeError(t, rec); message != "internal error" {
					t.Fatalf("internal error leaked detail: %q", message)
				}
			}
		})
	}
}

func TestDeny(t *testing.T) {
	env := newTestEnv(t)

	rec := doJSON(t, env.mux, http.MethodPost, "/api/v1/auth/device/deny", map[string]string{
		"user_code": "ABCD-EFGH",
	}, []*http.Cookie{env.session, env.csrf})
	if rec.Code != http.StatusOK {
		t.Fatalf("deny status = %d: %s", rec.Code, rec.Body.String())
	}
	if env.service.deniedCode != "ABCD-EFGH" {
		t.Fatalf("denied code = %q", env.service.deniedCode)
	}
	var body deviceDecisionResponse
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode deny: %v", err)
	}
	if body.Status != loreauth.DeviceStatusDenied {
		t.Fatalf("status = %q", body.Status)
	}
}

func TestDenyRequiresCSRFAndAuthentication(t *testing.T) {
	env := newTestEnv(t)

	rec := doJSON(t, env.mux, http.MethodPost, "/api/v1/auth/device/deny", map[string]string{
		"user_code": "ABCD-EFGH",
	}, []*http.Cookie{env.session})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("unsigned deny status = %d, want 403", rec.Code)
	}

	rec = doJSON(t, env.mux, http.MethodPost, "/api/v1/auth/device/deny", map[string]string{
		"user_code": "ABCD-EFGH",
	}, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous deny status = %d, want 401", rec.Code)
	}
	if env.service.deniedCode != "" {
		t.Fatal("service denied a code without authentication")
	}
}

func TestDecisionRejectsMissingUserCode(t *testing.T) {
	env := newTestEnv(t)

	for _, path := range []string{"/api/v1/auth/device/approve", "/api/v1/auth/device/deny"} {
		rec := doJSON(t, env.mux, http.MethodPost, path, map[string]string{}, []*http.Cookie{env.session, env.csrf})
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("%s status = %d, want 400: %s", path, rec.Code, rec.Body.String())
		}
	}
}

func TestDecisionRejectsMalformedBody(t *testing.T) {
	env := newTestEnv(t)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/device/approve", strings.NewReader("{"))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", testPublicURL)
	req.Header.Set("X-CSRF-Token", env.csrf.Value)
	req.AddCookie(env.session)
	req.AddCookie(env.csrf)
	rec := httptest.NewRecorder()
	env.mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400: %s", rec.Code, rec.Body.String())
	}
}
