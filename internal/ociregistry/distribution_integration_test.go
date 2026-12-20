package ociregistry_test

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/ociregistry"
	"github.com/golang-jwt/jwt/v5"
)

// TestDistributionRepositoryScope exchanges tokens through SourceLab's live
// ACL query, then evaluates the operation boundary in the upstream engine.
// All data, keys, and listeners are disposable.
func TestDistributionRepositoryScope(t *testing.T) {
	binary := os.Getenv("SOURCELAB_TEST_DISTRIBUTION")
	if binary == "" {
		t.Skip("SOURCELAB_TEST_DISTRIBUTION is not set")
	}
	const issuer = ociregistry.IssuerName
	work := t.TempDir()
	key, der := signingIdentity(t)
	orm, _ := registryIdentityFixture(t)
	pemFile := filepath.Join(work, "issuer.pem")
	if err := os.WriteFile(pemFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0600); err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	registry := httptest.NewUnstartedServer(httputil.NewSingleHostReverseProxy(&url.URL{Scheme: "http", Host: address}))
	certFile := filepath.Join(work, "https-root.pem")
	var registryHost, forgeHost string
	if os.Getenv("SOURCELAB_TEST_OCI_CLIENTS") == "1" {
		registry.TLS = clientFixtureTLS(t, certFile)
		registryHost, forgeHost = registryFixtureHost, forgeFixtureHost
	}
	registry.StartTLS()
	t.Cleanup(registry.Close)
	origin := fixtureOrigin(t, registry, registryHost)
	authority, err := ociregistry.NewIssuer(orm, origin, der, key)
	if err != nil {
		t.Fatal(err)
	}
	exchange := authority.Exchange(ociregistry.VerifyCredentialFromStore(orm))
	realmMux := http.NewServeMux()
	realmMux.Handle("/api/v1/registry/token", exchange)
	forge := httptest.NewUnstartedServer(realmMux)
	if registryHost != "" {
		forge.TLS = registry.TLS.Clone()
	}
	forge.StartTLS()
	t.Cleanup(forge.Close)
	realm := fixtureOrigin(t, forge, forgeHost) + "/api/v1/registry/token"
	now := time.Now()
	credential := func(repo, user string, push bool) ociregistry.IssuedCredential {
		t.Helper()
		issued, err := ociregistry.CreateCredential(t.Context(), orm, repo, user, ociregistry.NewCredential{
			Name: "disposable test", Days: 1, Push: push,
		}, now)
		if err != nil {
			t.Fatal(err)
		}
		return issued
	}
	alice, reader, bob := credential(repositoryA, "alice", true), credential(repositoryA, "reader", false), credential(repositoryB, "bob", true)
	storage, storageEnv, restoreStorage := registryStorage(t, work)
	configFor := func(storage string) string {
		return fmt.Sprintf(`version: 0.1
storage:
%s
auth:
  token:
    realm: %q
    service: %q
    issuer: %q
    rootcertbundle: %q
http:
  net: tcp
  addr: %q
  host: %q
  relativeurls: true
`, storage, realm, origin, issuer, pemFile, address, origin)
	}
	configFile := filepath.Join(work, "registry.yml")
	if err := os.WriteFile(configFile, []byte(configFor(storage)), 0600); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Minute)
	defer cancel()
	log, err := os.Create(filepath.Join(work, "registry.log"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = log.Close()
		if t.Failed() {
			output, _ := os.ReadFile(log.Name())
			t.Logf("fixture registry output:\n%s", output)
		}
	})
	start := func() *exec.Cmd {
		t.Helper()
		cmd := exec.CommandContext(ctx, binary, "serve", configFile)
		cmd.Stdout, cmd.Stderr = log, log
		cmd.Env = append([]string{"OTEL_TRACES_EXPORTER=none", "OTEL_METRICS_EXPORTER=none"}, storageEnv...)
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if cmd.ProcessState == nil {
				_ = cmd.Process.Kill()
				_ = cmd.Wait()
			}
		})
		return cmd
	}
	current := start()

	client := registry.Client()
	client.Timeout = time.Second
	request := func(method, path, token, body, mediaType string) (int, http.Header, []byte, error) {
		req, err := http.NewRequestWithContext(ctx, method, origin+path, strings.NewReader(body))
		if err != nil {
			return 0, nil, nil, err
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if mediaType != "" {
			req.Header.Set("Content-Type", mediaType)
		}
		req.Header.Set("Accept", "application/vnd.oci.image.manifest.v1+json, application/vnd.oci.image.index.v1+json")
		res, err := client.Do(req)
		if err != nil {
			return 0, nil, nil, err
		}
		defer res.Body.Close()
		data, err := io.ReadAll(io.LimitReader(res.Body, 8192))
		return res.StatusCode, res.Header, data, err
	}
	requireStatus := func(method, path, token, body, mediaType string, want int) http.Header {
		t.Helper()
		status, headers, data, err := request(method, path, token, body, mediaType)
		if err != nil || status != want {
			t.Fatalf("%s %s: status %d, error %v, body %s; want %d", method, path, status, err, data, want)
		}
		return headers
	}

	waitReady := func() {
		t.Helper()
		for {
			_, headers, _, err := request(http.MethodGet, "/v2/", "", "", "")
			challenge := headers.Get("WWW-Authenticate")
			if err == nil && strings.Contains(challenge, `realm="`+realm+`"`) && strings.Contains(challenge, `service="`+origin+`"`) {
				return
			}
			select {
			case <-ctx.Done():
				t.Fatalf("registry did not return the configured Bearer challenge: %s", challenge)
			case <-time.After(50 * time.Millisecond):
			}
		}
	}
	waitReady()

	const a, b = imageA, imageB
	sign := func(name, audience string, actions ...string) string {
		t.Helper()
		token := jwt.NewWithClaims(jwt.SigningMethodES256, jwt.MapClaims{
			"iss": issuer, "sub": "fixture", "aud": audience, "exp": now.Add(5 * time.Minute).Unix(),
			"iat": now.Unix(), "nbf": now.Add(-time.Second).Unix(),
			"access": []map[string]any{{"type": "repository", "name": name, "actions": actions}},
		})
		token.Header["x5c"] = []string{base64.StdEncoding.EncodeToString(der)}
		signed, err := token.SignedString(key)
		if err != nil {
			t.Fatal(err)
		}
		return signed
	}
	exchangeOverTLS := func(credential ociregistry.IssuedCredential, want int, scopes ...string) string {
		t.Helper()
		query := url.Values{"service": {origin}, "scope": scopes, "offline_token": {"true"}}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, realm+"?"+query.Encode(), nil)
		if err != nil {
			t.Fatal(err)
		}
		req.SetBasicAuth(credential.ID, credential.Secret)
		res, err := forge.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if res.StatusCode != want {
			t.Fatalf("HTTPS token exchange status %d, want %d", res.StatusCode, want)
		}
		if want != http.StatusOK {
			return ""
		}
		var token struct{ Token string }
		if err := json.NewDecoder(res.Body).Decode(&token); err != nil || token.Token == "" {
			t.Fatalf("read registry token: %v", err)
		}
		return token.Token
	}
	pushA := exchangeOverTLS(alice, http.StatusOK, "repository:"+a+":pull,push")
	pullA := exchangeOverTLS(reader, http.StatusOK, "repository:"+a+":pull,push")
	pushB := exchangeOverTLS(bob, http.StatusOK, "repository:"+b+":pull,push", "repository:"+a+":pull", "registry:catalog:*")
	const blob = `{"architecture":"amd64","os":"linux","rootfs":{"type":"layers","diff_ids":[]}}`
	digest := fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(blob)))
	uploadPath := "/v2/" + a + "/blobs/uploads/"
	headers := requireStatus(http.MethodPost, uploadPath, pushA, "", "", http.StatusAccepted)
	location := headers.Get("Location")
	if !strings.HasPrefix(location, origin+uploadPath) {
		t.Fatalf("upload Location should stay on the public registry origin: %s", location)
	}
	requireStatus(http.MethodPut, strings.TrimPrefix(location, origin)+"&digest="+digest, pushA, blob, "application/octet-stream", http.StatusCreated)
	requireStatus(http.MethodGet, "/v2/"+a+"/blobs/"+digest, pullA, "", "", http.StatusOK)
	requireStatus(http.MethodGet, "/v2/"+a+"/blobs/"+digest, pushB, "", "", http.StatusUnauthorized)
	requireStatus(http.MethodGet, "/v2/"+a+"/blobs/"+digest, "", "", "", http.StatusUnauthorized)
	requireStatus(http.MethodGet, "/v2/"+a+"/blobs/"+digest, sign(a, "other-registry", "pull"), "", "", http.StatusUnauthorized)
	requireStatus(http.MethodPost, uploadPath, pullA, "", "", http.StatusUnauthorized)
	requireStatus(http.MethodGet, "/v2/_catalog", pushA, "", "", http.StatusUnauthorized)
	requireStatus(http.MethodPost, "/v2/"+b+"/blobs/uploads/?mount="+digest+"&from="+a, pushB, "", "", http.StatusUnauthorized)

	const image = "application/vnd.oci.image.manifest.v1+json"
	manifestForBlob := func(data, digest string) string {
		return fmt.Sprintf(`{"schemaVersion":2,"mediaType":%q,"config":{"mediaType":"application/vnd.oci.image.config.v1+json","size":%d,"digest":%q},"layers":[]}`, image, len(data), digest)
	}
	manifest := manifestForBlob(blob, digest)
	manifestPath := "/v2/" + a + "/manifests/"
	head := requireStatus(http.MethodPut, manifestPath+"test", pushA, manifest, image, http.StatusCreated)
	want := fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(manifest)))
	if got := head.Get("Docker-Content-Digest"); got != want {
		t.Fatalf("manifest digest %s; want %s", got, want)
	}
	requireStatus(http.MethodGet, manifestPath+want, pullA, "", "", http.StatusOK)
	requireStatus(http.MethodGet, manifestPath+want, pushB, "", "", http.StatusUnauthorized)

	armBlob := strings.Replace(blob, "amd64", "arm64", 1)
	armDigest := fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(armBlob)))
	armUpload := requireStatus(http.MethodPost, uploadPath, pushA, "", "", http.StatusAccepted).Get("Location")
	requireStatus(http.MethodPut, strings.TrimPrefix(armUpload, origin)+"&digest="+armDigest, pushA, armBlob, "application/octet-stream", http.StatusCreated)
	armManifest := manifestForBlob(armBlob, armDigest)
	armManifestDigest := fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(armManifest)))
	requireStatus(http.MethodPut, manifestPath+"test-arm64", pushA, armManifest, image, http.StatusCreated)
	const indexType = "application/vnd.oci.image.index.v1+json"
	index := fmt.Sprintf(`{"schemaVersion":2,"mediaType":%q,"manifests":[
		{"mediaType":%q,"digest":%q,"size":%d,"platform":{"architecture":"amd64","os":"linux"}},
		{"mediaType":%q,"digest":%q,"size":%d,"platform":{"architecture":"arm64","os":"linux"}}
	]}`, indexType, image, want, len(manifest), image, armManifestDigest, len(armManifest))
	indexDigest := fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(index)))
	if got := requireStatus(http.MethodPut, manifestPath+"multi-arch", pushA, index, indexType, http.StatusCreated).Get("Docker-Content-Digest"); got != indexDigest {
		t.Fatalf("index digest changed during upload: %s", got)
	}
	assertIndex := func(token string) {
		t.Helper()
		status, headers, data, err := request(http.MethodGet, manifestPath+indexDigest, token, "", "")
		if err != nil || status != http.StatusOK || headers.Get("Content-Type") != indexType || string(data) != index {
			t.Fatalf("read OCI index: status %d, error %v, media type %q", status, err, headers.Get("Content-Type"))
		}
	}
	assertIndex(pullA)
	requireStatus(http.MethodGet, manifestPath+indexDigest, pushB, "", "", http.StatusUnauthorized)

	// Inspect the real registry using the same read-only browser service as
	// production, with only the disposable test CA added to its transport.
	inspect := func(actor, repo, image, ref string) (ociregistry.ManifestMetadata, error) {
		return ociregistry.InspectManifestWithFixtureTLS(t, authority, registry, actor, repo, image, ref)
	}
	inspected, err := inspect("reader", repositoryA, strings.TrimPrefix(a, "r/"+repositoryA+"/"), "multi-arch")
	if err != nil || inspected.Digest != indexDigest || inspected.MediaType != indexType || inspected.Size == nil || *inspected.Size != int64(len(index)) {
		t.Fatalf("manifest inspection did not return exact upstream headers: %+v, %v", inspected, err)
	}
	inspected, err = inspect("reader", repositoryA, strings.TrimPrefix(a, "r/"+repositoryA+"/"), want)
	if err != nil || inspected.Digest != want || inspected.MediaType != image {
		t.Fatalf("digest-pinned manifest inspection failed: %+v, %v", inspected, err)
	}
	if _, err := inspect("bob", repositoryA, strings.TrimPrefix(a, "r/"+repositoryA+"/"), "multi-arch"); !errors.Is(err, ociregistry.ErrCredentialDenied) {
		t.Fatalf("another repository's owner could inspect a private manifest: %v", err)
	}
	if _, err := inspect("reader", repositoryA, strings.TrimPrefix(a, "r/"+repositoryA+"/"), "no-such-tag"); !errors.Is(err, ociregistry.ErrManifestAbsent) {
		t.Fatalf("missing manifest was not distinguished: %v", err)
	}

	qualifyOCIClients(t, origin, certFile, a, alice, reader)
	revoked, err := ociregistry.RevokeCredential(t.Context(), orm, repositoryA, alice.ID, time.Now())
	if err != nil || !revoked {
		t.Fatalf("revoke OCI credential: %v %v", revoked, err)
	}
	exchangeOverTLS(alice, http.StatusUnauthorized, "repository:"+a+":pull,push")

	// Restart the unmodified process without changing its authentication
	// configuration or object store. Both exact bytes and tenancy must survive.
	if err := current.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = current.Wait()
	current = start()
	waitReady()
	pullA = exchangeOverTLS(reader, http.StatusOK, "repository:"+a+":pull")
	assertIndex(pullA)
	requireStatus(http.MethodGet, manifestPath+want, pullA, "", "", http.StatusOK)
	requireStatus(http.MethodGet, manifestPath+want, pushB, "", "", http.StatusUnauthorized)
	status, _, storedBlob, err := request(http.MethodGet, "/v2/"+a+"/blobs/"+digest, pullA, "", "")
	if err != nil || status != http.StatusOK || string(storedBlob) != blob {
		t.Fatalf("registry restart lost blob contents: status %d error %v", status, err)
	}
	// The object-store rehearsal restores an offline copy to a distinct
	// prefix and starts the registry there. Never copy a live writer.
	if restoreStorage != nil {
		if err := current.Process.Kill(); err != nil {
			t.Fatal(err)
		}
		_ = current.Wait()
		if err := os.WriteFile(configFile, []byte(configFor(restoreStorage())), 0600); err != nil {
			t.Fatal(err)
		}
		start()
		waitReady()
		assertIndex(pullA)
		requireStatus(http.MethodGet, manifestPath+indexDigest, pushB, "", "", http.StatusUnauthorized)
		status, _, restoredBlob, err := request(http.MethodGet, "/v2/"+a+"/blobs/"+digest, pullA, "", "")
		if err != nil || status != http.StatusOK || string(restoredBlob) != blob {
			t.Fatalf("S3 offline copy lost blob contents: status %d error %v", status, err)
		}
	}
}
