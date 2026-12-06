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
// Besides the issuer and JWKS, the document advertises the device
// authorization flow (RFC 8628) that native Lore clients use to obtain a
// token. Every endpoint is derived from the same configured issuer clients
// fetch this document from, so discovery never points at a different origin.
func (s *Service) ServeDiscovery(w http.ResponseWriter, r *http.Request) {
	issuer := strings.TrimRight(s.issuerURL(r), "/")
	document := map[string]any{
		"issuer":                                issuer,
		"jwks_uri":                              issuer + JWKSPath,
		"token_endpoint":                        issuer + DeviceTokenPath,
		"device_authorization_endpoint":         issuer + DeviceAuthorizationPath,
		"revocation_endpoint":                   issuer + DeviceRevocationPath,
		"scopes_supported":                      []string{ScopeRead, "lore:write"},
		"grant_types_supported":                 []string{DeviceGrantType, TokenExchangeGrantType},
		"response_types_supported":              []string{"id_token"},
		"token_endpoint_auth_methods_supported": []string{"none"},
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
