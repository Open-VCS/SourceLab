// Package internaltls owns VersionLab's generated TLS server identity.
//
// Material lives in a caller-provided directory:
//
//	ca.crt / ca.key       local trust anchor
//	server.crt / server.key  leaf presented by TLS listeners
//
// The first call to Prepare creates the CA and leaf; later calls reuse them so
// restarts do not change the identity clients trust. Private keys are written
// 0600 and re-secured when loaded.
//
// Leaf renewal happens in-process: the returned tls.Config's GetCertificate
// callback re-issues the leaf when it approaches expiry or stops covering the
// configured hosts. Listeners do not need restarting.
//
// CA rollover contract: VersionLab never silently replaces an existing CA. When
// ca.crt approaches expiry it is re-issued with the SAME key pair and Subject,
// so leaves signed before or after renewal keep verifying against copies of the
// old CA certificate (trust-anchor matching uses Subject and public key, not the
// certificate bytes). Clients that pin the CA certificate DER/fingerprint, or
// that require a later NotAfter, must install the renewed ca.crt before the old
// one expires. If CA files are missing, mismatched or unparseable, Prepare
// returns an error rather than creating a new trust domain; removing the
// directory is the explicit way to rotate.
package internaltls

import (
	"crypto/ecdsa"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Prepare ensures a persistent CA and leaf certificate exist under dir, then
// returns a server tls.Config and the CA certificate in PEM form. The caller is
// expected to treat dir as VersionLab-owned; it should be a dedicated directory
// that survives restarts.
//
// hosts are bare hostnames or IP addresses that clients use to reach the
// server. If hosts is empty, localhost and the loopback addresses are used.
func Prepare(dir string, hosts []string) (*tls.Config, []byte, error) {
	m, err := newManager(dir, hosts)
	if err != nil {
		return nil, nil, err
	}
	caPEM, err := os.ReadFile(filepath.Join(m.dir, caCertFile))
	if err != nil {
		return nil, nil, fmt.Errorf("internaltls: read CA certificate: %w", err)
	}
	cfg := &tls.Config{
		MinVersion:     tls.VersionTLS12,
		GetCertificate: m.GetCertificate,
	}
	return cfg, caPEM, nil
}

type manager struct {
	dir      string
	dnsNames []string
	ips      []net.IP

	mu       sync.Mutex
	caCert   *x509.Certificate
	caKey    *ecdsa.PrivateKey
	leaf     *tls.Certificate
	leafCert *x509.Certificate
	now      func() time.Time
}

func newManager(dir string, hosts []string) (*manager, error) {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return nil, errors.New("internaltls: certificate directory is required")
	}
	dnsNames, ips, err := normalizeHosts(hosts)
	if err != nil {
		return nil, err
	}
	if err := ensureDir(dir); err != nil {
		return nil, err
	}

	m := &manager{
		dir:      dir,
		dnsNames: dnsNames,
		ips:      ips,
		now:      time.Now,
	}
	now := m.now()
	caCert, caKey, err := loadOrCreateCA(dir, now)
	if err != nil {
		return nil, err
	}
	m.caCert = caCert
	m.caKey = caKey

	leaf, leafCert, err := m.loadOrCreateLeaf()
	if err != nil {
		return nil, err
	}
	m.leaf = leaf
	m.leafCert = leafCert
	return m, nil
}

func (m *manager) loadOrCreateLeaf() (*tls.Certificate, *x509.Certificate, error) {
	certPath := filepath.Join(m.dir, certFile)
	keyPath := filepath.Join(m.dir, keyFile)
	if cert, key, err := loadKeyPair(certPath, keyPath); err == nil {
		if leafUsable(cert, m.caCert, m.dnsNames, m.ips, m.now()) {
			return &tls.Certificate{
				Certificate: [][]byte{cert.Raw},
				PrivateKey:  key,
				Leaf:        cert,
			}, cert, nil
		}
	}
	// The leaf carries no long-term trust; rotating it is always safe.
	return m.issueLeaf()
}

// GetCertificate implements tls.Config.GetCertificate. It refreshes the CA
// certificate and leaf as needed and returns the current leaf. Concurrent
// handshakes are serialized while renewal checks run.
func (m *manager) GetCertificate(*tls.ClientHelloInfo) (*tls.Certificate, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	now := m.now()
	if needsRenewal(m.caCert.NotAfter, now) || now.Before(m.caCert.NotBefore) {
		renewed, err := renewCACertificate(m.caCert, m.caKey, now)
		if err != nil {
			return nil, err
		}
		if err := writeCertificate(filepath.Join(m.dir, caCertFile), renewed); err != nil {
			return nil, err
		}
		// The key pair and Subject are unchanged, so the current leaf remains
		// valid under the renewed trust anchor.
		m.caCert = renewed
	}
	if !leafUsable(m.leafCert, m.caCert, m.dnsNames, m.ips, now) {
		leaf, cert, err := m.issueLeaf()
		if err != nil {
			return nil, err
		}
		m.leaf = leaf
		m.leafCert = cert
	}
	return m.leaf, nil
}

func (m *manager) issueLeaf() (*tls.Certificate, *x509.Certificate, error) {
	now := m.now()
	cert, key, err := createLeaf(m.caCert, m.caKey, m.dnsNames, m.ips, now)
	if err != nil {
		return nil, nil, err
	}
	if err := writeCertificate(filepath.Join(m.dir, certFile), cert); err != nil {
		return nil, nil, err
	}
	if err := writePrivateKey(filepath.Join(m.dir, keyFile), key); err != nil {
		return nil, nil, err
	}
	return &tls.Certificate{
		Certificate: [][]byte{cert.Raw},
		PrivateKey:  key,
		Leaf:        cert,
	}, cert, nil
}

func normalizeHosts(hosts []string) ([]string, []net.IP, error) {
	if len(hosts) == 0 {
		hosts = []string{"localhost", "127.0.0.1", "::1"}
	}
	var dnsNames []string
	var ips []net.IP
	seenDNS := make(map[string]struct{})
	seenIP := make(map[string]struct{})

	addDNS := func(name string) {
		if _, ok := seenDNS[name]; ok {
			return
		}
		seenDNS[name] = struct{}{}
		dnsNames = append(dnsNames, name)
	}
	addIP := func(ip net.IP) {
		key := ip.String()
		if _, ok := seenIP[key]; ok {
			return
		}
		seenIP[key] = struct{}{}
		ips = append(ips, ip)
	}

	for _, host := range hosts {
		host = strings.TrimSpace(host)
		if host == "" {
			continue
		}
		// Accept a bracketed IPv6 literal for convenience.
		if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
			host = host[1 : len(host)-1]
		}
		if ip := net.ParseIP(host); ip != nil {
			addIP(ip)
			continue
		}
		if strings.ContainsAny(host, "/:") {
			return nil, nil, fmt.Errorf("internaltls: host %q must be a bare hostname or IP address, not a URL or host:port", host)
		}
		host = strings.TrimSuffix(strings.ToLower(host), ".")
		if host == "" {
			continue
		}
		addDNS(host)
	}
	if len(dnsNames) == 0 && len(ips) == 0 {
		return nil, nil, errors.New("internaltls: no usable hosts were provided")
	}
	return dnsNames, ips, nil
}
