package loreserver

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// TLSConfig controls transport certificates for the public Lore listeners.
//
// Quic requires a certificate for a lores:// endpoint; the same certificate is
// used for gRPC so both transports present the same identity. Generated
// certificates are persistent: the CA and leaf are reused across restarts, so
// native clients keep trusting the endpoint without repeating a trust step.
type TLSConfig struct {
	// Enabled requests TLS on the public gRPC and QUIC listeners.
	Enabled bool
	// CertFile and KeyFile are operator-supplied PEM files. Supplying both
	// takes precedence over generation.
	CertFile string
	KeyFile  string
	// ChainFile optionally supplies intermediates/CA certificates. With
	// verify_client_certs disabled it is only appended to the presented chain;
	// SourceLab also uses it as the readiness-probe trust anchor.
	ChainFile string
	// Dir is where a generated CA and leaf live. Defaults to <DataRoot>/tls.
	Dir string
	// Generate allows creating a persistent CA and leaf under Dir when no
	// operator certificate is supplied. It defaults to true for lores://.
	Generate bool
	// Insecure is the explicit development-only opt-in to advertise a lores://
	// URL while running plaintext listeners. It never disables client or server
	// certificate verification for an active TLS listener.
	Insecure bool

	// ServerName is the name clients verify and the readiness probe pins.
	// Derived from the advertised public URL; populated during preparation.
	ServerName string
	// RootCAFile is the generated CA (or the supplied chain) used to verify the
	// server from inside the process. Populated during preparation.
	RootCAFile string
	// Generated reports that the certificate was produced locally rather than
	// supplied by the operator.
	Generated bool
	// Fingerprint is the SHA-256 of the leaf certificate DER, for operators to
	// compare with the certificate a client sees.
	Fingerprint string

	// generateSet records that Generate came from an explicit setting, so a
	// lores:// URL still fails closed when generation was deliberately disabled.
	generateSet bool
}

// SetGenerate overrides automatic TLS generation, including an explicit false.
func (c *TLSConfig) SetGenerate(generate bool) {
	c.Generate = generate
	c.generateSet = true
}

const (
	generatedCACertFile = "ca.crt"
	generatedCAKeyFile  = "ca.key"
	generatedCertFile   = "server.crt"
	generatedKeyFile    = "server.key"

	caValidity   = 10 * 365 * 24 * time.Hour
	leafValidity = 397 * 24 * time.Hour
	renewBefore  = 30 * 24 * time.Hour
)

// TLSServerName returns the host a client validates against.
func (c Config) TLSServerName() string {
	if parsed, err := url.Parse(strings.TrimSpace(c.PublicURL)); err == nil {
		if host := parsed.Hostname(); host != "" {
			return host
		}
	}
	return "127.0.0.1"
}

// ensureTransportCertificates validates operator files or produces a
// persistent CA and leaf. It returns the TLS configuration with paths and
// fingerprint populated. Nothing is generated when TLS is disabled.
func ensureTransportCertificates(cfg Config) (TLSConfig, error) {
	tlsCfg := cfg.TLS
	tlsCfg.ServerName = cfg.TLSServerName()
	if !tlsCfg.Enabled {
		return tlsCfg, nil
	}
	if tlsCfg.CertFile != "" {
		if err := requireRegularFile(tlsCfg.CertFile); err != nil {
			return TLSConfig{}, fmt.Errorf("loreserver: TLS certificate: %w", err)
		}
		if err := requireRegularFile(tlsCfg.KeyFile); err != nil {
			return TLSConfig{}, fmt.Errorf("loreserver: TLS private key: %w", err)
		}
		if tlsCfg.ChainFile != "" {
			if err := requireRegularFile(tlsCfg.ChainFile); err != nil {
				return TLSConfig{}, fmt.Errorf("loreserver: TLS chain: %w", err)
			}
			tlsCfg.RootCAFile = tlsCfg.ChainFile
		}
		fingerprint, err := certificateFingerprint(tlsCfg.CertFile)
		if err != nil {
			return TLSConfig{}, err
		}
		tlsCfg.Fingerprint = fingerprint
		tlsCfg.Generated = false
		return tlsCfg, nil
	}
	if !tlsCfg.Generate {
		return TLSConfig{}, ErrTLSRequired
	}

	dir := tlsCfg.Dir
	if strings.TrimSpace(dir) == "" {
		dir = filepath.Join(cfg.DataRoot, "tls")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return TLSConfig{}, fmt.Errorf("loreserver: create TLS directory: %w", err)
	}

	dnsNames, ips := certificateNames(cfg.PublicURL)
	caCert, caKey, err := loadOrCreateCA(dir)
	if err != nil {
		return TLSConfig{}, err
	}
	leaf, err := loadOrCreateLeaf(dir, caCert, caKey, dnsNames, ips)
	if err != nil {
		return TLSConfig{}, err
	}

	tlsCfg.Dir = dir
	tlsCfg.CertFile = filepath.Join(dir, generatedCertFile)
	tlsCfg.KeyFile = filepath.Join(dir, generatedKeyFile)
	tlsCfg.RootCAFile = filepath.Join(dir, generatedCACertFile)
	tlsCfg.Generated = true
	tlsCfg.Fingerprint = sha256Hex(leaf.Raw)
	return tlsCfg, nil
}

