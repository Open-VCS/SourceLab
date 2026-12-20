package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/instance"
	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/ociregistry"
	"github.com/Open-VCS/SourceLab/internal/store"
	"github.com/golang-jwt/jwt/v5"
)

func TestConfiguredRegistryRealmHonorsInstancePolicy(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	sql, err := store.Open(ctx, "sqlite://"+filepath.Join(root, "registry.db")+"?mode=rwc")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sql.Close() })
	if err := store.Migrate(ctx, sql); err != nil {
		t.Fatal(err)
	}
	if issuer, err := openRegistryIssuer(sql, nil); issuer != nil || err != nil {
		t.Fatal("registry must be disabled by default")
	}
	now := time.Now()
	certPath, keyPath := fixtureRegistrySigningFiles(t, root)
	if err := os.Chmod(keyPath, 0o644); err != nil {
		t.Fatal(err)
	}
	const service = "https://registry.fixture.test:5443"
	manager, err := instanceconfig.Open(filepath.Join(root, "sourcelab.toml"), instanceconfig.Options{
		Seed: map[string]any{"server.public_url": "https://forge.fixture.test", "registry.origin": service,
			"registry.signing_certificate_file": certPath, "registry.signing_key_file": keyPath},
		Getenv: func(string) (string, bool) { return "", false },
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := openRegistryIssuer(sql, manager); err == nil {
		t.Fatal("world-readable signing key accepted")
	}
	if err := os.Chmod(keyPath, 0o600); err != nil {
		t.Fatal(err)
	}
	issuer, err := openRegistryIssuer(sql, manager)
	if err != nil {
		t.Fatal(err)
	}
	handle, err := registryTokenRealm(issuer, sql, manager)
	if err != nil {
		t.Fatal(err)
	}
	var (
		user = "2f9fba28-612a-4adc-9c79-438f3c2eedff"
		repo = "52af5ddc-cd57-4acc-9ba9-0e3b049eb2fb"
	)
	if _, err := sql.Exec("INSERT INTO users(id,username,email,created_at) VALUES (?,?,?,'now')", user, "owner", "owner@example.test"); err != nil {
		t.Fatal(err)
	}
	if _, err := sql.Exec(`INSERT INTO repositories(id,project_id,storage_id,owner_id,slug,visibility,lore_repository_id,lore_remote_name,provisioning_state,created_at)
		VALUES (?,?,?,?,'registry','public','native-id','owner/registry','active','now')`, repo, repo, repo, user); err != nil {
		t.Fatal(err)
	}
	orm, err := store.OpenGORMFromDB(sql)
	if err != nil {
		t.Fatal(err)
	}
	issued, err := ociregistry.CreateCredential(ctx, orm, repo, user, ociregistry.NewCredential{Name: "fixture", Days: 1}, now)
	if err != nil {
		t.Fatal(err)
	}
	call := func(authenticated bool, expected int) {
		t.Helper()
		params := url.Values{"service": {service}, "scope": {"repository:r/" + repo + "/app:pull"}}
		req := httptest.NewRequest(http.MethodGet, registryTokenPath+"?"+params.Encode(), nil)
		if authenticated {
			req.SetBasicAuth(issued.ID, issued.Secret)
		}
		result := httptest.NewRecorder()
		handle.ServeHTTP(result, req)
		if result.Code != expected {
			t.Fatalf("registry authenticated=%v: status %d; want %d", authenticated, result.Code, expected)
		}
	}
	update := func(changes map[string]json.RawMessage) {
		t.Helper()
		if _, err := manager.Update(manager.Snapshot().Revision, changes); err != nil {
			t.Fatal(err)
		}
	}
	update(map[string]json.RawMessage{instance.ConfigAuthenticationRequired: json.RawMessage("false")})
	call(false, 200)
	call(true, 200)
	update(map[string]json.RawMessage{instance.ConfigAuthenticationRequired: json.RawMessage("true")})
	call(false, 401)
	call(true, 200)
	update(map[string]json.RawMessage{
		instanceconfig.WebPolicyRequiredKey: json.RawMessage("true"),
		instanceconfig.WebPolicyMarkdownKey: json.RawMessage(`"# Registry policy"`),
	})
	call(true, 401)
	if _, err := sql.Exec("INSERT INTO web_policy_acceptances(user_id,revision,accepted_at) VALUES (?,?,?)", user, manager.WebPolicy().Revision, now.Unix()); err != nil {
		t.Fatal(err)
	}
	call(true, 200)
	if _, err := sql.Exec("UPDATE users SET suspended=TRUE WHERE id=?", user); err != nil {
		t.Fatal(err)
	}
	call(true, 401)
}

func fixtureRegistrySigningFiles(t *testing.T, root string) (string, string) {
	t.Helper()
	now := time.Now()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	cert := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: ociregistry.IssuerName}, NotBefore: now.Add(-time.Minute),
		NotAfter: now.Add(time.Hour), KeyUsage: x509.KeyUsageDigitalSignature, BasicConstraintsValid: true, IsCA: true}
	der, err := x509.CreateCertificate(rand.Reader, cert, cert, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	certPath, keyPath := filepath.Join(root, "registry.crt"), filepath.Join(root, "registry.key")
	if err := os.WriteFile(certPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyPath, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}), 0o600); err != nil {
		t.Fatal(err)
	}
	return certPath, keyPath
}

