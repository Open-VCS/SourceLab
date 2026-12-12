package loreauth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

const legacySecret = "legacy-secret"

type fakeTokenStore struct {
	records map[string]PersistedToken
}

func (f fakeTokenStore) FindTokenByJTI(_ context.Context, jti string) (PersistedToken, bool, error) {
	record, ok := f.records[jti]
	return record, ok, nil
}

func testSigner(t *testing.T) *Signer {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 1024)
	if err != nil {
		t.Fatalf("generate test key: %v", err)
	}
	signer, err := NewSigner("test-kid", key)
	if err != nil {
		t.Fatalf("new signer: %v", err)
	}
	return signer
}

func signLegacy(t *testing.T, claims map[string]any) string {
	t.Helper()
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT","kid":"versionlab"}`))
	payloadJSON, err := json.Marshal(claims)
	if err != nil {
		t.Fatalf("marshal claims: %v", err)
	}
	payload := base64.RawURLEncoding.EncodeToString(payloadJSON)
	input := header + "." + payload
	mac := hmac.New(sha256.New, []byte(legacySecret))
	_, _ = mac.Write([]byte(input))
	return input + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func legacyClaims(now time.Time, subject, jti, scope string) map[string]any {
	return map[string]any{
		"sub":   subject,
		"aud":   []string{"lore", "localhost"},
		"iss":   DefaultIssuer,
		"iat":   now.Unix(),
		"exp":   now.Add(time.Hour).Unix(),
		"jti":   jti,
		"scope": scope,
		"name":  "Alice",
	}
}

func persistedToken(now time.Time, subject, jti, scope string) PersistedToken {
	return PersistedToken{
		UserID:    subject,
		JTI:       jti,
		Scopes:    scope,
		ExpiresAt: now.Add(time.Hour),
	}
}

func TestLegacyTokenBindsSubjectToPersistedUser(t *testing.T) {
	now := time.Unix(1_800_000_000, 0).UTC()
	store := fakeTokenStore{records: map[string]PersistedToken{
		"jti-1": persistedToken(now, "alice", "jti-1", "lore:read"),
	}}
	auth := NewTokenAuthenticator(testSigner(t), legacySecret, store, func() time.Time { return now }, DefaultIssuer, []string{"lore"}, nil)

	token := signLegacy(t, legacyClaims(now, "alice", "jti-1", "lore:read"))
	identity, err := auth.Authenticate(context.Background(), token)
	if err != nil {
		t.Fatalf("Authenticate: %v", err)
	}
	if identity.UserID != "alice" || identity.JTI != "jti-1" || identity.Scopes != "lore:read" {
		t.Fatalf("unexpected identity: %+v", identity)
	}
	if !identity.Legacy {
		t.Fatal("legacy token should be marked legacy")
	}
}

func TestLegacyTokenRejectsSubjectMismatch(t *testing.T) {
	now := time.Unix(1_800_000_000, 0).UTC()
	store := fakeTokenStore{records: map[string]PersistedToken{
		"jti-1": persistedToken(now, "alice", "jti-1", "lore:read"),
	}}
	auth := NewTokenAuthenticator(testSigner(t), legacySecret, store, func() time.Time { return now }, DefaultIssuer, []string{"lore"}, nil)

	token := signLegacy(t, legacyClaims(now, "mallory", "jti-1", "lore:read"))
	if _, err := auth.Authenticate(context.Background(), token); !errors.Is(err, errTokenRejected) {
		t.Fatalf("want rejection, got %v", err)
	}
}

func TestLegacyTokenRejectsRevokedAndExpiredRows(t *testing.T) {
	now := time.Unix(1_800_000_000, 0).UTC()
	revoked := now.Add(-time.Minute)
	store := fakeTokenStore{records: map[string]PersistedToken{
		"revoked": {UserID: "alice", JTI: "revoked", Scopes: "lore:read", ExpiresAt: now.Add(time.Hour), RevokedAt: &revoked},
		"expired": {UserID: "alice", JTI: "expired", Scopes: "lore:read", ExpiresAt: now.Add(-time.Minute)},
	}}
	auth := NewTokenAuthenticator(testSigner(t), legacySecret, store, func() time.Time { return now }, DefaultIssuer, []string{"lore"}, nil)

	for _, jti := range []string{"revoked", "expired"} {
		token := signLegacy(t, legacyClaims(now, "alice", jti, "lore:read"))
		if _, err := auth.Authenticate(context.Background(), token); !errors.Is(err, errTokenRejected) {
			t.Fatalf("%s: want rejection, got %v", jti, err)
		}
	}
}

func TestLegacyTokenRejectsResourcesAndIdentityClaims(t *testing.T) {
	now := time.Unix(1_800_000_000, 0).UTC()
	store := fakeTokenStore{records: map[string]PersistedToken{
		"jti-1": persistedToken(now, "alice", "jti-1", "lore:read"),
	}}
	auth := NewTokenAuthenticator(testSigner(t), legacySecret, store, func() time.Time { return now }, DefaultIssuer, []string{"lore"}, nil)

	cases := map[string]func(map[string]any){
		"resources": func(claims map[string]any) {
			claims["resources"] = []map[string]any{{"resource_id": "urc-abc", "permission": []string{"write"}}}
		},
		"identity": func(claims map[string]any) { claims["identity"] = "mallory" },
		"namespaced identity": func(claims map[string]any) {
			claims["https://lore.org/claims/identity"] = "mallory"
		},
	}
	for name, mutate := range cases {
		claims := legacyClaims(now, "alice", "jti-1", "lore:read")
		mutate(claims)
		token := signLegacy(t, claims)
		if _, err := auth.Authenticate(context.Background(), token); !errors.Is(err, errTokenRejected) {
			t.Fatalf("%s: want rejection, got %v", name, err)
		}
	}
}

func TestLegacyTokenUsesPersistedScope(t *testing.T) {
	now := time.Unix(1_800_000_000, 0).UTC()
	store := fakeTokenStore{records: map[string]PersistedToken{
		"jti-1": persistedToken(now, "alice", "jti-1", "lore:read"),
	}}
	auth := NewTokenAuthenticator(testSigner(t), legacySecret, store, func() time.Time { return now }, DefaultIssuer, []string{"lore"}, nil)

	token := signLegacy(t, legacyClaims(now, "alice", "jti-1", "lore:read lore:write"))
	identity, err := auth.Authenticate(context.Background(), token)
	if err != nil {
		t.Fatalf("Authenticate: %v", err)
	}
	if identity.Scopes != "lore:read" {
		t.Fatalf("want persisted scope lore:read, got %q", identity.Scopes)
	}
}

func TestIssuePreservesJTIAndIsResourceFree(t *testing.T) {
	now := time.Unix(1_800_000_000, 0).UTC()
	store := fakeTokenStore{records: map[string]PersistedToken{
		"jti-1": persistedToken(now, "alice", "jti-1", "lore:read"),
	}}
	signer := testSigner(t)
	auth := NewTokenAuthenticator(signer, legacySecret, store, func() time.Time { return now }, DefaultIssuer, []string{"lore"}, nil)

	legacy := signLegacy(t, legacyClaims(now, "alice", "jti-1", "lore:read"))
	identity, err := auth.Authenticate(context.Background(), legacy)
	if err != nil {
		t.Fatalf("Authenticate legacy: %v", err)
	}
	issued, err := auth.Issue(identity, "alice")
	if err != nil {
		t.Fatalf("Issue: %v", err)
	}
	payload, err := signer.VerifyToken(issued)
	if err != nil {
		t.Fatalf("VerifyToken: %v", err)
	}
	var claims map[string]any
	if err := json.Unmarshal(payload, &claims); err != nil {
		t.Fatalf("unmarshal claims: %v", err)
	}
	if claims["jti"] != "jti-1" {
		t.Fatalf("jti not preserved: %v", claims["jti"])
	}
	if _, present := claims["resources"]; present {
		t.Fatal("issued token must not carry resources")
	}
	if _, present := claims["identity"]; present {
		t.Fatal("issued token must not carry identity alias")
	}
	if claims["scope"] != "lore:read" {
		t.Fatalf("scope = %v", claims["scope"])
	}
	if claims["exp"] != float64(now.Add(time.Hour).Unix()) {
		t.Fatalf("exp = %v", claims["exp"])
	}

	roundTrip, err := auth.Authenticate(context.Background(), issued)
	if err != nil {
		t.Fatalf("Authenticate issued: %v", err)
	}
	if roundTrip.Legacy {
		t.Fatal("issued token must be asymmetric")
	}
	if !strings.HasPrefix(issued, "eyJ") {
		t.Fatalf("unexpected token prefix: %q", issued)
	}
}

func TestIssueAddsRootDomainsForLoreClients(t *testing.T) {
	now := time.Unix(1_800_000_000, 0).UTC()
	store := fakeTokenStore{records: map[string]PersistedToken{
		"jti-1": persistedToken(now, "alice", "jti-1", "lore:read"),
	}}
	signer := testSigner(t)
	auth := NewTokenAuthenticator(
		signer, legacySecret, store,
		func() time.Time { return now }, DefaultIssuer, []string{"lore"},
		[]string{"versionlab.example"},
	)
	identity := Identity{UserID: "alice", JTI: "jti-1", Scopes: "lore:read", ExpiresAt: now.Add(time.Hour)}
	issued, err := auth.Issue(identity, "alice")
	if err != nil {
		t.Fatalf("Issue: %v", err)
	}
	payload, err := signer.VerifyToken(issued)
	if err != nil {
		t.Fatalf("VerifyToken: %v", err)
	}
	var claims struct {
		RootDomains []string `json:"root_domains"`
	}
	if err := json.Unmarshal(payload, &claims); err != nil {
		t.Fatalf("unmarshal claims: %v", err)
	}
	if len(claims.RootDomains) != 1 || claims.RootDomains[0] != "versionlab.example" {
		t.Fatalf("root_domains = %v", claims.RootDomains)
	}
}

func TestDeriveRootDomains(t *testing.T) {
	got := deriveRootDomains(nil, "https://versionlab.example:8443/path", "http://127.0.0.1:41340", []string{"lore", "example.com"})
	if len(got) != 3 || got[0] != "versionlab.example" || got[1] != "127.0.0.1" || got[2] != "example.com" {
		t.Fatalf("derived root domains = %v", got)
	}
	if explicit := deriveRootDomains([]string{"only.example"}, "https://ignored.example", "", nil); len(explicit) != 1 || explicit[0] != "only.example" {
		t.Fatalf("explicit root domains = %v", explicit)
	}
}

func TestAsymmetricTokenRejectsWrongIssuerAndAudience(t *testing.T) {
	now := time.Unix(1_800_000_000, 0).UTC()
	store := fakeTokenStore{records: map[string]PersistedToken{
		"jti-1": persistedToken(now, "alice", "jti-1", "lore:read"),
	}}
	signer := testSigner(t)
	auth := NewTokenAuthenticator(signer, legacySecret, store, func() time.Time { return now }, DefaultIssuer, []string{"lore"}, nil)

	identity := Identity{UserID: "alice", JTI: "jti-1", Scopes: "lore:read", ExpiresAt: now.Add(time.Hour)}
	issued, err := auth.Issue(identity, "alice")
	if err != nil {
		t.Fatalf("Issue: %v", err)
	}
	if _, err := auth.Authenticate(context.Background(), issued); err != nil {
		t.Fatalf("Authenticate issued token: %v", err)
	}

	otherIssuer := NewTokenAuthenticator(signer, legacySecret, store, func() time.Time { return now }, "other", []string{"lore"}, nil)
	if _, err := otherIssuer.Authenticate(context.Background(), issued); !errors.Is(err, errTokenRejected) {
		t.Fatalf("want issuer rejection, got %v", err)
	}
	otherAudience := NewTokenAuthenticator(signer, legacySecret, store, func() time.Time { return now }, DefaultIssuer, []string{"other"}, nil)
	if _, err := otherAudience.Authenticate(context.Background(), issued); !errors.Is(err, errTokenRejected) {
		t.Fatalf("want audience rejection, got %v", err)
	}
}
