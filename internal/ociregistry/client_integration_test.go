package ociregistry_test

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/ociregistry"
)

const (
	registryFixtureHost = "registry.oci-fixture.test"
	forgeFixtureHost    = "forge.oci-fixture.test"
)

// The optional real-client lane runs only on disposable CI runners whose
// loopback DNS and local Docker/Podman installations have been prepared.
func clientFixtureTLS(t *testing.T, pemPath string) *tls.Config {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	cert := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: registryFixtureHost},
		DNSNames: []string{registryFixtureHost, forgeFixtureHost}, IPAddresses: []net.IP{net.ParseIP("127.0.0.1")},
		NotBefore: now.Add(-time.Minute), NotAfter: now.Add(time.Hour),
		BasicConstraintsValid: true, IsCA: true, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
	}
	der, err := x509.CreateCertificate(rand.Reader, cert, cert, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pemPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}
	return &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}, MinVersion: tls.VersionTLS12}
}

func fixtureOrigin(t *testing.T, server *httptest.Server, host string) string {
	t.Helper()
	origin, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	if host != "" {
		origin.Host = net.JoinHostPort(host, origin.Port())
	}
	return origin.String()
}

func qualifyOCIClients(t *testing.T, origin, certFile, image string, writer, reader ociregistry.IssuedCredential) {
	t.Helper()
	if os.Getenv("SOURCELAB_TEST_OCI_CLIENTS") != "1" {
		return
	}
	parsed, err := url.Parse(origin)
	if err != nil || parsed.Hostname() != registryFixtureHost {
		t.Fatal("refusing a non-fixture registry for the client smoke test")
	}
	for _, name := range []string{"docker", "podman", "sudo"} {
		if _, err := exec.LookPath(name); err != nil {
			t.Fatalf("real OCI client lane requires %s", name)
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 120*time.Second)
	defer cancel()
	sudo := func(args ...string) {
		t.Helper()
		out, err := exec.CommandContext(ctx, "sudo", append([]string{"-n"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("prepare disposable Docker trust: %v: %s", err, out)
		}
	}
	dockerDir := filepath.Join("/etc/docker/certs.d", parsed.Host)
	sudo("mkdir", "-p", "/etc/docker/certs.d")
	sudo("mkdir", dockerDir)
	t.Cleanup(func() {
		_ = exec.Command("sudo", "-n", "rm", filepath.Join(dockerDir, "ca.crt")).Run()
		_ = exec.Command("sudo", "-n", "rmdir", dockerDir).Run()
	})
	sudo("install", "-m", "0644", certFile, filepath.Join(dockerDir, "ca.crt"))

	root := t.TempDir()
	tarPath := filepath.Join(root, "payload.tar")
	var payload bytes.Buffer
	tw := tar.NewWriter(&payload)
	const content = "SourceLab OCI client fixture\n"
	if err := tw.WriteHeader(&tar.Header{Name: "fixture.txt", Mode: 0o644, Size: int64(len(content))}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write([]byte(content)); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tarPath, payload.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	podmanCerts := filepath.Join(root, "containers", "certs.d", parsed.Host)
	if err := os.MkdirAll(podmanCerts, 0o700); err != nil {
		t.Fatal(err)
	}
	cert, err := os.ReadFile(certFile)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(podmanCerts, "ca.crt"), cert, 0o600); err != nil {
		t.Fatal(err)
	}

	for _, engine := range []string{"docker", "podman"} {
		t.Run(engine, func(t *testing.T) {
			tag := parsed.Host + "/" + image + ":client-" + engine
			temp := t.TempDir()
			env := append(os.Environ(), "SSL_CERT_FILE="+certFile, "XDG_CONFIG_HOME="+root,
				"DOCKER_CONFIG="+temp, "REGISTRY_AUTH_FILE="+filepath.Join(temp, "auth.json"),
				"NO_PROXY=localhost,127.0.0.1,"+registryFixtureHost+","+forgeFixtureHost)
			base := []string{"--host", "unix:///var/run/docker.sock"}
			if engine == "podman" {
				// Podman uses Unix sockets under runroot and enforces a
				// 50-character ceiling independent of the storage path.
				runRoot, err := os.MkdirTemp("/tmp", "sloci-")
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = os.RemoveAll(runRoot) })
				base = []string{"--root", filepath.Join(temp, "storage"), "--runroot", runRoot, "--storage-driver=vfs"}
			}
			run := func(secret string, args ...string) ([]byte, error) {
				if engine == "podman" && (args[0] == "login" || args[0] == "push" || args[0] == "pull") {
					args = append([]string{args[0], "--cert-dir", podmanCerts}, args[1:]...)
				}
				params := append(append([]string{}, base...), args...)
				cmd := exec.CommandContext(ctx, engine, params...)
				cmd.Env = env
				if secret != "" {
					cmd.Stdin = strings.NewReader(secret + "\n")
				}
				out, err := cmd.CombinedOutput()
				for _, credential := range []ociregistry.IssuedCredential{writer, reader} {
					out = bytes.ReplaceAll(out, []byte(credential.Secret), []byte("[redacted]"))
				}
				return out, err
			}
			must := func(secret string, args ...string) string {
				t.Helper()
				out, err := run(secret, args...)
				if err != nil {
					t.Fatalf("%s %s: %v: %s", engine, args[0], err, out)
				}
				return strings.TrimSpace(string(out))
			}
			if engine == "podman" && must("", "info", "--format", "{{.Host.Security.Rootless}}") != "true" {
				t.Fatal("Podman was not running rootless")
			}
			must(writer.Secret, "login", "--username", writer.ID, "--password-stdin", parsed.Host)
			must("", "import", tarPath, tag)
			t.Cleanup(func() { _, _ = run("", "image", "rm", tag) })
			before := must("", "image", "inspect", "--format", "{{.Id}}", tag)
			must("", "push", tag)
			must("", "image", "rm", tag)
			must(reader.Secret, "login", "--username", reader.ID, "--password-stdin", parsed.Host)
			must("", "pull", tag)
			if after := must("", "image", "inspect", "--format", "{{.Id}}", tag); after != before {
				t.Fatal("pushed and pulled image IDs differ")
			}
			if out, err := run("", "push", tag); err == nil ||
				!strings.Contains(strings.ToLower(string(out)), "denied") && !strings.Contains(strings.ToLower(string(out)), "unauthorized") {
				t.Fatalf("pull-only client did not deny a push: %v %s", err, out)
			}
		})
	}
}
