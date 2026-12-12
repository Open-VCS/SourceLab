package internaltls

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPrepareGeneratesAndPersistsIdentity(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "tls")
	hosts := []string{"lore.example.com", "127.0.0.1"}

	cfg, caPEM, err := Prepare(dir, hosts)
	if err != nil {
		t.Fatal(err)
	}
	if cfg == nil || cfg.GetCertificate == nil {
		t.Fatalf("Prepare returned no GetCertificate: %+v", cfg)
	}
	if cfg.MinVersion != 0 && cfg.MinVersion < 0x0303 {
		t.Fatalf("MinVersion = %x", cfg.MinVersion)
	}

	caCert := parsePEMCertificate(t, caPEM)
	if !caCert.IsCA {
		t.Fatal("returned CA PEM is not a CA certificate")
	}
	leaf := parseCertificateFile(t, filepath.Join(dir, certFile))
	if err := leaf.CheckSignatureFrom(caCert); err != nil {
		t.Fatalf("leaf is not signed by generated CA: %v", err)
	}
	if !containsString(leaf.DNSNames, "lore.example.com") {
		t.Fatalf("DNS SANs = %v", leaf.DNSNames)
	}
	if !containsIP(leaf.IPAddresses, net.ParseIP("127.0.0.1")) {
		t.Fatalf("IP SANs = %v", leaf.IPAddresses)
	}
	verifyLeaf(t, leaf, caCert, "lore.example.com", time.Now())

	assertMode(t, dir, 0o700)
	assertMode(t, filepath.Join(dir, caKeyFile), 0o600)
	assertMode(t, filepath.Join(dir, keyFile), 0o600)
	assertMode(t, filepath.Join(dir, caCertFile), 0o644)
	assertMode(t, filepath.Join(dir, certFile), 0o644)

	firstCert := readFile(t, filepath.Join(dir, certFile))
	firstCA := readFile(t, filepath.Join(dir, caCertFile))

	_, secondPEM, err := Prepare(dir, hosts)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(firstCA, readFile(t, filepath.Join(dir, caCertFile))) {
		t.Fatal("CA certificate changed across restart")
	}
	if !bytes.Equal(firstCert, readFile(t, filepath.Join(dir, certFile))) {
		t.Fatal("leaf certificate changed across restart")
	}
	if !bytes.Equal(firstCA, secondPEM) {
		t.Fatal("returned CA PEM changed across restart")
	}
	assertMode(t, filepath.Join(dir, keyFile), 0o600)
	assertMode(t, filepath.Join(dir, caKeyFile), 0o600)
}

func TestPrepareDefaultsToLoopbackHosts(t *testing.T) {
	dir := t.TempDir()
	if _, _, err := Prepare(dir, nil); err != nil {
		t.Fatal(err)
	}
	leaf := parseCertificateFile(t, filepath.Join(dir, certFile))
	if !containsString(leaf.DNSNames, "localhost") {
		t.Fatalf("DNS SANs = %v", leaf.DNSNames)
	}
	if !containsIP(leaf.IPAddresses, net.ParseIP("127.0.0.1")) || !containsIP(leaf.IPAddresses, net.ParseIP("::1")) {
		t.Fatalf("IP SANs = %v", leaf.IPAddresses)
	}
}

