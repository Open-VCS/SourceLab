package authapi

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestLoreScopeSet(t *testing.T) {
	read, err := parseLoreScopeSet("lore:read")
	if err != nil {
		t.Fatalf("parse read: %v", err)
	}
	if got := read.String(); got != "lore:read" {
		t.Fatalf("read string = %q", got)
	}
	if !read.contains("lore:read") {
		t.Fatal("read set should contain lore:read")
	}
	if read.contains("lore:write") {
		t.Fatal("read-only set must not contain lore:write")
	}

	write, err := parseLoreScopeSet("lore:read lore:write")
	if err != nil {
		t.Fatalf("parse write: %v", err)
	}
	if got := write.String(); got != "lore:read lore:write" {
		t.Fatalf("write string = %q", got)
	}
	if !write.contains("lore:read") || !write.contains("lore:write") {
		t.Fatal("write set should imply read and write")
	}
	if write.contains("unknown") {
		t.Fatal("unknown scope should not be granted")
	}

	for _, invalid := range []string{"", "lore:write", "lore:write lore:read", "lore:read  lore:write"} {
		if _, err := parseLoreScopeSet(invalid); err == nil {
			t.Fatalf("parseLoreScopeSet(%q) should fail", invalid)
		}
	}
}

func TestMintAndVerifyManagedToken(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	token, err := mintManagedLoreToken(
		"secret", "user-1", "Alice", "jti-123", "lore:read lore:write",
		now, now.Add(time.Hour), "myhost.local",
	)
	if err != nil {
		t.Fatalf("mint: %v", err)
	}

	claims, err := VerifyManagedToken("secret", token, now)
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if claims.Subject != "user-1" || claims.JTI != "jti-123" || claims.Scope != "lore:read lore:write" {
		t.Fatalf("unexpected claims: %+v", claims)
	}
	if claims.ExpiresAt != now.Add(time.Hour).Unix() {
		t.Fatalf("exp = %d", claims.ExpiresAt)
	}

	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		t.Fatalf("token parts = %d", len(parts))
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		t.Fatalf("decode payload: %v", err)
	}
	var raw map[string]any
	if err := json.Unmarshal(payload, &raw); err != nil {
		t.Fatalf("decode claims: %v", err)
	}
	aud, ok := raw["aud"].([]any)
	if !ok || len(aud) != 2 || aud[0] != "lore" || aud[1] != "myhost.local" {
		t.Fatalf("aud = %#v", raw["aud"])
	}
	if raw["iss"] != "versionlab" || raw["username"] != "Alice" || raw["preferred_username"] != "Alice" {
		t.Fatalf("unexpected identity claims: %#v", raw)
	}

	if _, err := VerifyManagedToken("other-secret", token, now); err == nil {
		t.Fatal("wrong secret should fail")
	}
	if _, err := VerifyManagedToken("secret", "not-a-jwt", now); err == nil {
		t.Fatal("malformed token should fail")
	}
	if _, err := VerifyManagedToken("secret", token, now.Add(2*time.Hour)); err == nil {
		t.Fatal("expired token should fail")
	}
}

func TestManagedTokenWithoutHostnameHasLoreAudience(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	token, err := mintManagedLoreToken("secret", "user-1", "Alice", "jti", "lore:read", now, now.Add(time.Hour), "")
	if err != nil {
		t.Fatalf("mint: %v", err)
	}
	parts := strings.Split(token, ".")
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		t.Fatalf("decode payload: %v", err)
	}
	var raw struct {
		Audience []string `json:"aud"`
	}
	if err := json.Unmarshal(payload, &raw); err != nil {
		t.Fatalf("decode claims: %v", err)
	}
	if len(raw.Audience) != 1 || raw.Audience[0] != "lore" {
		t.Fatalf("aud = %#v", raw.Audience)
	}
}

