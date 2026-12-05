package loreauth

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	// JWKSPath is the path official Lore fetches for [server.auth.jwk].endpoint.
	JWKSPath = "/.well-known/jwks.json"
	// DiscoveryPath is the OIDC discovery document a `jwt_issuer` URL points at.
	// Official Lore fetches it from the first accepted issuer and requires the
	// document's `issuer` to match that URL exactly.
	DiscoveryPath = "/.well-known/openid-configuration"
)

// ServeJWKS serves the public signing key set. The doc is cacheable; key
// rotation under the same kid is handled by Lore's unknown-key refresh rather
// than by disabling caches.
func (s *Service) ServeJWKS(w http.ResponseWriter, _ *http.Request) {
	body, err := json.Marshal(s.signer.JWKS())
	if err != nil {
		http.Error(w, "could not encode JWKS", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "public, max-age=300")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}

// ServeDiscovery serves the OIDC discovery document Lore resolves through the
// first `jwt_issuer`. The issuer is fixed by configuration rather than read from
// the request Host, so a forwarded or spoofed Host header cannot change it.
//
// The document deliberately advertises only the issuer and its JWKS. SourceLab
// authorizes native clients through tokens issued elsewhere (Tier 1), so there
// is no interactive authorization or token endpoint to advertise; clients that
// require a device or token endpoint must not be pointed here.
func (s *Service) ServeDiscovery(w http.ResponseWriter, r *http.Request) {
	issuer := strings.TrimRight(s.issuerURL(r), "/")
	document := map[string]any{
		"issuer":                                issuer,
		"jwks_uri":                              issuer + JWKSPath,
		"response_types_supported":              []string{"id_token"},
		"subject_types_supported":               []string{"public"},
		"id_token_signing_alg_values_supported": []string{AlgorithmRS256},
	}
	body, err := json.Marshal(document)
	if err != nil {
		http.Error(w, "could not encode discovery document", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}

func (s *Service) issuerURL(_ *http.Request) string {
	// A configured issuer wins over the request so a forwarded or spoofed Host
	// header cannot change what the discovery document advertises.
	for _, candidate := range []string{s.discoveryIssuer, s.publicURL} {
		if candidate = strings.TrimSpace(candidate); candidate != "" {
			return candidate
		}
	}
	if parsed, err := url.Parse(strings.TrimSpace(s.issuer)); err == nil && parsed.Scheme != "" && parsed.Host != "" {
		return s.issuer
	}
	// No configured URL: report a fixed loopback issuer rather than trusting an
	// attacker-controlled Host header.
	return "http://127.0.0.1"
}

// NewHTTPServer returns a server that speaks HTTP/1 and unencrypted HTTP/2 on
// the same listener. Official Lore connects to a loopback `http://` auth_url
// with h2c, so this is the listener shape the daemon must use.
func NewHTTPServer(addr string, handler http.Handler) *http.Server {
	protocols := new(http.Protocols)
	protocols.SetHTTP1(true)
	protocols.SetUnencryptedHTTP2(true)
	return &http.Server{
		Addr:              addr,
		Handler:           handler,
		Protocols:         protocols,
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
}
