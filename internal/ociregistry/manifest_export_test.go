package ociregistry

import (
	"crypto/x509"
	"net/http"
	"net/http/httptest"
	"testing"
)

// InspectManifestWithFixtureTLS exercises the production transport policy
// without changing system trust or skipping certificate validation.
func InspectManifestWithFixtureTLS(t *testing.T, issuer *Issuer, registry *httptest.Server, actor, repository, image, ref string) (ManifestMetadata, error) {
	t.Helper()
	client := newManifestClient()
	transport := client.Transport.(*http.Transport)
	t.Cleanup(transport.CloseIdleConnections)
	transport.TLSClientConfig = registry.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
	if transport.TLSClientConfig.RootCAs == nil {
		transport.TLSClientConfig.RootCAs = x509.NewCertPool()
		transport.TLSClientConfig.RootCAs.AddCert(registry.Certificate())
	}
	return issuer.inspectManifest(t.Context(), client, actor, repository, image, ref)
}