func TestLoreTokenLifecycle(t *testing.T) {
	s := newTestServer(t)
	mux := newTestMux(s)
	userID, session, csrf := registerLoreUser(t, mux)

	// Listing requires a session but not CSRF.
	if rec := doLoreRequest(t, mux, http.MethodGet, "/api/v1/auth/lore-tokens", nil, "", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("list without session status = %d, want 401", rec.Code)
	}
	list := doLoreRequest(t, mux, http.MethodGet, "/api/v1/auth/lore-tokens", nil, session, "")
	if list.Code != http.StatusOK {
		t.Fatalf("empty list status = %d: %s", list.Code, list.Body.String())
	}
	if got := strings.TrimSpace(list.Body.String()); got != "[]" {
		t.Fatalf("empty list body = %q", got)
	}

	createBody := map[string]any{
		"name":            "my-ci-token",
		"scopes":          "lore:read lore:write",
		"expires_in_days": 90,
	}
	if rec := doLoreRequest(t, mux, http.MethodPost, "/api/v1/auth/lore-tokens", createBody, session, ""); rec.Code != http.StatusForbidden {
		t.Fatalf("create without csrf status = %d, want 403", rec.Code)
	}
	badExpiry := doLoreRequest(t, mux, http.MethodPost, "/api/v1/auth/lore-tokens", map[string]any{
		"name": "bad", "scopes": "lore:read", "expires_in_days": 7,
	}, session, csrf)
	if badExpiry.Code != http.StatusUnprocessableEntity {
		t.Fatalf("invalid expiry status = %d, want 422", badExpiry.Code)
	}

	created := doLoreRequest(t, mux, http.MethodPost, "/api/v1/auth/lore-tokens", createBody, session, csrf)
	if created.Code != http.StatusCreated {
		t.Fatalf("create status = %d: %s", created.Code, created.Body.String())
	}
	if got := created.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", got)
	}
	var response createLoreTokenResponse
	if err := json.NewDecoder(created.Body).Decode(&response); err != nil {
		t.Fatalf("decode create response: %v", err)
	}
	if response.Name != "my-ci-token" || response.Scopes != "lore:read lore:write" {
		t.Fatalf("unexpected create response: %+v", response)
	}
	if response.ID == "" || response.Token == "" || response.ExpiresAt == "" {
		t.Fatalf("missing create fields: %+v", response)
	}
	if response.RemoteURL != "lore://localhost:41337" {
		t.Fatalf("remote_url = %q", response.RemoteURL)
	}
	if response.AuthURL != testPublicURL {
		t.Fatalf("auth_url = %q, want %q", response.AuthURL, testPublicURL)
	}
	payloadParts := strings.Split(response.Token, ".")
	if len(payloadParts) != 3 {
		t.Fatalf("token parts = %d", len(payloadParts))
	}
	payload, err := base64.RawURLEncoding.DecodeString(payloadParts[1])
	if err != nil {
		t.Fatalf("decode token payload: %v", err)
	}
	var claims map[string]any
	if err := json.Unmarshal(payload, &claims); err != nil {
		t.Fatalf("decode token claims: %v", err)
	}
	if claims["sub"] != userID || claims["scope"] != "lore:read lore:write" || claims["username"] != "loreuser" {
		t.Fatalf("unexpected token claims: %#v", claims)
	}
	if _, ok := claims["jti"].(string); !ok {
		t.Fatalf("jti missing: %#v", claims["jti"])
	}
	aud, ok := claims["aud"].([]any)
	if !ok || len(aud) != 2 || aud[0] != "lore" || aud[1] != "localhost" {
		t.Fatalf("aud = %#v", claims["aud"])
	}

	// The list exposes metadata only, never the raw JWT.
	list = doLoreRequest(t, mux, http.MethodGet, "/api/v1/auth/lore-tokens", nil, session, "")
	if list.Code != http.StatusOK {
		t.Fatalf("list status = %d", list.Code)
	}
	var items []map[string]any
	if err := json.NewDecoder(list.Body).Decode(&items); err != nil {
		t.Fatalf("decode list: %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("list length = %d, want 1", len(items))
	}
	if _, exists := items[0]["token"]; exists {
		t.Fatal("list must not contain the raw token")
	}
	if items[0]["revoked_at"] != nil || items[0]["last_used_at"] != nil {
		t.Fatalf("unexpected null fields: %#v", items[0])
	}
	if items[0]["name"] != "my-ci-token" || items[0]["scopes"] != "lore:read lore:write" {
		t.Fatalf("unexpected list item: %#v", items[0])
	}

	// The reusable verifier accepts the token while it is active.
	verifier := LoreTokenVerifier{DB: s.db, Secret: s.cfg.loreJWTSecret}
	if got, err := verifier.Verify(t.Context(), response.Token, "lore:read"); err != nil || got != userID {
		t.Fatalf("verify active token = %q, %v", got, err)
	}
	if _, err := verifier.Verify(t.Context(), response.Token, "unknown"); err == nil {
		t.Fatal("unknown required scope should be rejected")
	}

	// Read-only tokens are rejected when write is required.
	readOnly := doLoreRequest(t, mux, http.MethodPost, "/api/v1/auth/lore-tokens", map[string]any{
		"name": "read-only", "scopes": "lore:read", "expires_in_days": 30,
	}, session, csrf)
	if readOnly.Code != http.StatusCreated {
		t.Fatalf("read-only create status = %d", readOnly.Code)
	}
	var readOnlyResponse createLoreTokenResponse
	if err := json.NewDecoder(readOnly.Body).Decode(&readOnlyResponse); err != nil {
		t.Fatalf("decode read-only response: %v", err)
	}
	if _, err := verifier.Verify(t.Context(), readOnlyResponse.Token, "lore:write"); err == nil || err.Error() != "insufficient token scope" {
		t.Fatalf("read-only write verification error = %v", err)
	}
	if _, err := verifier.Verify(t.Context(), readOnlyResponse.Token, "lore:read"); err != nil {
		t.Fatalf("read-only read verification: %v", err)
	}

	// Revocation is owner-scoped, CSRF protected, and idempotent.
	if rec := doLoreRequest(t, mux, http.MethodDelete, "/api/v1/auth/lore-tokens/"+response.ID, nil, session, ""); rec.Code != http.StatusForbidden {
		t.Fatalf("revoke without csrf status = %d, want 403", rec.Code)
	}
	if rec := doLoreRequest(t, mux, http.MethodDelete, "/api/v1/auth/lore-tokens/not-a-uuid", nil, session, csrf); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("revoke invalid id status = %d, want 422", rec.Code)
	}
	if rec := doLoreRequest(t, mux, http.MethodDelete, "/api/v1/auth/lore-tokens/"+readOnlyResponse.ID, nil, session, csrf); rec.Code != http.StatusNoContent {
		t.Fatalf("revoke status = %d: %s", rec.Code, rec.Body.String())
	}
	if rec := doLoreRequest(t, mux, http.MethodDelete, "/api/v1/auth/lore-tokens/"+readOnlyResponse.ID, nil, session, csrf); rec.Code != http.StatusNoContent {
		t.Fatalf("repeat revoke status = %d, want 204", rec.Code)
	}
	if _, err := verifier.Verify(t.Context(), readOnlyResponse.Token, "lore:read"); err == nil || err.Error() != "token revoked or expired" {
		t.Fatalf("revoked verification error = %v", err)
	}

	// Revoking a non-existent owned token is a 404.
	missing := doLoreRequest(t, mux, http.MethodDelete, "/api/v1/auth/lore-tokens/00000000-0000-0000-0000-000000000000", nil, session, csrf)
	if missing.Code != http.StatusNotFound {
		t.Fatalf("missing revoke status = %d, want 404", missing.Code)
	}

	// Revoked tokens are excluded from the list, matching the repository layer.
	list = doLoreRequest(t, mux, http.MethodGet, "/api/v1/auth/lore-tokens", nil, session, "")
	var remaining []map[string]any
	if err := json.NewDecoder(list.Body).Decode(&remaining); err != nil {
		t.Fatalf("decode list after revoke: %v", err)
	}
	if len(remaining) != 1 || remaining[0]["id"] != response.ID {
		t.Fatalf("list after revoke = %#v", remaining)
	}
}

