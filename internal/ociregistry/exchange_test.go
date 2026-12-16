package ociregistry_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/ociregistry"
	"github.com/Open-VCS/SourceLab/internal/store"
	"github.com/golang-jwt/jwt/v5"
	"gorm.io/gorm"
)

const (
	registryOrigin = "https://registry.example.test"
	repositoryA    = "8a9712b4-31e7-4679-886b-6a0f0338c11e"
	repositoryB    = "28c9e2d1-93d9-4eee-a7ba-07c1465cef92"
	imageA         = "r/" + repositoryA + "/ci/image"
	imageB         = "r/" + repositoryB + "/ci/image"
)

func signingIdentity(t *testing.T) (*ecdsa.PrivateKey, []byte) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	cert := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: ociregistry.IssuerName},
		NotBefore: now.Add(-time.Minute), NotAfter: now.Add(time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature, BasicConstraintsValid: true, IsCA: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, cert, cert, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return key, der
}

func registryIdentityFixture(t *testing.T) (*gorm.DB, func(string, ...any)) {
	t.Helper()
	db, err := store.Open(t.Context(), "sqlite://"+filepath.Join(t.TempDir(), "registry-grants.db")+"?mode=rwc")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := store.Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.ExecContext(t.Context(), query, args...); err != nil {
			t.Fatal(err)
		}
	}
	for _, user := range []string{"alice", "bob", "reader", "guest"} {
		exec("INSERT INTO users (id, username, email, created_at) VALUES (?,?,?,'now')", user, user, user+"@example.test")
	}
	for _, repo := range []struct{ id, owner string }{{repositoryA, "alice"}, {repositoryB, "bob"}} {
		exec(`INSERT INTO repositories (id, project_id, storage_id, owner_id, slug, visibility, lore_repository_id, lore_remote_name, provisioning_state, created_at)
			VALUES (?,?,?,?,'original','private',?,?,'active','now')`,
			repo.id, repo.id, repo.id, repo.owner, repo.id, repo.id)
	}
	exec(`INSERT INTO repository_collaborators (id, repository_id, user_id, role, created_at) VALUES ('read-a',?,'reader','read','now')`, repositoryA)
	orm, err := store.OpenGORMFromDB(db)
	if err != nil {
		t.Fatal(err)
	}
	return orm, exec
}

func registryExchange(t *testing.T, key *ecdsa.PrivateKey, cert []byte) (http.Handler, func(string, ...any)) {
	t.Helper()
	orm, exec := registryIdentityFixture(t)
	issuer, err := ociregistry.NewIssuer(orm, registryOrigin, cert, key)
	if err != nil {
		t.Fatal(err)
	}
	handler := issuer.Exchange(func(_ context.Context, user, secret string) (ociregistry.Principal, error) {
		if secret != "fixture-password" {
			return ociregistry.Principal{}, errors.New("invalid secret")
		}
		switch user {
		case "alice", "bob", "reader", "guest":
			return ociregistry.Principal{UserID: user, MayPush: true}, nil
		case "alice-read-only":
			return ociregistry.Principal{UserID: "alice", RepositoryID: repositoryA}, nil
		case "alice-bound-elsewhere":
			return ociregistry.Principal{UserID: "alice", RepositoryID: repositoryB, MayPush: true}, nil
		default:
			return ociregistry.Principal{}, errors.New("invalid principal")
		}
	})
	return handler, exec
}

func requestToken(t *testing.T, handler http.Handler, user, secret string, scopes ...string) *httptest.ResponseRecorder {
	t.Helper()
	v := url.Values{"service": {registryOrigin}, "scope": scopes, "offline_token": {"true"}}
	req := httptest.NewRequest(http.MethodGet, "https://forge.example.test/registry/token?"+v.Encode(), nil)
	if user != "" {
		req.SetBasicAuth(user, secret)
	}
	req.Header.Set("X-Forwarded-Host", "another.example.test")
	result := httptest.NewRecorder()
	handler.ServeHTTP(result, req)
	return result
}

func exchangedToken(t *testing.T, handler http.Handler, user string, scopes ...string) string {
	t.Helper()
	return exchangedWithSecret(t, handler, user, "fixture-password", scopes...)
}

func exchangedWithSecret(t *testing.T, handler http.Handler, user, secret string, scopes ...string) string {
	t.Helper()
	result := requestToken(t, handler, user, secret, scopes...)
	var data struct {
		Token        string
		ExpiresIn    int    `json:"expires_in"`
		RefreshToken string `json:"refresh_token"`
	}
	if result.Code != http.StatusOK || result.Header().Get("Cache-Control") != "no-store" ||
		json.Unmarshal(result.Body.Bytes(), &data) != nil || data.Token == "" || data.ExpiresIn != 120 || data.RefreshToken != "" {
		t.Fatalf("invalid token exchange: status %d", result.Code)
	}
	return data.Token
}

