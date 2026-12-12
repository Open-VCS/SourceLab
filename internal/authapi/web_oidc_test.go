package authapi

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Open-VCS/VersionLab/internal/instanceconfig"
	"github.com/Open-VCS/VersionLab/internal/mfa"
	"github.com/Open-VCS/VersionLab/internal/store"
	jose "github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
)

const (
	oidcFixtureClient = "versionlab-web"
	oidcFixtureSecret = "fixture-client-secret"
	oidcFixtureOrigin = "https://source.example.test"
	oidcLocalPassword = "local-sign-in-not-shared-with-idp"
)

type idpCode struct {
	nonce, challenge, subject, fault string
}

type localOIDCProvider struct {
	*httptest.Server
	mu             sync.Mutex
	subject, fault string
	codes          map[string]idpCode
	exchanges      int
}

func newLocalOIDCProvider(t *testing.T) *localOIDCProvider {
	t.Helper()
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: jose.JSONWebKey{Key: priv, KeyID: "local"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	wrongKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	wrongSigner, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: jose.JSONWebKey{Key: wrongKey, KeyID: "local"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	f := &localOIDCProvider{subject: "FixtureSubject", codes: map[string]idpCode{}}
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{
			"issuer": f.URL, "authorization_endpoint": f.URL + "/authorize", "token_endpoint": f.URL + "/token",
			"jwks_uri": f.URL + "/keys", "id_token_signing_alg_values_supported": []string{"RS256"},
			"code_challenge_methods_supported": []string{"S256"}, "token_endpoint_auth_methods_supported": []string{"client_secret_basic"},
		})
	})
	mux.HandleFunc("/authorize", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("client_id") != oidcFixtureClient || q.Get("redirect_uri") != oidcFixtureOrigin+WebOIDCCallbackPath ||
			q.Get("response_type") != "code" || q.Get("code_challenge_method") != "S256" ||
			len(q.Get("code_challenge")) != 43 || q.Get("scope") != "openid" ||
			q.Get("state") == "" || q.Get("nonce") == "" {
			t.Error("incomplete authorization-code request")
			w.WriteHeader(400)
			return
		}
		code, _ := newURLSafeToken()
		f.mu.Lock()
		f.codes[code] = idpCode{q.Get("nonce"), q.Get("code_challenge"), f.subject, f.fault}
		f.mu.Unlock()
		params := url.Values{"code": {code}, "state": {q.Get("state")}, "iss": {f.URL}}
		http.Redirect(w, r, q.Get("redirect_uri")+"?"+params.Encode(), http.StatusSeeOther)
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		client, secret, ok := r.BasicAuth()
		if !ok || client != oidcFixtureClient || secret != oidcFixtureSecret || r.ParseForm() != nil ||
			r.Form.Get("grant_type") != "authorization_code" || r.Form.Get("redirect_uri") != oidcFixtureOrigin+WebOIDCCallbackPath {
			t.Error("incorrect confidential code exchange")
			w.WriteHeader(400)
			return
		}
		raw := r.Form.Get("code")
		f.mu.Lock()
		code, found := f.codes[raw]
		delete(f.codes, raw)
		f.exchanges++
		f.mu.Unlock()
		check := sha256.Sum256([]byte(r.Form.Get("code_verifier")))
		if !found || base64.RawURLEncoding.EncodeToString(check[:]) != code.challenge {
			t.Error("missing or incorrect code verifier")
			w.WriteHeader(400)
			return
		}
		now := time.Now().UTC()
		claims := jwt.Claims{Issuer: f.URL, Subject: code.subject, Audience: jwt.Audience{oidcFixtureClient},
			IssuedAt: jwt.NewNumericDate(now), Expiry: jwt.NewNumericDate(now.Add(time.Hour))}
		if code.fault == "audience" {
			claims.Audience = jwt.Audience{"another-client"}
		}
		if code.fault == "expired" {
			claims.Expiry = jwt.NewNumericDate(now.Add(-time.Minute))
		}
		if code.fault == "nonce" {
			code.nonce = "incorrect-nonce"
		}
		activeSigner := signer
		if code.fault == "signature" {
			activeSigner = wrongSigner
		}
		value, err := jwt.Signed(activeSigner).Claims(claims).Claims(map[string]any{"nonce": code.nonce,
			"email": "same@example.test", "email_verified": true}).Serialize()
		if err != nil {
			t.Error(err)
			w.WriteHeader(500)
			return
		}
		writeJSON(w, 200, map[string]any{"access_token": "fixture-access-not-persisted", "token_type": "Bearer",
			"expires_in": 3600, "id_token": value})
	})
	mux.HandleFunc("/keys", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, jose.JSONWebKeySet{Keys: []jose.JSONWebKey{
			{Key: &priv.PublicKey, KeyID: "local", Use: "sig", Algorithm: "RS256"},
		}})
	})
	f.Server = httptest.NewTLSServer(mux)
	t.Cleanup(f.Close)
	return f
}