func TestCreateLoreTokenAdvertisesConfiguredLoreEndpoints(t *testing.T) {
	s := newTestServer(t)
	s.cfg.publicURL = "https://code.example.com"
	s.cfg.lorePublicURL = "lore://lore.example.com:44444"
	s.cfg.loreAuthURL = "https://auth.example.com"
	s.cfg.lorePort = 44444

	mux := newTestMux(s)
	_, session, csrf := registerLoreUser(t, mux)

	created := doLoreRequest(t, mux, http.MethodPost, "/api/v1/auth/lore-tokens", map[string]any{
		"name":            "external",
		"scopes":          "lore:read",
		"expires_in_days": 30,
	}, session, csrf)
	if created.Code != http.StatusCreated {
		t.Fatalf("create status = %d: %s", created.Code, created.Body.String())
	}

	var response createLoreTokenResponse
	if err := json.NewDecoder(created.Body).Decode(&response); err != nil {
		t.Fatalf("decode create response: %v", err)
	}
	if response.RemoteURL != "lore://lore.example.com:44444" {
		t.Fatalf("remote_url = %q", response.RemoteURL)
	}
	if response.AuthURL != "https://auth.example.com" {
		t.Fatalf("auth_url = %q", response.AuthURL)
	}
}

func TestLoreTokenVerifierRejectsWrongSecretAndExpiry(t *testing.T) {
	s := newTestServer(t)
	mux := newTestMux(s)
	userID, _, _ := registerLoreUser(t, mux)

	now := time.Now().UTC()
	token, err := mintManagedLoreToken(s.cfg.loreJWTSecret, userID, "loreuser", "jti-active", "lore:read", now, now.Add(10*time.Hour), "localhost")
	if err != nil {
		t.Fatalf("mint: %v", err)
	}
	if _, err := createLoreTokenRecord(t.Context(), mustGormDB(s.db), userID, "active", "jti-active", "lore:read", now.Add(time.Hour)); err != nil {
		t.Fatalf("create record: %v", err)
	}

	verifier := LoreTokenVerifier{DB: s.db, Secret: s.cfg.loreJWTSecret, Now: func() time.Time { return now }}
	if got, err := verifier.Verify(t.Context(), token, "lore:read"); err != nil || got != userID {
		t.Fatalf("verify = %q, %v", got, err)
	}

	wrongSecret := verifier
	wrongSecret.Secret = "wrong"
	if _, err := wrongSecret.Verify(t.Context(), token, "lore:read"); err == nil {
		t.Fatal("wrong secret should fail")
	}

	expired := verifier
	expired.Now = func() time.Time { return now.Add(2 * time.Hour) }
	if _, err := expired.Verify(t.Context(), token, "lore:read"); err == nil || err.Error() != "token revoked or expired" {
		t.Fatalf("expired verification error = %v", err)
	}

	if _, err := (LoreTokenVerifier{Secret: s.cfg.loreJWTSecret}).Verify(t.Context(), token, "lore:read"); err == nil {
		t.Fatal("nil DB should fail")
	}
}