func TestPrepareRestoresPrivateKeyPermissionsOnLoad(t *testing.T) {
	dir := t.TempDir()
	if _, _, err := Prepare(dir, []string{"svc.example.com"}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{caKeyFile, keyFile} {
		path := filepath.Join(dir, name)
		if err := os.Chmod(path, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := Prepare(dir, []string{"svc.example.com"}); err != nil {
		t.Fatal(err)
	}
	assertMode(t, filepath.Join(dir, caKeyFile), 0o600)
	assertMode(t, filepath.Join(dir, keyFile), 0o600)
}

func TestGetCertificateRenewsLeafWithoutRestart(t *testing.T) {
	dir := t.TempDir()
	m, err := newManager(dir, []string{"lore.example.com"})
	if err != nil {
		t.Fatal(err)
	}
	original := m.leafCert
	originalCA := readFile(t, filepath.Join(dir, caCertFile))

	// Move the clock inside the renewal window without restarting anything.
	m.now = func() time.Time { return original.NotAfter.Add(-10 * 24 * time.Hour) }

	renewed, err := m.GetCertificate(nil)
	if err != nil {
		t.Fatal(err)
	}
	if renewed.Leaf == nil {
		t.Fatal("renewed certificate has no parsed Leaf")
	}
	if !renewed.Leaf.NotAfter.After(original.NotAfter) {
		t.Fatalf("leaf not renewed: %s vs %s", renewed.Leaf.NotAfter, original.NotAfter)
	}
	if err := renewed.Leaf.CheckSignatureFrom(m.caCert); err != nil {
		t.Fatalf("renewed leaf is not signed by the CA: %v", err)
	}
	if !certificateCovers(renewed.Leaf, m.dnsNames, m.ips) {
		t.Fatalf("renewed leaf does not cover hosts: %v %v", renewed.Leaf.DNSNames, renewed.Leaf.IPAddresses)
	}
	onDisk := parseCertificateFile(t, filepath.Join(dir, certFile))
	if !bytes.Equal(onDisk.Raw, renewed.Leaf.Raw) {
		t.Fatal("renewed leaf was not written to disk")
	}
	if !bytes.Equal(originalCA, readFile(t, filepath.Join(dir, caCertFile))) {
		t.Fatal("leaf renewal must not touch the CA certificate")
	}
	assertMode(t, filepath.Join(dir, keyFile), 0o600)
}

func TestGetCertificateRenewsCAWithoutBreakingChildTrust(t *testing.T) {
	dir := t.TempDir()
	m, err := newManager(dir, []string{"lore.example.com"})
	if err != nil {
		t.Fatal(err)
	}
	oldCA := m.caCert
	oldCAKey := readFile(t, filepath.Join(dir, caKeyFile))

	future := oldCA.NotAfter.Add(-10 * 24 * time.Hour)
	m.now = func() time.Time { return future }

	leaf, err := m.GetCertificate(nil)
	if err != nil {
		t.Fatal(err)
	}
	newCA := m.caCert
	if bytes.Equal(newCA.Raw, oldCA.Raw) {
		t.Fatal("CA certificate was not renewed inside the renewal window")
	}
	if !newCA.NotAfter.After(oldCA.NotAfter) {
		t.Fatalf("CA NotAfter = %s, want after %s", newCA.NotAfter, oldCA.NotAfter)
	}
	if !publicKeysEqual(newCA.PublicKey, oldCA.PublicKey) {
		t.Fatal("CA renewal must keep the existing key pair")
	}
	if newCA.Subject.String() != oldCA.Subject.String() {
		t.Fatalf("CA subject changed: %q -> %q", oldCA.Subject, newCA.Subject)
	}
	if !bytes.Equal(oldCAKey, readFile(t, filepath.Join(dir, caKeyFile))) {
		t.Fatal("CA renewal must not rewrite or rotate the private key")
	}
	if !bytes.Equal(newCA.Raw, parseCertificateFile(t, filepath.Join(dir, caCertFile)).Raw) {
		t.Fatal("renewed CA was not written to disk")
	}

	// The crucial contract: a client still trusting the OLD CA certificate must
	// accept the renewed CA's leaf.
	roots := x509.NewCertPool()
	roots.AddCert(oldCA)
	if _, err := leaf.Leaf.Verify(x509.VerifyOptions{
		Roots:       roots,
		CurrentTime: future,
		DNSName:     "lore.example.com",
		KeyUsages:   []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}); err != nil {
		t.Fatalf("renewed leaf does not verify against the old CA trust anchor: %v", err)
	}
}

func TestPrepareRefusesToRotateIncompleteCA(t *testing.T) {
	dir := t.TempDir()
	if _, _, err := Prepare(dir, []string{"svc.example.com"}); err != nil {
		t.Fatal(err)
	}
	caBefore := readFile(t, filepath.Join(dir, caCertFile))
	certBefore := readFile(t, filepath.Join(dir, certFile))
	if err := os.Remove(filepath.Join(dir, caKeyFile)); err != nil {
		t.Fatal(err)
	}

	_, _, err := Prepare(dir, []string{"svc.example.com"})
	if err == nil {
		t.Fatal("Prepare succeeded with a missing CA key")
	}
	if !strings.Contains(err.Error(), "refusing to rotate") {
		t.Fatalf("error = %v, want explicit refusal to rotate", err)
	}
	if !bytes.Equal(caBefore, readFile(t, filepath.Join(dir, caCertFile))) {
		t.Fatal("CA certificate was modified after refusing rotation")
	}
	if !bytes.Equal(certBefore, readFile(t, filepath.Join(dir, certFile))) {
		t.Fatal("leaf was modified after refusing CA rotation")
	}
	if _, statErr := os.Stat(filepath.Join(dir, caKeyFile)); !os.IsNotExist(statErr) {
		t.Fatalf("a new CA key was generated: %v", statErr)
	}
}

func TestPrepareRefusesToRotateCorruptCA(t *testing.T) {
	dir := t.TempDir()
	if _, _, err := Prepare(dir, []string{"svc.example.com"}); err != nil {
		t.Fatal(err)
	}
	keyBefore := readFile(t, filepath.Join(dir, caKeyFile))
	if err := os.WriteFile(filepath.Join(dir, caCertFile), []byte("not a certificate"), 0o644); err != nil {
		t.Fatal(err)
	}

	_, _, err := Prepare(dir, []string{"svc.example.com"})
	if err == nil {
		t.Fatal("Prepare succeeded with a corrupt CA certificate")
	}
	if !strings.Contains(err.Error(), "CA") {
		t.Fatalf("error = %v, want CA context", err)
	}
	if got := readFile(t, filepath.Join(dir, caCertFile)); string(got) != "not a certificate" {
		t.Fatal("corrupt CA certificate was silently overwritten")
	}
	if !bytes.Equal(keyBefore, readFile(t, filepath.Join(dir, caKeyFile))) {
		t.Fatal("CA key was rotated after a corrupt certificate")
	}
}

func TestPrepareRejectsBadArguments(t *testing.T) {
	if _, _, err := Prepare("", []string{"svc.example.com"}); err == nil {
		t.Fatal("empty directory was accepted")
	}
	if _, _, err := Prepare(t.TempDir(), []string{"https://svc.example.com"}); err == nil {
		t.Fatal("URL was accepted as a host")
	}
	if _, _, err := Prepare(t.TempDir(), []string{"svc.example.com:443"}); err == nil {
		t.Fatal("host:port was accepted as a host")
	}
}

func TestValidateAcceptsGeneratedMaterial(t *testing.T) {
	dir := t.TempDir()
	hosts := []string{"svc.example.com", "127.0.0.1"}
	if _, _, err := Prepare(dir, hosts); err != nil {
		t.Fatal(err)
	}

	verified, err := Validate(Files{
		CertFile: filepath.Join(dir, certFile),
		KeyFile:  filepath.Join(dir, keyFile),
		CAFile:   filepath.Join(dir, caCertFile),
	}, hosts)
	if err != nil {
		t.Fatal(err)
	}
	if verified.Leaf == nil || verified.NotAfter.IsZero() {
		t.Fatalf("verified result = %+v", verified)
	}
	if len(verified.Roots) != 1 {
		t.Fatalf("roots = %d", len(verified.Roots))
	}

	// CAFile is optional for a hostname-only sanity check.
	if _, err := Validate(Files{
		CertFile: filepath.Join(dir, certFile),
		KeyFile:  filepath.Join(dir, keyFile),
	}, hosts); err != nil {
		t.Fatalf("hostname-only validation: %v", err)
	}
}

func TestValidateRejectsMismatchedKey(t *testing.T) {
	first := t.TempDir()
	second := t.TempDir()
	for _, dir := range []string{first, second} {
		if _, _, err := Prepare(dir, []string{"svc.example.com"}); err != nil {
			t.Fatal(err)
		}
	}
	_, err := Validate(Files{
		CertFile: filepath.Join(first, certFile),
		KeyFile:  filepath.Join(second, keyFile),
		CAFile:   filepath.Join(first, caCertFile),
	}, []string{"svc.example.com"})
	if err == nil {
		t.Fatal("mismatched key was accepted")
	}
	if !strings.Contains(err.Error(), "match") {
		t.Fatalf("error = %v, want key mismatch detail", err)
	}
}

func TestValidateRejectsWrongHost(t *testing.T) {
	dir := t.TempDir()
	if _, _, err := Prepare(dir, []string{"svc.example.com"}); err != nil {
		t.Fatal(err)
	}
	_, err := Validate(Files{
		CertFile: filepath.Join(dir, certFile),
		KeyFile:  filepath.Join(dir, keyFile),
		CAFile:   filepath.Join(dir, caCertFile),
	}, []string{"other.example.com"})
	if err == nil {
		t.Fatal("wrong host was accepted")
	}
	if !strings.Contains(err.Error(), "does not cover") || !strings.Contains(err.Error(), "other.example.com") {
		t.Fatalf("error = %v, want actionable hostname error", err)
	}
}

func TestValidateRejectsExpiredCertificate(t *testing.T) {
	now := time.Now()
	ca := newTestCA(t, "Test Root", nil, now.Add(-2*time.Hour), now.Add(24*time.Hour))
	leafPEM, keyPEM := newTestLeaf(t, ca, []string{"svc.example.com"}, nil, now.Add(-2*time.Hour), now.Add(-time.Hour))
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "server.crt"), leafPEM)
	writeTestFile(t, filepath.Join(dir, "server.key"), keyPEM)
	writeTestFile(t, filepath.Join(dir, "ca.crt"), pemCertificate(ca.cert))

	_, err := Validate(Files{
		CertFile: filepath.Join(dir, "server.crt"),
		KeyFile:  filepath.Join(dir, "server.key"),
		CAFile:   filepath.Join(dir, "ca.crt"),
	}, []string{"svc.example.com"})
	if err == nil {
		t.Fatal("expired certificate was accepted")
	}
	if !strings.Contains(err.Error(), "expired") {
		t.Fatalf("error = %v, want expiry detail", err)
	}
}

func TestValidateAcceptsIntermediateChain(t *testing.T) {
	now := time.Now()
	root := newTestCA(t, "Test Root", nil, now.Add(-time.Hour), now.Add(24*time.Hour))
	intermediate := newTestCA(t, "Test Intermediate", root, now.Add(-time.Hour), now.Add(24*time.Hour))
	leafPEM, keyPEM := newTestLeaf(t, intermediate, []string{"svc.example.com"}, nil, now.Add(-time.Hour), now.Add(24*time.Hour))

	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "server.crt"), append(leafPEM, pemCertificate(intermediate.cert)...))
	writeTestFile(t, filepath.Join(dir, "server.key"), keyPEM)
	writeTestFile(t, filepath.Join(dir, "ca.crt"), pemCertificate(root.cert))

	verified, err := Validate(Files{
		CertFile: filepath.Join(dir, "server.crt"),
		KeyFile:  filepath.Join(dir, "server.key"),
		CAFile:   filepath.Join(dir, "ca.crt"),
	}, []string{"svc.example.com"})
	if err != nil {
		t.Fatal(err)
	}
	if len(verified.Intermediates) != 1 {
		t.Fatalf("intermediates = %d", len(verified.Intermediates))
	}
	if len(verified.Roots) != 1 {
		t.Fatalf("roots = %d", len(verified.Roots))
	}
}

