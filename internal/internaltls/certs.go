package internaltls

import (
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	caCertFile = "ca.crt"
	caKeyFile  = "ca.key"
	certFile   = "server.crt"
	keyFile    = "server.key"

	caValidity   = 10 * 365 * 24 * time.Hour
	leafValidity = 397 * 24 * time.Hour
	renewBefore  = 30 * 24 * time.Hour
	clockSkew    = time.Hour
)

func createCA(now time.Time) (*x509.Certificate, *ecdsa.PrivateKey, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, fmt.Errorf("internaltls: generate CA key: %w", err)
	}
	serial, err := randomSerial()
	if err != nil {
		return nil, nil, err
	}
	template := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: "SourceLab Internal CA", Organization: []string{"SourceLab"}},
		NotBefore:             now.Add(-clockSkew),
		NotAfter:              now.Add(caValidity),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
		MaxPathLenZero:        true,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		return nil, nil, fmt.Errorf("internaltls: create CA certificate: %w", err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, nil, fmt.Errorf("internaltls: parse new CA certificate: %w", err)
	}
	return cert, key, nil
}

// renewCACertificate re-issues the CA certificate for another validity period
// while keeping the existing key pair and Subject. Keeping both means leaves
// signed by this CA continue to verify against copies of the previous CA
// certificate: chain building matches trust anchors by Subject and public key,
// not by certificate bytes. The CA private key is never rotated implicitly.
func renewCACertificate(old *x509.Certificate, key *ecdsa.PrivateKey, now time.Time) (*x509.Certificate, error) {
	serial, err := randomSerial()
	if err != nil {
		return nil, err
	}
	template := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               old.Subject,
		SubjectKeyId:          old.SubjectKeyId,
		NotBefore:             now.Add(-clockSkew),
		NotAfter:              now.Add(caValidity),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
		MaxPathLen:            old.MaxPathLen,
		MaxPathLenZero:        old.MaxPathLenZero,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		return nil, fmt.Errorf("internaltls: renew CA certificate: %w", err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, fmt.Errorf("internaltls: parse renewed CA certificate: %w", err)
	}
	return cert, nil
}

func createLeaf(caCert *x509.Certificate, caKey *ecdsa.PrivateKey, dnsNames []string, ips []net.IP, now time.Time) (*x509.Certificate, *ecdsa.PrivateKey, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, fmt.Errorf("internaltls: generate leaf key: %w", err)
	}
	serial, err := randomSerial()
	if err != nil {
		return nil, nil, err
	}
	commonName := "sourcelab"
	if len(dnsNames) > 0 {
		commonName = dnsNames[0]
	} else if len(ips) > 0 {
		commonName = ips[0].String()
	}
	template := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: commonName, Organization: []string{"SourceLab"}},
		NotBefore:    now.Add(-clockSkew),
		NotAfter:     now.Add(leafValidity),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     dnsNames,
		IPAddresses:  ips,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, caCert, &key.PublicKey, caKey)
	if err != nil {
		return nil, nil, fmt.Errorf("internaltls: create leaf certificate: %w", err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, nil, fmt.Errorf("internaltls: parse leaf certificate: %w", err)
	}
	return cert, key, nil
}

func randomSerial() (*big.Int, error) {
	limit := new(big.Int).Lsh(big.NewInt(1), 128)
	serial, err := rand.Int(rand.Reader, limit)
	if err != nil {
		return nil, fmt.Errorf("internaltls: generate certificate serial: %w", err)
	}
	return serial, nil
}

func loadKeyPair(certPath, keyPath string) (*x509.Certificate, crypto.Signer, error) {
	certData, err := os.ReadFile(certPath)
	if err != nil {
		return nil, nil, fmt.Errorf("read certificate %s: %w", certPath, err)
	}
	certBlock, _ := pem.Decode(certData)
	if certBlock == nil {
		return nil, nil, fmt.Errorf("certificate %s is not PEM", certPath)
	}
	cert, err := x509.ParseCertificate(certBlock.Bytes)
	if err != nil {
		return nil, nil, fmt.Errorf("parse certificate %s: %w", certPath, err)
	}
	keyData, err := os.ReadFile(keyPath)
	if err != nil {
		return nil, nil, fmt.Errorf("read private key %s: %w", keyPath, err)
	}
	keyBlock, _ := pem.Decode(keyData)
	if keyBlock == nil {
		return nil, nil, fmt.Errorf("private key %s is not PEM", keyPath)
	}
	key, err := parsePrivateKey(keyBlock.Bytes)
	if err != nil {
		return nil, nil, fmt.Errorf("parse private key %s: %w", keyPath, err)
	}
	if !publicKeysEqual(cert.PublicKey, key.Public()) {
		return nil, nil, fmt.Errorf("certificate %s and private key %s do not match", certPath, keyPath)
	}
	// Private keys are always re-secured on load so permissions survive a
	// restart even if the files were copied in with a lax umask.
	if err := os.Chmod(keyPath, 0o600); err != nil {
		// During a non-root upgrade the old generated key may be readable
		// through its ACL, but chmod still requires ownership. Secure the
		// same key atomically so the CA and its clients keep their trust.
		if !errors.Is(err, os.ErrPermission) {
			return nil, nil, fmt.Errorf("secure private key %s: %w", keyPath, err)
		}
		if err := writeFileAtomic(keyPath, keyData, 0o600); err != nil {
			return nil, nil, fmt.Errorf("secure inherited private key %s: %w", keyPath, err)
		}
	}
	return cert, key, nil
}