func TestRegistryExchangeUsesCurrentRepositoryGrants(t *testing.T) {
	key, der := signingIdentity(t)
	handler, exec := registryExchange(t, key, der)
	type claimAccess struct {
		Name    string
		Type    string
		Actions []string
	}
	type tokenClaims struct {
		jwt.RegisteredClaims
		Access []claimAccess
	}
	check := func(user string, scopes []string, want ...claimAccess) {
		t.Helper()
		raw := exchangedToken(t, handler, user, scopes...)
		c := &tokenClaims{}
		_, err := jwt.ParseWithClaims(raw, c, func(*jwt.Token) (any, error) { return &key.PublicKey, nil },
			jwt.WithValidMethods([]string{"ES256"}), jwt.WithAudience(registryOrigin),
			jwt.WithIssuer(ociregistry.IssuerName), jwt.WithExpirationRequired())
		if err != nil || c.IssuedAt == nil || c.ExpiresAt.Time.Sub(c.IssuedAt.Time) != 2*time.Minute {
			t.Fatalf("invalid registry claims: %v", err)
		}
		if len(want) == 0 && len(c.Access) == 0 {
			return
		}
		if !reflect.DeepEqual(c.Access, want) {
			t.Fatalf("%s: got access %+v, want %+v", user, c.Access, want)
		}
	}
	requested := []string{"repository:" + imageA + ":push,pull,delete", "repository:" + imageB + ":pull,push", "registry:catalog:*"}
	read := claimAccess{imageA, "repository", []string{"pull"}}
	write := claimAccess{imageA, "repository", []string{"push", "pull"}}
	check("alice", requested, write)
	check("reader", requested, read)
	check("alice-read-only", requested, read)
	check("alice-bound-elsewhere", requested)
	check("", requested)
	check("guest", requested)
	check("alice", []string{"repository:" + imageA + ":push,push repository:" + imageA + ":pull,pull"}, write)
	if got := requestToken(t, handler, "alice", "wrong", requested...); got.Code != http.StatusUnauthorized {
		t.Fatal("invalid credentials were accepted")
	}
	exec("UPDATE repositories SET slug='renamed', owner_id='guest' WHERE id=?", repositoryA)
	check("alice", requested)
	check("guest", requested, write)
	exec("UPDATE repositories SET owner_id='alice', archived=TRUE WHERE id=?", repositoryA)
	check("alice", requested, read)
	exec("UPDATE repositories SET visibility='public' WHERE id=?", repositoryA)
	check("", requested, read)
	exec("UPDATE users SET suspended=TRUE WHERE id='reader'")
	check("reader", requested)
	exec("UPDATE repositories SET visibility='private', archived=FALSE WHERE id=?", repositoryA)
	exec("UPDATE users SET suspended=FALSE WHERE id='reader'")
	exec("DELETE FROM repository_collaborators WHERE id='read-a'")
	check("reader", requested)
	exec("UPDATE repositories SET lore_repository_id=NULL WHERE id=?", repositoryA)
	check("alice", requested)
	exec("UPDATE repositories SET lore_repository_id=?, provisioning_state='creating' WHERE id=?", repositoryA, repositoryA)
	check("alice", requested)
	check("", requested)

	exec("DELETE FROM repositories WHERE id=?", repositoryA)
	exec("UPDATE repositories SET slug='renamed' WHERE id=?", repositoryB)
	check("alice", requested)
	check("bob", []string{"repository:" + imageA + ":pull"})
	check("bob", requested, claimAccess{imageB, "repository", []string{"pull", "push"}})

	invalid := []string{"", "r/" + repositoryA, "r/" + strings.ToUpper(repositoryA) + "/ci", "team/project/image",
		imageA + ":latest", imageA + "/../image", imageA + "/%2f", "r/" + repositoryA + "/MyImage", imageA + "/a?b"}
	for _, name := range invalid {
		if _, ok := ociregistry.RepositoryID(name); ok {
			t.Errorf("accepted unsupported registry name %q", name)
		}
	}
	if got := requestToken(t, handler, "", "", strings.Repeat("x ", 13)); got.Code != http.StatusBadRequest {
		t.Fatal("scope limit was not enforced")
	}
	for _, query := range []string{"service=another", "service=" + url.QueryEscape(registryOrigin) + "&service=another"} {
		req := httptest.NewRequest(http.MethodGet, "https://forge.example.test/registry/token?"+query, nil)
		got := httptest.NewRecorder()
		handler.ServeHTTP(got, req)
		if got.Code != http.StatusBadRequest {
			t.Fatal("incorrect audience was accepted")
		}
	}
}

// Verify the persisted credential life cycle at the real exchange handler.
// This does not exercise the lifetime of an already issued bearer at Distribution.
func TestRegistryExchangeRejectsExpiredAndRevokedCredentials(t *testing.T) {
	key, cert := signingIdentity(t)
	db, _ := registryIdentityFixture(t)
	issuer, err := ociregistry.NewIssuer(db, registryOrigin, cert, key)
	if err != nil {
		t.Fatal(err)
	}
	handler := issuer.Exchange(ociregistry.VerifyCredentialFromStore(db))
	scope := "repository:" + imageA + ":pull"
	now := time.Now()
	create := func(name string, at time.Time) ociregistry.IssuedCredential {
		t.Helper()
		credential, err := ociregistry.CreateCredential(t.Context(), db, repositoryA, "alice",
			ociregistry.NewCredential{Name: name, Days: 1}, at)
		if err != nil {
			t.Fatal(err)
		}
		return credential
	}
	live := create("live fixture", now)
	expired := create("expired fixture", now.Add(-48*time.Hour))

	assertDenied := func(credential ociregistry.IssuedCredential) {
		t.Helper()
		got := requestToken(t, handler, credential.ID, credential.Secret, scope)
		if got.Code != http.StatusUnauthorized || got.Header().Get("Cache-Control") != "no-store" ||
			got.Header().Get("WWW-Authenticate") == "" {
			t.Fatalf("invalid credential was not denied by the exchange: %d", got.Code)
		}
		var body map[string]string
		if json.Unmarshal(got.Body.Bytes(), &body) != nil || len(body) != 1 || body["error"] != "invalid_credentials" {
			t.Fatal("denial contained more than the expected error")
		}
	}
	assertDenied(expired)
	exchangedWithSecret(t, handler, live.ID, live.Secret, scope)
	if revoked, err := ociregistry.RevokeCredential(t.Context(), db, repositoryA, live.ID, time.Now()); err != nil || !revoked {
		t.Fatalf("could not revoke the active fixture: %v", err)
	}
	assertDenied(live)
}