func TestValidateRejectsMissingIntermediate(t *testing.T) {
	now := time.Now()
	root := newTestCA(t, "Test Root", nil, now.Add(-time.Hour), now.Add(24*time.Hour))
	intermediate := newTestCA(t, "Test Intermediate", root, now.Add(-time.Hour), now.Add(24*time.Hour))
	leafPEM, keyPEM := newTestLeaf(t, intermediate, []string{"svc.example.com"}, nil, now.Add(-time.Hour), now.Add(24*time.Hour))

	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "server.crt"), leafPEM)
	writeTestFile(t, filepath.Join(dir, "server.key"), keyPEM)
	writeTestFile(t, filepath.Join(dir, "ca.crt"), pemCertificate(root.cert))

	_, err := Validate(Files{
		CertFile: filepath.Join(dir, "server.crt"),
		KeyFile:  filepath.Join(dir, "server.key"),
		CAFile:   filepath.Join(dir, "ca.crt"),
	}, []string{"svc.example.com"})
	if err == nil {
		t.Fatal("chain with a missing intermediate was accepted")
	}
	if !strings.Contains(err.Error(), "does not chain") || !strings.Contains(err.Error(), "svc.example.com") {
		t.Fatalf("error = %v, want actionable chain error", err)
	}
}

type testCA struct {
	cert *x509.Certificate
	key  *ecdsa.PrivateKey
}