func parsePrivateKey(der []byte) (crypto.Signer, error) {
	if parsed, err := x509.ParsePKCS8PrivateKey(der); err == nil {
		if signer, ok := parsed.(crypto.Signer); ok {
			return signer, nil
		}
		return nil, errors.New("unsupported private key type")
	}
	if key, err := x509.ParseECPrivateKey(der); err == nil {
		return key, nil
	}
	if key, err := x509.ParsePKCS1PrivateKey(der); err == nil {
		return key, nil
	}
	return nil, errors.New("private key is not PKCS#8, EC or PKCS#1")
}

func publicKeysEqual(a, b crypto.PublicKey) bool {
	aDER, err := x509.MarshalPKIXPublicKey(a)
	if err != nil {
		return false
	}
	bDER, err := x509.MarshalPKIXPublicKey(b)
	if err != nil {
		return false
	}
	return bytes.Equal(aDER, bDER)
}

func writeCertificate(path string, cert *x509.Certificate) error {
	data := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Raw})
	return writeFileAtomic(path, data, 0o644)
}

func writePrivateKey(path string, key crypto.Signer) error {
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return fmt.Errorf("internaltls: encode private key: %w", err)
	}
	data := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
	return writeFileAtomic(path, data, 0o600)
}

// writeFileAtomic replaces path via a temporary file in the same directory so a
// crash never leaves a partially written certificate or key behind.
func writeFileAtomic(path string, data []byte, mode os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return fmt.Errorf("internaltls: create temporary file for %s: %w", path, err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)

	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return fmt.Errorf("internaltls: write %s: %w", path, err)
	}
	if err := tmp.Chmod(mode); err != nil {
		tmp.Close()
		return fmt.Errorf("internaltls: set mode on %s: %w", path, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("internaltls: close %s: %w", path, err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("internaltls: replace %s: %w", path, err)
	}
	if err := os.Chmod(path, mode); err != nil {
		return fmt.Errorf("internaltls: secure %s: %w", path, err)
	}
	return nil
}

func ensureDir(dir string) error {
	info, err := os.Stat(dir)
	if errors.Is(err, os.ErrNotExist) {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fmt.Errorf("internaltls: create certificate directory %s: %w", dir, err)
		}
		return nil
	}
	if err != nil {
		return fmt.Errorf("internaltls: inspect certificate directory %s: %w", dir, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("internaltls: certificate path %s is not a directory", dir)
	}
	return nil
}

func regularFileExists(path string) (bool, error) {
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("internaltls: inspect %s: %w", path, err)
	}
	if info.IsDir() {
		return false, fmt.Errorf("internaltls: %s is a directory, expected a file", path)
	}
	return true, nil
}

// loadOrCreateCA reuses the persistent CA and never rotates its key implicitly.
// A renewed certificate keeps the old key and Subject so existing trust anchors
// keep validating new leaves.
func loadOrCreateCA(dir string, now time.Time) (*x509.Certificate, *ecdsa.PrivateKey, error) {
	certPath := filepath.Join(dir, caCertFile)
	keyPath := filepath.Join(dir, caKeyFile)

	certExists, err := regularFileExists(certPath)
	if err != nil {
		return nil, nil, err
	}
	keyExists, err := regularFileExists(keyPath)
	if err != nil {
		return nil, nil, err
	}
	if certExists != keyExists {
		return nil, nil, fmt.Errorf("internaltls: CA material in %s is incomplete (%s exists: %t, %s exists: %t); refusing to rotate a trusted CA, restore the missing file or remove the directory deliberately", dir, caCertFile, certExists, caKeyFile, keyExists)
	}
	if !certExists {
		cert, key, err := createCA(now)
		if err != nil {
			return nil, nil, err
		}
		if err := writeCertificate(certPath, cert); err != nil {
			return nil, nil, err
		}
		if err := writePrivateKey(keyPath, key); err != nil {
			return nil, nil, err
		}
		return cert, key, nil
	}

	cert, signer, err := loadKeyPair(certPath, keyPath)
	if err != nil {
		return nil, nil, fmt.Errorf("internaltls: load CA: %w", err)
	}
	key, ok := signer.(*ecdsa.PrivateKey)
	if !ok {
		return nil, nil, fmt.Errorf("internaltls: CA private key %s must be ECDSA", keyPath)
	}
	if !cert.IsCA {
		return nil, nil, fmt.Errorf("internaltls: CA certificate %s is not a certificate authority", certPath)
	}
	if needsRenewal(cert.NotAfter, now) || now.Before(cert.NotBefore) {
		renewed, err := renewCACertificate(cert, key, now)
		if err != nil {
			return nil, nil, err
		}
		if err := writeCertificate(certPath, renewed); err != nil {
			return nil, nil, err
		}
		cert = renewed
	}
	return cert, key, nil
}

func needsRenewal(notAfter, now time.Time) bool {
	return !now.Add(renewBefore).Before(notAfter)
}

func leafUsable(cert *x509.Certificate, ca *x509.Certificate, dnsNames []string, ips []net.IP, now time.Time) bool {
	if needsRenewal(cert.NotAfter, now) || now.Add(clockSkew).Before(cert.NotBefore) {
		return false
	}
	if cert.CheckSignatureFrom(ca) != nil {
		return false
	}
	return certificateCovers(cert, dnsNames, ips)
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
