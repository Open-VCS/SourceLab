package authapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/Open-VCS/VersionLab/internal/brandmigration"
	"github.com/Open-VCS/VersionLab/internal/instanceconfig"
	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

type oidcSettings struct {
	enabled                bool
	issuer, client, secret string
	origin                 string
}

func oidcConfig(m *instanceconfig.Manager, publicURL string) oidcSettings {
	cfg := oidcSettings{}
	cfg.enabled, _ = m.Value("authentication.web_oidc_enabled").(bool)
	if cfg.enabled {
		cfg.issuer, _ = m.Value("authentication.web_oidc_issuer").(string)
		cfg.client, _ = m.Value("authentication.web_oidc_client_id").(string)
		cfg.secret, _ = m.Value("authentication.web_oidc_client_secret").(string)
		cfg.origin = strings.TrimRight(publicURL, "/")
	}
	return cfg
}

func (s *server) currentWebOIDC() oidcSettings {
	if s.instanceManager != nil {
		return oidcConfig(s.instanceManager, s.cfg.publicURL)
	}
	return s.cfg.webOIDC
}

func (c oidcSettings) active() bool {
	return c.enabled && c.issuer != "" && c.client != "" && c.secret != "" && strings.HasPrefix(c.origin, "https://")
}

func oidcDigest(domain, value string) string {
	sum := sha256.Sum256([]byte(brandmigration.OIDCDigestContext + domain + "\x00" + value))
	return hex.EncodeToString(sum[:])
}

func (c oidcSettings) realm() string {
	return oidcDigest("realm", c.issuer+"\x00"+c.client)
}

func (c oidcSettings) exactIssuerOrigin(u *url.URL) bool {
	issuer, err := url.Parse(c.issuer)
	return err == nil && u != nil && u.Opaque == "" && u.Scheme == "https" &&
		u.Hostname() != "" && strings.EqualFold(u.Host, issuer.Host) && u.User == nil && u.Fragment == ""
}

func (c oidcSettings) validEndpoint(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && c.exactIssuerOrigin(u) && !u.ForceQuery && u.RawQuery == "" && !strings.Contains(raw, "#")
}

type oidcTransport struct {
	base http.RoundTripper
	cfg  oidcSettings
}

type oidcBoundedBody struct {
	io.Reader
	io.Closer
}

func (t oidcTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if !t.cfg.exactIssuerOrigin(req.URL) {
		return nil, errInvalidOIDCProvider
	}
	res, err := t.base.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	res.Body = oidcBoundedBody{Reader: io.LimitReader(res.Body, 2<<20), Closer: res.Body}
	return res, nil
}

var errInvalidOIDCProvider = errors.New("OIDC provider unavailable or unsupported")

// discovery pins browser, token and signing-key destinations to the explicit
// issuer origin. Standard TLS trust applies, including operator-installed CAs.
func (s *server) discoverWebOIDC(ctx context.Context, cfg oidcSettings) (context.Context, *oidc.Provider, *oauth2.Config, error) {
	if !cfg.active() || !cfg.validEndpoint(cfg.issuer) {
		return ctx, nil, nil, errInvalidOIDCProvider
	}
	base := http.DefaultTransport
	if s.oidcHTTP != nil && s.oidcHTTP.Transport != nil {
		// Used only for trusted disposable TLS providers in tests.
		base = s.oidcHTTP.Transport
	}
	client := &http.Client{
		Timeout:   8 * time.Second,
		Transport: oidcTransport{base: base, cfg: cfg},
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	ctx = oidc.ClientContext(ctx, client)
	provider, err := oidc.NewProvider(ctx, cfg.issuer)
	if err != nil {
		return ctx, nil, nil, errInvalidOIDCProvider
	}
	endpoint := provider.Endpoint()
	var meta struct {
		JWKS          string   `json:"jwks_uri"`
		CodeChallenge []string `json:"code_challenge_methods_supported"`
		AuthMethods   []string `json:"token_endpoint_auth_methods_supported"`
	}
	if provider.Claims(&meta) != nil || !cfg.validEndpoint(endpoint.AuthURL) ||
		!cfg.validEndpoint(endpoint.TokenURL) || !cfg.validEndpoint(meta.JWKS) ||
		len(meta.CodeChallenge) > 0 && !slices.Contains(meta.CodeChallenge, "S256") {
		return ctx, nil, nil, errInvalidOIDCProvider
	}
	switch {
	case len(meta.AuthMethods) == 0 || slices.Contains(meta.AuthMethods, "client_secret_basic"):
		endpoint.AuthStyle = oauth2.AuthStyleInHeader
	case slices.Contains(meta.AuthMethods, "client_secret_post"):
		endpoint.AuthStyle = oauth2.AuthStyleInParams
	default:
		return ctx, nil, nil, errInvalidOIDCProvider
	}
	return ctx, provider, &oauth2.Config{
		ClientID: cfg.client, ClientSecret: cfg.secret, Endpoint: endpoint,
		RedirectURL: cfg.origin + WebOIDCCallbackPath, Scopes: []string{oidc.ScopeOpenID},
	}, nil
}

func verifiedWebOIDCToken(ctx context.Context, cfg oidcSettings, provider *oidc.Provider, token *oauth2.Token, nonce string) (*oidc.IDToken, error) {
	if token == nil {
		return nil, errInvalidOIDCProvider
	}
	raw, _ := token.Extra("id_token").(string)
	if raw == "" || len(raw) > 64<<10 {
		return nil, errInvalidOIDCProvider
	}
	idToken, err := provider.VerifierContext(ctx, &oidc.Config{ClientID: cfg.client}).Verify(ctx, raw)
	if err != nil || idToken.Issuer != cfg.issuer || idToken.Nonce != nonce || idToken.Subject == "" ||
		len(idToken.Subject) > 255 || idToken.IssuedAt.IsZero() || idToken.IssuedAt.After(time.Now().Add(time.Minute)) {
		return nil, errInvalidOIDCProvider
	}
	if idToken.AccessTokenHash != "" && idToken.VerifyAccessToken(token.AccessToken) != nil {
		return nil, errInvalidOIDCProvider
	}
	var claims struct {
		AuthorizedParty string `json:"azp"`
	}
	if idToken.Claims(&claims) != nil ||
		(len(idToken.Audience) > 1 || claims.AuthorizedParty != "") && claims.AuthorizedParty != cfg.client {
		return nil, errInvalidOIDCProvider
	}
	return idToken, nil
}