func newTestCA(t *testing.T, cn string, parent *testCA, notBefore, notAfter time.Time) *testCA {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber:          testSerial(t),
		Subject:               pkix.Name{CommonName: cn, Organization: []string{"VersionLab Test"}},
		NotBefore:             notBefore,
		NotAfter:              notAfter,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
		MaxPathLen:            2,
	}
	parentCert, parentKey := template, key
	if parent != nil {
		parentCert, parentKey = parent.cert, parent.key
	}
	der, err := x509.CreateCertificate(rand.Reader, template, parentCert, &key.PublicKey, parentKey)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return &testCA{cert: cert, key: key}
}

func newTestLeaf(t *testing.T, ca *testCA, dnsNames []string, ips []net.IP, notBefore, notAfter time.Time) ([]byte, []byte) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber: testSerial(t),
		Subject:      pkix.Name{CommonName: dnsNames[0], Organization: []string{"VersionLab Test"}},
		NotBefore:    notBefore,
		NotAfter:     notAfter,
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     dnsNames,
		IPAddresses:  ips,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, ca.cert, &key.PublicKey, ca.key)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return pemCertificateDER(der), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})
}

func testSerial(t *testing.T) *big.Int {
	t.Helper()
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		t.Fatal(err)
	}
	return serial
}

func pemCertificate(cert *x509.Certificate) []byte {
	return pemCertificateDER(cert.Raw)
}

func pemCertificateDER(der []byte) []byte {
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}

func parsePEMCertificate(t *testing.T, data []byte) *x509.Certificate {
	t.Helper()
	block, _ := pem.Decode(data)
	if block == nil {
		t.Fatal("data is not PEM")
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	return cert
}

func parseCertificateFile(t *testing.T, path string) *x509.Certificate {
	t.Helper()
	return parsePEMCertificate(t, readFile(t, path))
}

func verifyLeaf(t *testing.T, leaf, ca *x509.Certificate, host string, now time.Time) {
	t.Helper()
	roots := x509.NewCertPool()
	roots.AddCert(ca)
	if _, err := leaf.Verify(x509.VerifyOptions{
		Roots:       roots,
		CurrentTime: now,
		DNSName:     host,
		KeyUsages:   []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}); err != nil {
		t.Fatalf("leaf does not verify for %q: %v", host, err)
	}
}

func assertMode(t *testing.T, path string, want os.FileMode) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != want {
		t.Fatalf("%s mode = %o, want %o", path, got, want)
	}
}

func readFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func writeTestFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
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
