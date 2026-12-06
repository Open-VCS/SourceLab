package internaltls

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"net"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestManualServesComputedChainAndOnlyRoots(t *testing.T) {
	now := time.Now()
	root := newTestCA(t, "Test Root", nil, now.Add(-time.Hour), now.Add(24*time.Hour))
	intermediate := newTestCA(t, "Test Intermediate", root, now.Add(-time.Hour), now.Add(24*time.Hour))
	leafPEM, keyPEM := newTestLeaf(t, intermediate, []string{"svc.example.com"}, nil, now.Add(-time.Hour), now.Add(24*time.Hour))
	leaf := parsePEMCertificate(t, leafPEM)

	dir := t.TempDir()
	certPath := filepath.Join(dir, "server.crt")
	keyPath := filepath.Join(dir, "server.key")
	caPath := filepath.Join(dir, "ca.crt")
	writeTestFile(t, certPath, append(leafPEM, pemCertificate(intermediate.cert)...))
	writeTestFile(t, keyPath, keyPEM)
	// Deliberately bundle the root, intermediate and leaf in the CA file: the
	// returned trust bundle must contain only the self-signed root.
	trustInput := append(pemCertificate(root.cert), pemCertificate(intermediate.cert)...)
	trustInput = append(trustInput, leafPEM...)
	writeTestFile(t, caPath, trustInput)

	cfg, caPEM, err := Manual(Files{CertFile: certPath, KeyFile: keyPath, CAFile: caPath}, []string{"svc.example.com"})
	if err != nil {
		t.Fatal(err)
	}
	if cfg == nil || len(cfg.Certificates) != 1 {
		t.Fatalf("config = %+v", cfg)
	}
	served := cfg.Certificates[0]
	if served.Leaf == nil || !bytes.Equal(served.Leaf.Raw, leaf.Raw) {
		t.Fatal("leaf was not attached to the serving certificate")
	}
	if served.PrivateKey == nil {
		t.Fatal("private key was not attached to the serving certificate")
	}
	if len(served.Certificate) != 2 {
		t.Fatalf("served chain length = %d, want leaf + 1 intermediate", len(served.Certificate))
	}
	if !bytes.Equal(served.Certificate[0], leaf.Raw) {
		t.Fatal("served chain does not start with the leaf")
	}
	if !bytes.Equal(served.Certificate[1], intermediate.cert.Raw) {
		t.Fatal("served chain does not contain the computed intermediate")
	}
	if bytes.Contains(caPEM, intermediate.cert.Raw) {
		t.Fatal("intermediate was included in the child-trust bundle")
	}
	if bytes.Contains(caPEM, leaf.Raw) {
		t.Fatal("leaf was included in the child-trust bundle")
	}

	roots := parseAllPEMCertificates(t, caPEM)
	if len(roots) != 1 {
		t.Fatalf("trust bundle roots = %d, want 1", len(roots))
	}
	if !bytes.Equal(roots[0].Raw, root.cert.Raw) {
		t.Fatal("trust bundle does not contain the root")
	}
	if !roots[0].IsCA || !isSelfSigned(roots[0]) {
		t.Fatal("trust bundle contains a non-root certificate")
	}

	// The returned config and trust bundle must actually complete a handshake.
	handshakeWithTrust(t, cfg, caPEM, "svc.example.com")
}

func TestManualFromPreparedMaterial(t *testing.T) {
	dir := t.TempDir()
	hosts := []string{"svc.example.com"}
	if _, _, err := Prepare(dir, hosts); err != nil {
		t.Fatal(err)
	}
	cfg, caPEM, err := Manual(Files{
		CertFile: filepath.Join(dir, certFile),
		KeyFile:  filepath.Join(dir, keyFile),
		CAFile:   filepath.Join(dir, caCertFile),
	}, hosts)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(caPEM, readFile(t, filepath.Join(dir, caCertFile))) {
		t.Fatal("Manual trust bundle differs from the generated CA")
	}
	if len(cfg.Certificates) != 1 || len(cfg.Certificates[0].Certificate) != 1 {
		t.Fatalf("served chain = %d/%d, want a single leaf", len(cfg.Certificates), len(cfg.Certificates[0].Certificate))
	}
	handshakeWithTrust(t, cfg, caPEM, "svc.example.com")
}

