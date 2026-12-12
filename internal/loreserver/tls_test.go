package loreserver

import (
	"crypto/x509"
	"encoding/pem"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRenderTLSBlocksForBothTransports(t *testing.T) {
	cfg, err := (Config{
		DataRoot: t.TempDir(),
		TLS: TLSConfig{
			Enabled:   true,
			CertFile:  "/etc/versionlab/tls/server.crt",
			KeyFile:   "/etc/versionlab/tls/server.key",
			ChainFile: "/etc/versionlab/tls/ca.crt",
		},
	}).normalized()
	if err != nil {
		t.Fatal(err)
	}
	body := renderConfig(cfg)
	for _, want := range []string{
		"[server.quic.certificate]",
		"[server.grpc.certificate]",
		`cert_file = "/etc/versionlab/tls/server.crt"`,
		`pkey_file = "/etc/versionlab/tls/server.key"`,
		`cert_chain = "/etc/versionlab/tls/ca.crt"`,
		"verify_client_certs = false",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("rendered config missing %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "verify_client_certs = true") {
		t.Fatalf("client certificate verification must stay disabled:\n%s", body)
	}
	if got := strings.Count(body, "[server.quic.certificate]"); got != 1 {
		t.Fatalf("quic certificate blocks = %d", got)
	}
	if got := strings.Count(body, "[server.grpc.certificate]"); got != 1 {
		t.Fatalf("grpc certificate blocks = %d", got)
	}
}

func TestRenderOmitsCertChainWhenNotSupplied(t *testing.T) {
	body := renderConfig(Config{
		DataRoot: t.TempDir(),
		TLS: TLSConfig{
			Enabled:  true,
			CertFile: "/certs/server.crt",
			KeyFile:  "/certs/server.key",
		},
	})
	if strings.Contains(body, "cert_chain") {
		t.Fatalf("cert_chain must only be rendered when provided:\n%s", body)
	}
}

func TestRenderAuthUsesAdvertisedExternalEndpoints(t *testing.T) {
	cfg := Config{
		DataRoot: t.TempDir(),
		Auth: AuthConfig{
			Issuers:      []string{"https://code.example.com"},
			Audience:     []string{"lore"},
			JWKSEndpoint: "https://code.example.com/.well-known/jwks.json",
			AuthURL:      "https://code.example.com",
			OIDC:         &OIDCConfig{ClientID: "versionlab", Preferred: true},
		},
	}
	body := renderConfig(cfg)
	for _, want := range []string{
		`jwt_issuer = "https://code.example.com"`,
		`endpoint = "https://code.example.com/.well-known/jwks.json"`,
		`auth_url = "https://code.example.com"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("rendered config missing %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "127.0.0.1") || strings.Contains(body, "localhost") {
		t.Fatalf("advertised endpoints must not be loopback:\n%s", body)
	}
}

func TestGeneratedCertificatePersistsAndIsReused(t *testing.T) {
	dir := t.TempDir()
	cfg, err := (Config{
		DataRoot:  dir,
		PublicURL: "lores://lore.example.com:41337",
		TLS:       TLSConfig{Enabled: true, Generate: true},
	}).normalized()
	if err != nil {
		t.Fatal(err)
	}

	first, err := ensureTransportCertificates(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !first.Generated || first.Fingerprint == "" {
		t.Fatalf("generated TLS config = %+v", first)
	}
	if first.Dir != filepath.Join(cfg.DataRoot, "tls") {
		t.Fatalf("TLS dir = %q", first.Dir)
	}
	firstCert, err := os.ReadFile(first.CertFile)
	if err != nil {
		t.Fatal(err)
	}
	keyInfo, err := os.Stat(first.KeyFile)
	if err != nil {
		t.Fatal(err)
	}
	if keyInfo.Mode().Perm() != 0o600 {
		t.Fatalf("generated key mode = %o, want 0600", keyInfo.Mode().Perm())
	}

	second, err := ensureTransportCertificates(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if second.Fingerprint != first.Fingerprint {
		t.Fatalf("fingerprint changed across restarts: %s -> %s", first.Fingerprint, second.Fingerprint)
	}
	secondCert, err := os.ReadFile(second.CertFile)
	if err != nil {
		t.Fatal(err)
	}
	if string(secondCert) != string(firstCert) {
		t.Fatal("generated certificate was rewritten instead of reused")
	}

	// The leaf must verify against the persistent CA with the advertised host
	// plus the loopback names VersionLab's in-process clients use.
	cert := parseTestCertificate(t, first.CertFile)
	ca := parseTestCertificate(t, first.RootCAFile)
	if err := cert.CheckSignatureFrom(ca); err != nil {
		t.Fatalf("leaf is not signed by the generated CA: %v", err)
	}
	if !containsString(cert.DNSNames, "lore.example.com") || !containsString(cert.DNSNames, "localhost") {
		t.Fatalf("DNS SANs = %v", cert.DNSNames)
	}
	if !containsIP(cert.IPAddresses, net.ParseIP("127.0.0.1")) || !containsIP(cert.IPAddresses, net.ParseIP("::1")) {
		t.Fatalf("IP SANs = %v", cert.IPAddresses)
	}
	if first.ServerName != "lore.example.com" {
		t.Fatalf("server name = %q", first.ServerName)
	}
}

func TestOperatorCertificateTakesPrecedenceOverGeneration(t *testing.T) {
	generatedDir := t.TempDir()
	generatedCfg, err := (Config{
		DataRoot:  generatedDir,
		PublicURL: "lores://lore.example.com:41337",
		TLS:       TLSConfig{Enabled: true, Generate: true},
	}).normalized()
	if err != nil {
		t.Fatal(err)
	}
	generated, err := ensureTransportCertificates(generatedCfg)
	if err != nil {
		t.Fatal(err)
	}
	operatorDir := t.TempDir()
	cfg, err := (Config{
		DataRoot:  operatorDir,
		PublicURL: "lores://lore.example.com:41337",
		TLS: TLSConfig{
			Enabled:   true,
			CertFile:  generated.CertFile,
			KeyFile:   generated.KeyFile,
			ChainFile: generated.RootCAFile,
			Dir:       filepath.Join(operatorDir, "unused"),
		},
	}).normalized()
	if err != nil {
		t.Fatal(err)
	}
	tlsCfg, err := ensureTransportCertificates(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if tlsCfg.Generated {
		t.Fatal("operator certificate must not be replaced by a generated one")
	}
	if tlsCfg.CertFile != generated.CertFile || tlsCfg.KeyFile != generated.KeyFile {
		t.Fatalf("operator paths changed: %+v", tlsCfg)
	}
	if tlsCfg.RootCAFile != generated.RootCAFile {
		t.Fatalf("chain must be the probe trust anchor: %+v", tlsCfg)
	}
	if _, err := os.Stat(filepath.Join(operatorDir, "unused")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("generation directory must stay unused: %v", err)
	}
}

func TestSecureURLFailsClosedWithoutCertificateOrOptIn(t *testing.T) {
	cfg := Config{
		DataRoot:  t.TempDir(),
		PublicURL: "lores://lore.example.com:41337",
		TLS:       TLSConfig{Generate: false, generateSet: true},
	}
	if _, err := New(cfg); !errors.Is(err, ErrTLSRequired) {
		t.Fatalf("secure URL without certificate error = %v", err)
	}

	cfg.TLS.Insecure = true
	s, err := New(cfg)
	if err != nil {
		t.Fatalf("explicit insecure opt-in: %v", err)
	}
	if s.Config().TLS.Enabled {
		t.Fatal("insecure mode must not enable TLS listeners")
	}
	body := renderConfig(s.Config())
	if strings.Contains(body, ".certificate]") {
		t.Fatalf("insecure mode must not render certificate tables:\n%s", body)
	}
}

func TestSecureURLDefaultsToGeneration(t *testing.T) {
	s, err := New(Config{
		DataRoot:  t.TempDir(),
		PublicURL: "lores://lore.example.com:41337",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !s.Config().TLS.Enabled || !s.Config().TLS.Generate {
		t.Fatalf("lores:// must default to generated TLS: %+v", s.Config().TLS)
	}
}

func TestConfigFromEnvTLSMode(t *testing.T) {
	t.Setenv("VERSIONLAB_LORE_DATA_ROOT", t.TempDir())
	t.Setenv("VERSIONLAB_LORE_PUBLIC_URL", "lores://lore.example.com:41337")
	t.Setenv("VERSIONLAB_LORE_TLS_CERT_FILE", "")
	t.Setenv("VERSIONLAB_LORE_TLS_KEY_FILE", "")
	cfg, err := ConfigFromEnv().normalized()
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.TLS.Enabled || !cfg.TLS.Generate {
		t.Fatalf("env lores:// TLS = %+v", cfg.TLS)
	}
	if cfg.PublicURL != "lores://lore.example.com:41337" {
		t.Fatalf("public URL = %q", cfg.PublicURL)
	}

	t.Setenv("VERSIONLAB_LORE_TLS_GENERATE", "false")
	cfg, err = ConfigFromEnv().normalized()
	if !errors.Is(err, ErrTLSRequired) {
		t.Fatalf("explicitly disabled generation error = %v", err)
	}
}

func parseTestCertificate(t *testing.T, path string) *x509.Certificate {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	block, _ := pem.Decode(data)
	if block == nil {
		t.Fatalf("%s is not PEM", path)
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	return cert
}

func containsString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func containsIP(values []net.IP, want net.IP) bool {
	for _, value := range values {
		if value.Equal(want) {
			return true
		}
	}
	return false
}
