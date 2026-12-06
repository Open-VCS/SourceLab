package internaltls

import (
	"bytes"
	"crypto"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
)

// Files identifies operator-supplied TLS material for validation.
type Files struct {
	// CertFile is the leaf certificate PEM. It may contain additional
	// intermediate certificates after the leaf.
	CertFile string
	// KeyFile is the private key matching the leaf certificate.
	KeyFile string
	// CAFile is optional for Validate and required for Manual. Self-signed CA
	// certificates are trust anchors; non-self-signed CA certificates are
	// treated as intermediates; non-CA certificates are ignored for trust.
	CAFile string
}

// Verified is the result of validating a Files set.
type Verified struct {
	Leaf *x509.Certificate
	// Intermediates is the chain that x509 actually used between the leaf and
	// its root, in leaf-to-root order.
	Intermediates []*x509.Certificate
	// Roots contains the self-signed CA trust anchors from CAFile.
	Roots    []*x509.Certificate
	NotAfter time.Time
}

// Validate checks operator-supplied certificate, key and optional CA material.
// It verifies that the key matches the leaf, that the leaf is currently valid,
// that the leaf covers every requested host, and (when CAFile is set) that the
// leaf builds a chain to the supplied self-signed CA trust anchors using any
// intermediates in the certificate file or CA file.
func Validate(files Files, hosts []string) (*Verified, error) {
	material, err := loadAndValidate(files, hosts)
	if err != nil {
		return nil, err
	}
	return material.verified, nil
}

// validatedMaterial holds the result of reading and validating Files once so
// Manual can build a tls.Config without re-reading the serving key.
type validatedMaterial struct {
	verified    *Verified
	key         crypto.Signer
	servedChain [][]byte
	roots       []*x509.Certificate
}

func loadAndValidate(files Files, hosts []string) (*validatedMaterial, error) {
	certFile := strings.TrimSpace(files.CertFile)
	keyFile := strings.TrimSpace(files.KeyFile)
	if certFile == "" || keyFile == "" {
		return nil, errors.New("internaltls: certificate and private key files are required")
	}

	certPEM, err := os.ReadFile(certFile)
	if err != nil {
		return nil, fmt.Errorf("internaltls: read certificate %s: %w", certFile, err)
	}
	keyPEM, err := os.ReadFile(keyFile)
	if err != nil {
		return nil, fmt.Errorf("internaltls: read private key %s: %w", keyFile, err)
	}
	pair, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return nil, fmt.Errorf("internaltls: certificate %s and key %s are unusable (the key must match the certificate): %w", certFile, keyFile, err)
	}
	key, ok := pair.PrivateKey.(crypto.Signer)
	if !ok {
		return nil, fmt.Errorf("internaltls: private key %s is not usable for signing", keyFile)
	}

	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		return nil, fmt.Errorf("internaltls: parse leaf certificate %s: %w", certFile, err)
	}
	now := time.Now()
	if now.Before(leaf.NotBefore) {
		return nil, fmt.Errorf("internaltls: certificate %s is not valid until %s", certFile, leaf.NotBefore.UTC().Format(time.RFC3339))
	}
	if now.After(leaf.NotAfter) {
		return nil, fmt.Errorf("internaltls: certificate %s expired at %s", certFile, leaf.NotAfter.UTC().Format(time.RFC3339))
	}

	fileIntermediates := make([]*x509.Certificate, 0, len(pair.Certificate)-1)
	for _, der := range pair.Certificate[1:] {
		cert, err := x509.ParseCertificate(der)
		if err != nil {
			return nil, fmt.Errorf("internaltls: parse intermediate certificate in %s: %w", certFile, err)
		}
		fileIntermediates = append(fileIntermediates, cert)
	}

	var roots []*x509.Certificate
	poolIntermediates := append([]*x509.Certificate(nil), fileIntermediates...)
	caFile := strings.TrimSpace(files.CAFile)
	if caFile != "" {
		caPEM, err := os.ReadFile(caFile)
		if err != nil {
			return nil, fmt.Errorf("internaltls: read CA certificate %s: %w", caFile, err)
		}
		caCerts, err := parseCertificates(caPEM, caFile)
		if err != nil {
			return nil, err
		}
		for _, cert := range caCerts {
			if !cert.IsCA {
				// A leaf bundled into a trust file must never become an anchor.
				continue
			}
			if isSelfSigned(cert) {
				roots = append(roots, cert)
				continue
			}
			poolIntermediates = append(poolIntermediates, cert)
		}
		roots = dedupeCertificates(roots)
		poolIntermediates = dedupeCertificates(poolIntermediates)
		if len(roots) == 0 {
			return nil, fmt.Errorf("internaltls: CA file %s contains no self-signed CA root to use as a trust anchor", caFile)
		}
	}

	verified := &Verified{Leaf: leaf, NotAfter: leaf.NotAfter, Roots: roots}
	var computedChain []*x509.Certificate
	names := hosts
	if len(names) == 0 {
		names = []string{""}
	}
	for _, host := range names {
		host = strings.TrimSpace(host)
		if host != "" {
			if err := leaf.VerifyHostname(host); err != nil {
				return nil, fmt.Errorf("internaltls: certificate %s does not cover host %q: %w", certFile, host, err)
			}
		}
		if len(roots) == 0 {
			continue
		}
		chain, err := verifyChain(leaf, roots, poolIntermediates, now)
		if err != nil {
			if host != "" {
				return nil, fmt.Errorf("internaltls: certificate %s does not chain to %s for host %q: %w", certFile, caFile, host, err)
			}
			return nil, fmt.Errorf("internaltls: certificate %s does not chain to %s: %w", certFile, caFile, err)
		}
		if computedChain == nil {
			computedChain = chain
		}
	}

	material := &validatedMaterial{
		verified: verified,
		key:      key,
		roots:    roots,
	}
	if computedChain != nil {
		// Serve exactly the chain x509 verified: leaf plus the intermediates
		// that joined it to the root, never the root itself.
		material.servedChain = [][]byte{computedChain[0].Raw}
		if len(computedChain) > 2 {
			for _, cert := range computedChain[1 : len(computedChain)-1] {
				verified.Intermediates = append(verified.Intermediates, cert)
				material.servedChain = append(material.servedChain, cert.Raw)
			}
		}
	} else {
		// Validate without CAFile: no chain was computed, so report what the
		// certificate file declared.
		verified.Intermediates = dedupeCertificates(fileIntermediates)
		material.servedChain = [][]byte{leaf.Raw}
		for _, cert := range fileIntermediates {
			material.servedChain = append(material.servedChain, cert.Raw)
		}
	}
	return material, nil
}