func (f *localOIDCProvider) identity(subject, fault string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.subject, f.fault = subject, fault
}

func (f *localOIDCProvider) callback(t *testing.T, authorizationURL string) *url.URL {
	t.Helper()
	client := *f.Client()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Get(authorizationURL)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("fixture provider authorization status %d", resp.StatusCode)
	}
	target, err := resp.Location()
	if err != nil {
		t.Fatal(err)
	}
	return target
}

func newOIDCTestApp(t *testing.T) (*server, *http.ServeMux, *sql.DB, *localOIDCProvider) {
	t.Helper()
	f := newLocalOIDCProvider(t)
	db, err := store.Open(t.Context(), "sqlite:"+filepath.Join(t.TempDir(), "oidc.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := store.Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	cfg := testConfig()
	cfg.publicURL, cfg.secureCookies, cfg.allowedOrigins = oidcFixtureOrigin, true, []string{oidcFixtureOrigin}
	cfg.webOIDC = oidcSettings{enabled: true, origin: oidcFixtureOrigin, issuer: f.URL, client: oidcFixtureClient, secret: oidcFixtureSecret}
	s := newServer(db, cfg)
	s.oidcHTTP = f.Client()
	s.totpCipher, err = mfa.Key(strings.Repeat("ab", 32))
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	s.routes(mux)
	return s, mux, db, f
}

func TestExternalWebOIDCLinkSignInLocalMFAAndUnlink(t *testing.T) {
	s, mux, db, provider := newOIDCTestApp(t)
	hit := func(method, path string, body any, cookies ...*http.Cookie) *httptest.ResponseRecorder {
		t.Helper()
		var input bytes.Reader
		if body != nil {
			data, err := json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
			input.Reset(data)
		}
		req := httptest.NewRequest(method, oidcFixtureOrigin+path, &input)
		req.Header.Set("Origin", oidcFixtureOrigin)
		req.Header.Set("Content-Type", "application/json")
		for _, cookie := range cookies {
			req.AddCookie(cookie)
			if cookie.Name == csrfCookieName {
				req.Header.Set("X-CSRF-Token", cookie.Value)
			}
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}
	expect := func(rec *httptest.ResponseRecorder, code int) {
		t.Helper()
		if rec.Code != code {
			t.Fatalf("HTTP %d, want %d: %s", rec.Code, code, rec.Body.String())
		}
	}
	cookie := func(rec *httptest.ResponseRecorder, name string) *http.Cookie {
		t.Helper()
		for _, c := range rec.Result().Cookies() {
			if c.Name == name && c.Value != "" {
				return c
			}
		}
		t.Fatalf("missing cookie %s", name)
		return nil
	}
	localSession := func(rec *httptest.ResponseRecorder) []*http.Cookie {
		t.Helper()
		return []*http.Cookie{cookie(rec, sessionCookieName), cookie(rec, csrfCookieName)}
	}
	reg := hit("POST", "/api/v1/auth/register", map[string]string{
		"username": "local", "email": "same@example.test", "password": oidcLocalPassword,
	})
	expect(reg, http.StatusCreated)
	account := decodeAuthUser(t, reg).User.ID
	signedIn := localSession(reg)

	tryStart := func(action string, auth ...*http.Cookie) (*url.URL, *http.Cookie) {
		t.Helper()
		in := oidcRequest{Action: action}
		if action == oidcLink {
			in.Password = oidcLocalPassword
		}
		start := hit("POST", WebOIDCStartPath, in, auth...)
		expect(start, 200)
		var data map[string]string
		if err := json.Unmarshal(start.Body.Bytes(), &data); err != nil || strings.Contains(start.Body.String(), oidcFixtureSecret) {
			t.Fatal("invalid authorization response")
		}
		bind := cookie(start, oidcBindingCookie)
		if !bind.HttpOnly || !bind.Secure || bind.SameSite != http.SameSiteLaxMode || bind.Path != "/" {
			t.Fatal("incorrect OIDC binding cookie attributes")
		}
		return provider.callback(t, data["authorization_url"]), bind
	}
	callback := func(target *url.URL, binder *http.Cookie, wantLocation string) *httptest.ResponseRecorder {
		t.Helper()
		// The cross-site redirect intentionally carries no Strict app cookies.
		rec := hit("GET", target.RequestURI(), nil, binder)
		expect(rec, 303)
		if rec.Header().Get("Location") != wantLocation || rec.Header().Get("Referrer-Policy") != "no-referrer" ||
			strings.Contains(rec.Header().Get("Set-Cookie"), sessionCookieName+"=") {
			t.Fatalf("unsafe callback result: %v", rec.Header())
		}
		return rec
	}
	startUnlinked, binder := tryStart(oidcSignIn)
	callback(startUnlinked, binder, "/sign-in?oidc=failed") // Even matching verified email cannot sign in.

	badCSRF := hit("POST", WebOIDCStartPath, oidcRequest{Action: oidcLink, Password: oidcLocalPassword}, signedIn[0])
	expect(badCSRF, http.StatusForbidden)
	link, binder := tryStart(oidcLink, signedIn...)
	badBind := *binder
	badBind.Value, _ = newURLSafeToken()
	callback(link, &badBind, "/sign-in?oidc=failed")
	linkedCallback := callback(link, binder, "/sign-in?oidc=continue")
	callback(link, binder, "/sign-in?oidc=failed")
	linkProof := cookie(linkedCallback, oidcPendingCookie)
	expect(hit("POST", WebOIDCCompletePath, oidcRequest{Action: oidcLink}, linkProof), http.StatusUnauthorized)
	newLocal := hit("POST", "/api/v1/auth/login", map[string]string{"email": "same@example.test", "password": oidcLocalPassword})
	expect(newLocal, 200)
	expect(hit("POST", WebOIDCCompletePath, oidcRequest{Action: oidcLink}, append(localSession(newLocal), linkProof)...), http.StatusUnauthorized)
	expect(hit("POST", WebOIDCCompletePath, oidcRequest{Action: oidcLink}, append(signedIn, linkProof)...), http.StatusNoContent)
	expect(hit("POST", WebOIDCCompletePath, oidcRequest{Action: oidcLink}, append(signedIn, linkProof)...), http.StatusUnauthorized)

	for _, fixture := range []struct{ subject, fault string }{
		{"fixturesubject", ""}, {"FixtureSubject", "nonce"}, {"FixtureSubject", "audience"}, {"FixtureSubject", "expired"}, {"FixtureSubject", "signature"},
	} {
		provider.identity(fixture.subject, fixture.fault)
		target, binder := tryStart(oidcSignIn)
		callback(target, binder, "/sign-in?oidc=failed")
	}
	provider.identity("FixtureSubject", "")
	factor, err := mfa.Generate("local")
	if err != nil {
		t.Fatal(err)
	}
	codes, digests := mfa.RecoveryCodes()
	data, _ := json.Marshal(digests)
	if err := s.orm.Create(&store.WebTOTP{UserID: account, Active: true, EncryptedSecret: mfa.Seal(s.totpCipher, account, factor.Secret()),
		RecoveryDigests: string(data)}).Error; err != nil {
		t.Fatal(err)
	}
	signIn, binder := tryStart(oidcSignIn)
	pending := cookie(callback(signIn, binder, "/sign-in?oidc=continue"), oidcPendingCookie)
	for _, input := range []string{"", "ABC-BAD-RECOVERY"} {
		rec := hit("POST", WebOIDCCompletePath, oidcRequest{Action: oidcSignIn, Factor: input}, pending)
		expect(rec, http.StatusUnauthorized)
		if len(rec.Result().Cookies()) != 0 {
			t.Fatal("failed local MFA issued browser cookies")
		}
	}
	success := hit("POST", WebOIDCCompletePath, oidcRequest{Action: oidcSignIn, Factor: codes[0]}, pending)
	expect(success, 204)
	ssoSession := localSession(success)
	firstIdentity, err := s.findSessionByToken(t.Context(), ssoSession[0].Value)
	if err != nil || firstIdentity.expiresAt.Sub(firstIdentity.createdAt) > time.Hour ||
		firstIdentity.expiresAt.Sub(firstIdentity.createdAt) < time.Hour-10*time.Second {
		t.Fatalf("external session should remain bounded by the provider's one-hour expiry: %v", err)
	}
	validateWebSessionCookies(t, success, firstIdentity.expiresAt)
	expect(hit("GET", "/api/v1/auth/me", nil, ssoSession...), 200)
	expect(hit("POST", WebOIDCCompletePath, oidcRequest{Action: oidcSignIn, Factor: codes[0]}, pending), http.StatusUnauthorized)
	var externalID string
	if err := db.QueryRow("SELECT external_identity_id FROM sessions WHERE external_identity_id <> ''").Scan(&externalID); err != nil || externalID == "" {
		t.Fatalf("external session was not bound to the linked identity: %v", err)
	}
	changedEmail := "new-local-identifier@example.test"
	rotated := hit("PATCH", "/api/v1/auth/credentials", accountCredentialChange{
		CurrentPassword: oidcLocalPassword, Factor: codes[1], Email: &changedEmail,
	}, ssoSession...)
	expect(rotated, 200)
	oldSSOSession := ssoSession
	ssoSession = localSession(rotated)
	expect(hit("GET", "/api/v1/auth/me", nil, oldSSOSession...), http.StatusUnauthorized)
	expect(hit("GET", "/api/v1/auth/me", nil, signedIn...), http.StatusUnauthorized)
	expect(hit("GET", "/api/v1/auth/me", nil, ssoSession...), 200)
	var rotatedExternalID string
	if err := db.QueryRow("SELECT external_identity_id FROM sessions").Scan(&rotatedExternalID); err != nil || rotatedExternalID != externalID {
		t.Fatalf("credential change lost its linked-provider revocation binding: %v", err)
	}

	// The provider still advertises the original email. Its linked subject
	// signs in as the same account without transferring the mailbox claim.
	settings := map[string]string{
		"VERSIONLAB_PUBLIC_URL":                   oidcFixtureOrigin,
		"VERSIONLAB_WEB_OIDC_ENABLED":             "true",
		"VERSIONLAB_WEB_OIDC_ISSUER":              provider.URL,
		"VERSIONLAB_WEB_OIDC_CLIENT_ID":           oidcFixtureClient,
		"VERSIONLAB_WEB_OIDC_CLIENT_SECRET":       oidcFixtureSecret,
		"VERSIONLAB_WEB_SESSION_LIFETIME_MINUTES": "5",
	}
	manager, err := instanceconfig.Open(filepath.Join(t.TempDir(), "versionlab.toml"), instanceconfig.Options{
		Getenv: func(key string) (string, bool) { value, found := settings[key]; return value, found },
	})
	if err != nil {
		t.Fatal(err)
	}
	s.instanceManager = manager
	providerSignIn, binder := tryStart(oidcSignIn)
	pendingProvider := cookie(callback(providerSignIn, binder, "/sign-in?oidc=continue"), oidcPendingCookie)
	providerSuccess := hit("POST", WebOIDCCompletePath, oidcRequest{Action: oidcSignIn, Factor: codes[2]}, pendingProvider)
	expect(providerSuccess, 204)
	proof := localSession(providerSuccess)
	shortIdentity, err := s.findSessionByToken(t.Context(), proof[0].Value)
	if err != nil || !shortIdentity.expiresAt.Equal(shortIdentity.createdAt.Add(5*time.Minute).Truncate(time.Second)) {
		t.Fatalf("external login did not honor the configured absolute limit: %v", err)
	}
	validateWebSessionCookies(t, providerSuccess, shortIdentity.expiresAt)
	providerMe := hit("GET", "/api/v1/auth/me", nil, proof...)
	expect(providerMe, 200)
	if user := decodeAuthUser(t, providerMe).User; user.ID != account || user.Email != changedEmail {
		t.Fatal("linked sign-in changed account ownership or restored the provider email")
	}

	newLocalSession := hit("POST", "/api/v1/auth/login", map[string]string{"email": changedEmail, "password": oidcLocalPassword, "mfa_code": codes[3]})
	expect(newLocalSession, 200)
	signedIn = localSession(newLocalSession)
	expect(hit("POST", webOIDCUnlinkPath, oidcRequest{Password: oidcLocalPassword, Factor: codes[4]}, signedIn...), 204)
	expect(hit("GET", "/api/v1/auth/me", nil, ssoSession...), http.StatusUnauthorized)
	expect(hit("GET", "/api/v1/auth/me", nil, signedIn...), 200)

	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM web_oidc_identities").Scan(&count); err != nil || count != 0 {
		t.Fatalf("identity was not deleted: %d %v", count, err)
	}
	expect(hit("POST", "/api/v1/auth/login", map[string]string{"email": changedEmail, "password": oidcLocalPassword, "mfa_code": codes[5]}), 200)
}