func TestManualRequiresAllFiles(t *testing.T) {
	dir := t.TempDir()
	hosts := []string{"svc.example.com"}
	if _, _, err := Prepare(dir, hosts); err != nil {
		t.Fatal(err)
	}
	base := Files{
		CertFile: filepath.Join(dir, certFile),
		KeyFile:  filepath.Join(dir, keyFile),
		CAFile:   filepath.Join(dir, caCertFile),
	}
	cases := []struct {
		name  string
		files Files
	}{
		{"missing certificate", Files{KeyFile: base.KeyFile, CAFile: base.CAFile}},
		{"missing key", Files{CertFile: base.CertFile, CAFile: base.CAFile}},
		{"missing CA", Files{CertFile: base.CertFile, KeyFile: base.KeyFile}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg, caPEM, err := Manual(tc.files, hosts)
			if err == nil {
				t.Fatal("Manual accepted incomplete input")
			}
			if !strings.Contains(err.Error(), "requires") {
				t.Fatalf("error = %v, want required-input detail", err)
			}
			if cfg != nil || caPEM != nil {
				t.Fatalf("Manual returned material with an error: %v %v", cfg, caPEM)
			}
		})
	}
}

func TestManualRejectsCAFileWithoutSelfSignedRoot(t *testing.T) {
	now := time.Now()
	root := newTestCA(t, "Test Root", nil, now.Add(-time.Hour), now.Add(24*time.Hour))
	intermediate := newTestCA(t, "Test Intermediate", root, now.Add(-time.Hour), now.Add(24*time.Hour))
	leafPEM, keyPEM := newTestLeaf(t, intermediate, []string{"svc.example.com"}, nil, now.Add(-time.Hour), now.Add(24*time.Hour))

	dir := t.TempDir()
	certPath := filepath.Join(dir, "server.crt")
	keyPath := filepath.Join(dir, "server.key")
	caPath := filepath.Join(dir, "ca.crt")
	writeTestFile(t, certPath, append(leafPEM, pemCertificate(intermediate.cert)...))
	writeTestFile(t, keyPath, keyPEM)
	writeTestFile(t, caPath, pemCertificate(intermediate.cert))

	cfg, caPEM, err := Manual(Files{CertFile: certPath, KeyFile: keyPath, CAFile: caPath}, []string{"svc.example.com"})
	if err == nil {
		t.Fatal("intermediate-only CA file was accepted as an anchor")
	}
	if !strings.Contains(err.Error(), "no self-signed CA root") {
		t.Fatalf("error = %v, want anchor detail", err)
	}
	if cfg != nil || caPEM != nil {
		t.Fatal("Manual returned material with an error")
	}
}

func TestManualRejectsUnverifiedChain(t *testing.T) {
	now := time.Now()
	root := newTestCA(t, "Test Root", nil, now.Add(-time.Hour), now.Add(24*time.Hour))
	intermediate := newTestCA(t, "Test Intermediate", root, now.Add(-time.Hour), now.Add(24*time.Hour))
	leafPEM, keyPEM := newTestLeaf(t, intermediate, []string{"svc.example.com"}, nil, now.Add(-time.Hour), now.Add(24*time.Hour))

	dir := t.TempDir()
	certPath := filepath.Join(dir, "server.crt")
	keyPath := filepath.Join(dir, "server.key")
	caPath := filepath.Join(dir, "ca.crt")
	writeTestFile(t, certPath, leafPEM) // intermediate deliberately omitted
	writeTestFile(t, keyPath, keyPEM)
	writeTestFile(t, caPath, pemCertificate(root.cert))

	cfg, caPEM, err := Manual(Files{CertFile: certPath, KeyFile: keyPath, CAFile: caPath}, []string{"svc.example.com"})
	if err == nil {
		t.Fatal("unverifiable chain was accepted")
	}
	if !strings.Contains(err.Error(), "does not chain") {
		t.Fatalf("error = %v, want chain detail", err)
	}
	if cfg != nil || caPEM != nil {
		t.Fatal("Manual returned material with an error")
	}
}

func handshakeWithTrust(t *testing.T, serverCfg *tls.Config, caPEM []byte, host string) {
	t.Helper()
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(caPEM) {
		t.Fatal("trust bundle contains no usable certificates")
	}
	clientConn, serverConn := net.Pipe()
	defer clientConn.Close()
	defer serverConn.Close()

	server := tls.Server(serverConn, serverCfg.Clone())
	client := tls.Client(clientConn, &tls.Config{
		MinVersion: tls.VersionTLS12,
		RootCAs:    roots,
		ServerName: host,
	})
	serverErr := make(chan error, 1)
	go func() { serverErr <- server.Handshake() }()
	if err := client.Handshake(); err != nil {
		t.Fatalf("client handshake: %v", err)
	}
	if err := <-serverErr; err != nil {
		t.Fatalf("server handshake: %v", err)
	}
}

func parseAllPEMCertificates(t *testing.T, data []byte) []*x509.Certificate {
	t.Helper()
	var certs []*x509.Certificate
	rest := data
	for {
		block, next := pem.Decode(rest)
		if block == nil {
			break
		}
		rest = next
		if block.Type != "CERTIFICATE" {
			continue
		}
		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			t.Fatal(err)
		}
		certs = append(certs, cert)
	}
	return certs
}