func TestOfficialNativeRepositoryRegistryCredential(t *testing.T) {
	binary, server := os.Getenv("SOURCELAB_TEST_LORE"), os.Getenv("SOURCELAB_TEST_LORESERVER")
	if binary == "" || server == "" {
		t.Skip("official Lore tools are not configured")
	}
	const registryOrigin = "https://registry.fixture.test:5443"
	d := startMirrorInstanceWithAuthAndWeb(t, binary, server, false, "", func(root, localURL string) (string, string, http.RoundTripper) {
		target, err := url.Parse(localURL)
		if err != nil {
			t.Fatal(err)
		}
		proxy := httptest.NewTLSServer(httputil.NewSingleHostReverseProxy(target))
		t.Cleanup(proxy.Close)
		cert, key := fixtureRegistrySigningFiles(t, root)
		// Keep the supervised native test daemon's auth routes on their own
		// loopback listener; the public HTTPS proxy is only the browser/OCI realm.
		extra := fmt.Sprintf("\n[authentication]\nlore_auth_url = %q\nlore_discovery_issuer = %q\nlore_jwks_url = %q\n", localURL, localURL, localURL+"/.well-known/jwks.json")
		extra += fmt.Sprintf("\n[registry]\norigin = %q\nsigning_certificate_file = %q\nsigning_key_file = %q\n", registryOrigin, cert, key)
		return proxy.URL, extra, proxy.Client().Transport
	})
	repo := d.create(t, "registry-native")
	d.seed(t, repo, "readme.txt", []byte("Official native Lore repository"))
	path := "/api/v1/repos/" + repo.ID + "/registry-credentials"
	status, raw := d.owner.request(t, http.MethodPost, path, ociregistry.NewCredential{Name: "disposable build", Days: 1, Push: true})
	var issued ociregistry.IssuedCredential
	if status != http.StatusCreated || json.Unmarshal(raw, &issued) != nil || issued.Secret == "" {
		t.Fatalf("cannot issue registry credential on real SourceLab: HTTP %d (redacted)", status)
	}
	query := url.Values{"service": {registryOrigin}, "scope": {"repository:r/" + repo.ID + "/image:pull,push"}}
	exchange := func(withCredential bool, status int) []byte {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, d.webURL+registryTokenPath+"?"+query.Encode(), nil)
		if err != nil {
			t.Fatal(err)
		}
		if withCredential {
			req.SetBasicAuth(issued.ID, issued.Secret)
		}
		res, err := (&http.Client{Transport: d.owner.http.Transport, Timeout: 5 * time.Second}).Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		body, err := io.ReadAll(io.LimitReader(res.Body, 8192))
		if err != nil || res.StatusCode != status || strings.Contains(string(body), issued.Secret) {
			t.Fatalf("unexpected production exchange response: HTTP %d, want %d, read %v", res.StatusCode, status, err)
		}
		return body
	}
	var exchanged struct{ Token string }
	if err := json.Unmarshal(exchange(true, 200), &exchanged); err != nil {
		t.Fatal(err)
	}
	pemBytes, err := os.ReadFile(filepath.Join(d.root, "registry.crt"))
	if err != nil {
		t.Fatal(err)
	}
	block, _ := pem.Decode(pemBytes)
	if block == nil {
		t.Fatal("invalid disposable registry certificate")
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := jwt.Parse(exchanged.Token, func(*jwt.Token) (any, error) { return cert.PublicKey, nil },
		jwt.WithValidMethods([]string{"ES256"}), jwt.WithIssuer(ociregistry.IssuerName), jwt.WithAudience(registryOrigin))
	if err != nil {
		t.Fatalf("production registry token did not verify: %v", err)
	}
	access, err := json.Marshal(parsed.Claims.(jwt.MapClaims)["access"])
	if err != nil || !strings.Contains(string(access), "r/"+repo.ID+"/image") || !strings.Contains(string(access), "push") {
		t.Fatal("production token did not grant expected scoped access")
	}
	status, _ = d.owner.request(t, http.MethodDelete, path+"/"+issued.ID, nil)
	if status != http.StatusNoContent {
		t.Fatalf("revoke OCI credential: %d", status)
	}
	exchange(true, 401)
}