func TestLoreTokenVerifierBindsSubjectAndJTI(t *testing.T) {
	s := newTestServer(t)
	mux := newTestMux(s)
	userA, _, _ := registerLoreUser(t, mux)

	userB, err := s.createUser(t.Context(), "otheruser", "other@example.com", "hash")
	if err != nil {
		t.Fatalf("create second user: %v", err)
	}

	now := time.Now().UTC()
	if _, err := createLoreTokenRecord(
		t.Context(), s.orm, userB.id, "owned-by-b", "jti-b", "lore:read", now.Add(time.Hour),
	); err != nil {
		t.Fatalf("create record for second user: %v", err)
	}

	// A correctly signed token for user A must not be accepted against user B's
	// persisted JTI.
	forgedSubject, err := mintManagedLoreToken(
		s.cfg.loreJWTSecret, userA, "loreuser", "jti-b", "lore:read",
		now, now.Add(time.Hour), "localhost",
	)
	if err != nil {
		t.Fatalf("mint: %v", err)
	}

	verifier := LoreTokenVerifier{DB: s.db, Secret: s.cfg.loreJWTSecret, Now: func() time.Time { return now }}
	if _, err := verifier.Verify(t.Context(), forgedSubject, "lore:read"); err == nil || err.Error() != "token subject mismatch" {
		t.Fatalf("cross-subject verification error = %v", err)
	}

	// The persisted owner still verifies with its own subject.
	owned, err := mintManagedLoreToken(
		s.cfg.loreJWTSecret, userB.id, "otheruser", "jti-b", "lore:read",
		now, now.Add(time.Hour), "localhost",
	)
	if err != nil {
		t.Fatalf("mint owned: %v", err)
	}
	if got, err := verifier.Verify(t.Context(), owned, "lore:read"); err != nil || got != userB.id {
		t.Fatalf("owned token verification = %q, %v", got, err)
	}
}

func registerLoreUser(t *testing.T, mux *http.ServeMux) (userID, session, csrf string) {
	t.Helper()
	rec := postJSON(t, mux, "/api/v1/auth/register", map[string]string{
		"username": "loreuser",
		"email":    "loreuser@example.com",
		"password": "password123-long",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("register status = %d: %s", rec.Code, rec.Body.String())
	}
	user := decodeAuthUser(t, rec)
	return user.User.ID, cookieValue(t, rec, sessionCookieName), cookieValue(t, rec, csrfCookieName)
}

func doLoreRequest(
	t *testing.T,
	mux *http.ServeMux,
	method, path string,
	body any,
	session, csrf string,
) *httptest.ResponseRecorder {
	t.Helper()
	var reader *bytes.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal body: %v", err)
		}
		reader = bytes.NewReader(encoded)
	} else {
		reader = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, path, reader)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Origin", testPublicURL)
	if csrf != "" {
		req.Header.Set("X-CSRF-Token", csrf)
	}
	if session != "" {
		req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: session})
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}
