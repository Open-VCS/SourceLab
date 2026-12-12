package ociregistry_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/pem"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// TestDistributionRepositoryScope evaluates the upstream operation boundary,
// not SourceLab ACLs. All data, keys and loopback listeners are disposable.
func TestDistributionRepositoryScope(t *testing.T) {
	binary := os.Getenv("SOURCELAB_TEST_DISTRIBUTION")
	if binary == "" {
		t.Skip("SOURCELAB_TEST_DISTRIBUTION is not set")
	}
	const origin = "https://registry.example.test"
	const realm = "https://forge.example.test/api/registry/token"
	const issuer = "sourcelab-registry-test"
	work := t.TempDir()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	cert := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: issuer},
		NotBefore: now.Add(-time.Minute), NotAfter: now.Add(time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature, BasicConstraintsValid: true, IsCA: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, cert, cert, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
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
	config := fmt.Sprintf(`version: 0.1
storage:
  filesystem:
    rootdirectory: %q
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
`, filepath.Join(work, "storage"), realm, origin, issuer, pemFile, address, origin)
	configFile := filepath.Join(work, "registry.yml")
	if err := os.WriteFile(configFile, []byte(config), 0600); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, "serve", configFile)
	log, err := os.Create(filepath.Join(work, "registry.log"))
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()
	cmd.Stdout, cmd.Stderr = log, log
	cmd.Env = []string{"OTEL_TRACES_EXPORTER=none", "OTEL_METRICS_EXPORTER=none"}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		cancel()
		_ = cmd.Wait()
		if t.Failed() {
			output, _ := os.ReadFile(log.Name())
			t.Logf("fixture registry output:\n%s", output)
		}
	}()

	transport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", address)
	}}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: time.Second}
	request := func(method, path, token, body, mediaType string) (int, http.Header, []byte, error) {
		req, err := http.NewRequestWithContext(ctx, method, "http://registry.example.test"+path, strings.NewReader(body))
		if err != nil {
			return 0, nil, nil, err
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if mediaType != "" {
			req.Header.Set("Content-Type", mediaType)
		}
		req.Header.Set("Accept", "application/vnd.oci.image.manifest.v1+json")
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

	var challenge string
	for {
		_, headers, _, err := request(http.MethodGet, "/v2/", "", "", "")
		if err == nil {
			challenge = headers.Get("WWW-Authenticate")
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("registry did not answer on its fixture loopback port")
		case <-time.After(50 * time.Millisecond):
		}
	}
	if !strings.Contains(challenge, `realm="`+realm+`"`) || !strings.Contains(challenge, `service="`+origin+`"`) {
		t.Fatalf("unexpected Bearer challenge: %s", challenge)
	}

	const a, b = "team-a/project/image", "team-b/project/image"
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
	pushA := sign(a, origin, "pull", "push")
	pullA := sign(a, origin, "pull")
	pushB := sign(b, origin, "pull", "push")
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
	manifest := fmt.Sprintf(`{"schemaVersion":2,"mediaType":%q,"config":{"mediaType":"application/vnd.oci.image.config.v1+json","size":%d,"digest":%q},"layers":[]}`, image, len(blob), digest)
	manifestPath := "/v2/" + a + "/manifests/"
	head := requireStatus(http.MethodPut, manifestPath+"test", pushA, manifest, image, http.StatusCreated)
	want := fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(manifest)))
	if got := head.Get("Docker-Content-Digest"); got != want {
		t.Fatalf("manifest digest %s; want %s", got, want)
	}
	requireStatus(http.MethodGet, manifestPath+want, pullA, "", "", http.StatusOK)
	requireStatus(http.MethodGet, manifestPath+want, pushB, "", "", http.StatusUnauthorized)
}