func requireRegularFile(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if info.IsDir() {
		return fmt.Errorf("%s is a directory", path)
	}
	return nil
}

func certificateFingerprint(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("loreserver: read TLS certificate: %w", err)
	}
	block, _ := pem.Decode(data)
	if block == nil {
		return "", fmt.Errorf("loreserver: TLS certificate %s is not PEM", path)
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return "", fmt.Errorf("loreserver: parse TLS certificate: %w", err)
	}
	return sha256Hex(cert.Raw), nil
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// certificateNames builds the SAN set clients may use: the advertised public
// host plus the loopback names used by SourceLab's in-process clients.
func certificateNames(publicURL string) ([]string, []net.IP) {
	var dnsNames []string
	var ips []net.IP
	seenDNS := map[string]struct{}{}
	seenIP := map[string]struct{}{}
	addDNS := func(name string) {
		name = strings.TrimSpace(strings.ToLower(name))
		if name == "" {
			return
		}
		if _, ok := seenDNS[name]; ok {
			return
		}
		seenDNS[name] = struct{}{}
		dnsNames = append(dnsNames, name)
	}
	addIP := func(ip net.IP) {
		if ip == nil {
			return
		}
		key := ip.String()
		if _, ok := seenIP[key]; ok {
			return
		}
		seenIP[key] = struct{}{}
		ips = append(ips, ip)
	}
	if parsed, err := url.Parse(strings.TrimSpace(publicURL)); err == nil {
		if host := parsed.Hostname(); host != "" {
			if ip := net.ParseIP(host); ip != nil {
				addIP(ip)
			} else {
				addDNS(host)
			}
		}
	}
	addDNS("localhost")
	addIP(net.ParseIP("127.0.0.1"))
	addIP(net.ParseIP("::1"))
	return dnsNames, ips
}

func loadOrCreateCA(dir string) (*x509.Certificate, *ecdsa.PrivateKey, error) {
	certPath := filepath.Join(dir, generatedCACertFile)
	keyPath := filepath.Join(dir, generatedCAKeyFile)
	if cert, key, err := loadKeyPair(certPath, keyPath); err == nil {
		if cert.IsCA && time.Now().Add(renewBefore).Before(cert.NotAfter) {
			return cert, key, nil
		}
	}
	cert, key, err := createCA()
	if err != nil {
		return nil, nil, err
	}
	if err := writeCertificate(certPath, cert, 0o644); err != nil {
		return nil, nil, err
	}
	if err := writePrivateKey(keyPath, key); err != nil {
		return nil, nil, err
	}
	return cert, key, nil
}

func loadOrCreateLeaf(dir string, caCert *x509.Certificate, caKey *ecdsa.PrivateKey, dnsNames []string, ips []net.IP) (*x509.Certificate, error) {
	certPath := filepath.Join(dir, generatedCertFile)
	keyPath := filepath.Join(dir, generatedKeyFile)
	if cert, _, err := loadKeyPair(certPath, keyPath); err == nil {
		if leafReusable(cert, caCert, dnsNames, ips) {
			return cert, nil
		}
	}
	cert, key, err := createLeaf(caCert, caKey, dnsNames, ips)
	if err != nil {
		return nil, err
	}
	if err := writeCertificate(certPath, cert, 0o644); err != nil {
		return nil, err
	}
	if err := writePrivateKey(keyPath, key); err != nil {
		return nil, err
	}
	return cert, nil
}

func leafReusable(cert *x509.Certificate, caCert *x509.Certificate, dnsNames []string, ips []net.IP) bool {
	now := time.Now()
	if now.Add(renewBefore).After(cert.NotAfter) || now.Before(cert.NotBefore.Add(-time.Hour)) {
		return false
	}
	if cert.CheckSignatureFrom(caCert) != nil {
		return false
	}
	if !certificateCovers(cert, dnsNames, ips) {
		return false
	}
	return true
}