func verifyChain(leaf *x509.Certificate, roots, intermediates []*x509.Certificate, now time.Time) ([]*x509.Certificate, error) {
	opts := x509.VerifyOptions{
		Roots:         x509.NewCertPool(),
		Intermediates: x509.NewCertPool(),
		CurrentTime:   now,
		KeyUsages:     []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	for _, cert := range roots {
		opts.Roots.AddCert(cert)
	}
	for _, cert := range intermediates {
		opts.Intermediates.AddCert(cert)
	}
	chains, err := leaf.Verify(opts)
	if err != nil {
		return nil, err
	}
	if len(chains) == 0 || len(chains[0]) == 0 {
		return nil, errors.New("no verified certificate chain was produced")
	}
	return chains[0], nil
}

func parseCertificates(data []byte, path string) ([]*x509.Certificate, error) {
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
			return nil, fmt.Errorf("internaltls: parse certificate in %s: %w", path, err)
		}
		certs = append(certs, cert)
	}
	if len(certs) == 0 {
		return nil, fmt.Errorf("internaltls: %s contains no PEM certificates", path)
	}
	return certs, nil
}

func encodeCertificates(certs []*x509.Certificate) []byte {
	var out bytes.Buffer
	for _, cert := range certs {
		out.Write(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Raw}))
	}
	return out.Bytes()
}

func isSelfSigned(cert *x509.Certificate) bool {
	return bytes.Equal(cert.RawSubject, cert.RawIssuer) && cert.CheckSignatureFrom(cert) == nil
}

func dedupeCertificates(certs []*x509.Certificate) []*x509.Certificate {
	seen := make(map[string]struct{}, len(certs))
	var out []*x509.Certificate
	for _, cert := range certs {
		key := string(cert.Raw)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, cert)
	}
	return out
}
