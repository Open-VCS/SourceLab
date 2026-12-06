package internaltls

import (
	"crypto/tls"
	"errors"
	"fmt"
	"strings"
)

// Manual builds a static server tls.Config from operator-supplied certificate,
// private key and CA files. All three inputs are required.
//
// The returned tls.Config serves the leaf plus the intermediate certificates
// that x509 actually used to reach a trust anchor. The returned PEM contains
// only the self-signed CA roots from CAFile; intermediates and non-CA
// certificates are never included in the child-trust bundle.
//
// Unlike Prepare, Manual does not generate or renew anything; it is intended
// for operators who manage certificate rotation themselves.
func Manual(files Files, hosts []string) (*tls.Config, []byte, error) {
	if strings.TrimSpace(files.CertFile) == "" || strings.TrimSpace(files.KeyFile) == "" || strings.TrimSpace(files.CAFile) == "" {
		return nil, nil, errors.New("internaltls: Manual requires certificate, private key and CA files")
	}
	material, err := loadAndValidate(files, hosts)
	if err != nil {
		return nil, nil, err
	}
	if len(material.roots) == 0 {
		return nil, nil, fmt.Errorf("internaltls: CA file %s contains no self-signed CA root to use as a trust anchor", files.CAFile)
	}
	caPEM := encodeCertificates(material.roots)
	if len(caPEM) == 0 {
		return nil, nil, fmt.Errorf("internaltls: CA file %s produced an empty trust bundle", files.CAFile)
	}
	cfg := &tls.Config{
		MinVersion: tls.VersionTLS12,
		Certificates: []tls.Certificate{{
			Certificate: material.servedChain,
			PrivateKey:  material.key,
			Leaf:        material.verified.Leaf,
		}},
	}
	return cfg, caPEM, nil
}