func certificateCovers(cert *x509.Certificate, dnsNames []string, ips []net.IP) bool {
	certDNS := make(map[string]struct{}, len(cert.DNSNames))
	for _, name := range cert.DNSNames {
		certDNS[strings.ToLower(name)] = struct{}{}
	}
	for _, name := range dnsNames {
		if _, ok := certDNS[strings.ToLower(name)]; !ok {
			return false
		}
	}
	for _, ip := range ips {
		found := false
		for _, candidate := range cert.IPAddresses {
			if candidate.Equal(ip) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func createCA() (*x509.Certificate, *ecdsa.PrivateKey, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, fmt.Errorf("loreserver: generate CA key: %w", err)
	}
	serial, err := randomSerial()
	if err != nil {
		return nil, nil, err
	}
	now := time.Now()
	template := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: "SourceLab Lore Local CA", Organization: []string{"SourceLab"}},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(caValidity),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
		MaxPathLenZero:        true,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		return nil, nil, fmt.Errorf("loreserver: create CA certificate: %w", err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, nil, fmt.Errorf("loreserver: parse CA certificate: %w", err)
	}
	return cert, key, nil
}

func createLeaf(caCert *x509.Certificate, caKey *ecdsa.PrivateKey, dnsNames []string, ips []net.IP) (*x509.Certificate, *ecdsa.PrivateKey, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, fmt.Errorf("loreserver: generate TLS key: %w", err)
	}
	serial, err := randomSerial()
	if err != nil {
		return nil, nil, fmt.Errorf("loreserver: generate TLS serial: %w", err)
	}
	commonName := "sourcelab-lore"
	if len(dnsNames) > 0 {
		commonName = dnsNames[0]
	}
	now := time.Now()
	template := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: commonName, Organization: []string{"SourceLab"}},
		NotBefore:    now.Add(-time.Hour),
		NotAfter:     now.Add(leafValidity),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     dnsNames,
		IPAddresses:  ips,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, caCert, &key.PublicKey, caKey)
	if err != nil {
		return nil, nil, fmt.Errorf("loreserver: create TLS certificate: %w", err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, nil, fmt.Errorf("loreserver: parse TLS certificate: %w", err)
	}
	return cert, key, nil
}

func randomSerial() (*big.Int, error) {
	limit := new(big.Int).Lsh(big.NewInt(1), 128)
	serial, err := rand.Int(rand.Reader, limit)
	if err != nil {
		return nil, fmt.Errorf("loreserver: generate certificate serial: %w", err)
	}
	return serial, nil
}

func loadKeyPair(certPath, keyPath string) (*x509.Certificate, *ecdsa.PrivateKey, error) {
	certData, err := os.ReadFile(certPath)
	if err != nil {
		return nil, nil, err
	}
	keyData, err := os.ReadFile(keyPath)
	if err != nil {
		return nil, nil, err
	}
	certBlock, _ := pem.Decode(certData)
	if certBlock == nil {
		return nil, nil, errors.New("certificate is not PEM")
	}
	cert, err := x509.ParseCertificate(certBlock.Bytes)
	if err != nil {
		return nil, nil, err
	}
	keyBlock, _ := pem.Decode(keyData)
	if keyBlock == nil {
		return nil, nil, errors.New("private key is not PEM")
	}
	parsed, err := x509.ParsePKCS8PrivateKey(keyBlock.Bytes)
	if err != nil {
		return nil, nil, err
	}
	key, ok := parsed.(*ecdsa.PrivateKey)
	if !ok {
		return nil, nil, errors.New("private key is not ECDSA")
	}
	pub, ok := cert.PublicKey.(*ecdsa.PublicKey)
	if !ok || !pub.Equal(&key.PublicKey) {
		return nil, nil, errors.New("certificate and private key do not match")
	}
	return cert, key, nil
}

func writeCertificate(path string, cert *x509.Certificate, mode os.FileMode) error {
	data := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Raw})
	if err := os.WriteFile(path, data, mode); err != nil {
		return fmt.Errorf("loreserver: write certificate: %w", err)
	}
	if err := os.Chmod(path, mode); err != nil {
		return fmt.Errorf("loreserver: secure certificate: %w", err)
	}
	return nil
}

func writePrivateKey(path string, key *ecdsa.PrivateKey) error {
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return fmt.Errorf("loreserver: encode TLS key: %w", err)
	}
	data := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return fmt.Errorf("loreserver: write TLS key: %w", err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		return fmt.Errorf("loreserver: secure TLS key: %w", err)
	}
	return nil
}
