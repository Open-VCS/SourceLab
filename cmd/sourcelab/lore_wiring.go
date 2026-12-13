package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/loreauth"
	"github.com/Open-VCS/SourceLab/internal/loreserver"
)

// loreEndpoints are the advertised URLs the managed Lore child and native
// clients use. They default to SOURCELAB_PUBLIC_URL, never the internal
// listener. Clients reach the public entry point; the child uses the same
// HTTPS URLs through the container's loopback host mapping.
type loreEndpoints struct {
	// Discovery is the external OIDC issuer. It is the first `jwt_issuer` and
	// the `iss` the discovery document reports.
	Discovery string
	// Signing is the `iss` minted into SourceLab tokens. It remains an accepted
	// issuer so existing tokens stay valid.
	Signing string
	// Auth is `auth_url`, the gRPC callbacks Lore makes for repository and
	// permission decisions. Both the child and native clients must reach it.
	Auth string
	// JWKS is the signing-key endpoint.
	JWKS string
	// Internal is the listener used only for in-process dialing and health. It
	// is never advertised.
	Internal string
}

// resolveLoreEndpoints separates advertised endpoints from the internal
// listener. Every advertised default is SOURCELAB_PUBLIC_URL; explicit
// SOURCELAB_LORE_AUTH_* overrides win. When the public URL is loopback (local
// development) loopback endpoints are legitimate; when it is externally
// reachable, a loopback advertised endpoint is rejected because neither remote
// clients can use it.
func resolveLoreEndpoints(publicURL, internalBase string, managers ...*instanceconfig.Manager) (loreEndpoints, []string, error) {
	var manager *instanceconfig.Manager
	if len(managers) > 0 {
		manager = managers[0]
	}
	external := strings.TrimRight(strings.TrimSpace(publicURL), "/")
	base := external
	var warnings []string
	if base == "" {
		base = strings.TrimRight(strings.TrimSpace(internalBase), "/")
		warnings = append(warnings,
			"SOURCELAB_PUBLIC_URL is not set; advertising loopback Lore auth endpoints for local development only")
	}
	endpoints := loreEndpoints{
		Discovery: lookupRuntimeSetting(manager, "authentication.lore_discovery_issuer", base, "SOURCELAB_LORE_AUTH_DISCOVERY_ISSUER"),
		Signing:   lookupRuntimeSetting(manager, "authentication.lore_signing_issuer", base, "SOURCELAB_LORE_AUTH_ISSUER", "SOURCELAB_LORE_JWT_ISSUER"),
		Auth:      lookupRuntimeSetting(manager, "authentication.lore_auth_url", base, "SOURCELAB_LORE_AUTH_URL"),
		JWKS:      lookupRuntimeSetting(manager, "authentication.lore_jwks_url", base+loreauth.JWKSPath, "SOURCELAB_LORE_AUTH_JWKS_URL", "SOURCELAB_LORE_JWKS_URL"),
		Internal:  internalBase,
	}
	if external == "" || isLoopbackURL(external) {
		return endpoints, warnings, nil
	}
	for _, endpoint := range []struct {
		name  string
		value string
	}{
		{"SOURCELAB_LORE_AUTH_DISCOVERY_ISSUER", endpoints.Discovery},
		{"auth_url", endpoints.Auth},
		{"SOURCELAB_LORE_AUTH_JWKS_URL", endpoints.JWKS},
	} {
		if !isHTTPURL(endpoint.value) {
			return loreEndpoints{}, warnings, fmt.Errorf(
				"loreserver: advertised %s %q must be an http(s) URL reachable by native clients",
				endpoint.name, endpoint.value)
		}
		if isLoopbackURL(endpoint.value) {
			return loreEndpoints{}, warnings, fmt.Errorf(
				"loreserver: advertised %s %q is loopback while SOURCELAB_PUBLIC_URL %q is not; clients cannot reach it",
				endpoint.name, endpoint.value, external)
		}
	}
	if isLoopbackURL(endpoints.Signing) {
		warnings = append(warnings, fmt.Sprintf(
			"jwt_issuer %q is loopback while SOURCELAB_PUBLIC_URL %q is not; tokens issued under it remain accepted, but the external discovery issuer is authoritative",
			endpoints.Signing, external))
	}
	return endpoints, warnings, nil
}

func isHTTPURL(value string) bool {
	parsed, err := url.Parse(strings.TrimSpace(value))
	return err == nil && (parsed.Scheme == "http" || parsed.Scheme == "https") && parsed.Host != ""
}

func isLoopbackURL(value string) bool {
	parsed, err := url.Parse(strings.TrimSpace(value))
	if err != nil || parsed.Host == "" {
		return false
	}
	host := parsed.Hostname()
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// acceptedIssuers builds the `jwt_issuer` list Lore verifies against. The
// external discovery issuer comes first so Lore advertises and discovers OIDC
// through the public entry point, while the signing issuer remains accepted so tokens
// already issued under the public issuer keep working. Only the discovery
// issuer is normalised; the signing issuer must match issued JWTs byte for
// byte.
func acceptedIssuers(discoveryIssuer, signingIssuer string) []string {
	issuers := make([]string, 0, 2)
	seen := make(map[string]struct{}, 2)
	add := func(value string) {
		if value == "" {
			return
		}
		if _, duplicate := seen[value]; duplicate {
			return
		}
		seen[value] = struct{}{}
		issuers = append(issuers, value)
	}
	add(strings.TrimRight(strings.TrimSpace(discoveryIssuer), "/"))
	add(strings.TrimSpace(signingIssuer))
	return issuers
}

// supervisorConfig binds the managed Lore child to SourceLab's auth service.
// Authentication is always configured, including loopback development, so no
// unauthenticated Lore fallback is exposed.
func supervisorConfig(
	cfg config,
	authService *loreauth.Service,
	endpoints loreEndpoints,
	stderr io.Writer,
) (loreserver.Config, error) {
	var loreConfig loreserver.Config
	if cfg.configuration == nil {
		loreConfig = loreserver.ConfigFromEnv()
	} else {
		loreConfig = managedLoreConfig(cfg.configuration)
	}
	if cfg.loreServerBinary != "" {
		loreConfig.Binary = cfg.loreServerBinary
	}
	if cfg.loreDataRoot != "" {
		loreConfig.DataRoot = cfg.loreDataRoot
	}
	if cfg.lorePublicURL != "" {
		loreConfig.PublicURL = cfg.lorePublicURL
	}
	loreConfig.Auth = loreserver.AuthConfig{
		Issuers:      acceptedIssuers(endpoints.Discovery, endpoints.Signing),
		Audience:     append([]string(nil), cfg.loreAudience...),
		JWKSEndpoint: endpoints.JWKS,
		AuthURL:      endpoints.Auth,
		OIDC: &loreserver.OIDCConfig{
			// Tier 1: no resource or scope template, so a native client keeps
			// the token SourceLab issued instead of exchanging it. OIDC is
			// advertised (discovery and JWKS) but not preferred: a PAT stored
			// with `lore auth login --token-type lore --auth-url <public URL>`
			// is keyed by that auth URL, and preferring OIDC makes later remote
			// operations look under `oidc+<issuer>` and report "Not
			// authenticated". Browser approvals and PATs both resolve through the
			// advertised auth URL.
			ClientID:  cfg.loreOIDCClientID,
			Preferred: false,
		},
	}
	loreConfig.ReadinessProbe = newAuthenticatedReadinessProbe(authService, endpoints.Signing, cfg.loreAudience)
	loreConfig.LogWriter = stderr
	if loreConfig.LogPrefix == "" {
		loreConfig.LogPrefix = "lore: "
	}
	return loreConfig, nil
}

// newAuthenticatedReadinessProbe proves the child verifies SourceLab-issued
// JWTs. The unauthenticated /health_check endpoint alone does not establish
// that native clients can authenticate.
func newAuthenticatedReadinessProbe(
	authService *loreauth.Service,
	issuer string,
	audience []string,
) loreserver.ReadinessProbe {
	return loreserver.ReadinessProbeFunc(func(ctx context.Context, target loreserver.ReadinessTarget) error {
		token, err := readinessToken(authService, issuer, audience, time.Now().UTC())
		if err != nil {
			return err
		}
		// No partition metadata is sent. A valid token reaches the handler,
		// which rejects the empty request; an invalid token is rejected by
		// Lore's JWT interceptor first.
		tlsConfig, err := probeTLSConfig(target)
		if err != nil {
			return err
		}
		status, message, err := callLoreRPCWithTLS(ctx, target.GRPCAddress, "/urc.rpc.StorageService/Ping", token, tlsConfig)
		if err != nil {
			return err
		}
		switch status {
		case 0, 3, 5: // OK, InvalidArgument, NotFound: JWT accepted.
			return nil
		case 7: // PermissionDenied: Lore's JWT interceptor refused the token.
			return fmt.Errorf("Lore rejected the SourceLab readiness token: %s", message)
		default:
			return fmt.Errorf("Lore authenticated readiness RPC returned status %d: %s", status, message)
		}
	})
}

// probeTLSConfig verifies the public listener certificate during the
// authenticated readiness probe. It never skips verification: the generated CA
// is the trust anchor, otherwise the system roots and the advertised host are
// used.
func probeTLSConfig(target loreserver.ReadinessTarget) (*tls.Config, error) {
	if !target.GRPCUseTLS {
		return nil, nil
	}
	config := &tls.Config{
		MinVersion: tls.VersionTLS12,
		ServerName: target.GRPCServerName,
	}
	if target.GRPCRootCAFile != "" {
		data, err := os.ReadFile(target.GRPCRootCAFile)
		if err != nil {
			return nil, fmt.Errorf("Lore readiness trust anchor: %w", err)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(data) {
			return nil, fmt.Errorf("Lore readiness trust anchor %s is not a PEM certificate", target.GRPCRootCAFile)
		}
		config.RootCAs = pool
	}
	return config, nil
}

func readinessToken(authService *loreauth.Service, issuer string, audience []string, now time.Time) (string, error) {
	if authService == nil || authService.Signer() == nil {
		return "", fmt.Errorf("Lore readiness token: signer unavailable")
	}
	claims := loreauth.Claims{
		Subject:   "sourcelab-readiness",
		Audience:  append([]string(nil), audience...),
		Issuer:    issuer,
		IssuedAt:  now.Unix(),
		ExpiresAt: now.Add(time.Minute).Unix(),
		JTI:       fmt.Sprintf("sourcelab-readiness-%d", now.UnixNano()),
		Scope:     "lore:read",
	}
	payload, err := json.Marshal(claims)
	if err != nil {
		return "", fmt.Errorf("Lore readiness token claims: %w", err)
	}
	token, err := authService.Signer().SignPayload(payload)
	if err != nil {
		return "", fmt.Errorf("Lore readiness token signing: %w", err)
	}
	return token, nil
}

// callLoreRPC performs a minimal plaintext gRPC-over-h2c unary call. It exists
// only for the readiness probe, keeping the daemon free of a generated gRPC
// client.
func callLoreRPC(ctx context.Context, address, method, token string) (int, string, error) {
	return callLoreRPCWithTLS(ctx, address, method, token, nil)
}

// callLoreRPCWithTLS performs a minimal unary gRPC call over h2c or TLS. A nil
// TLS config selects plaintext; a non-nil config always verifies the server.
func callLoreRPCWithTLS(ctx context.Context, address, method, token string, tlsConfig *tls.Config) (int, string, error) {
	protocols := new(http.Protocols)
	scheme := "http"
	transport := &http.Transport{Protocols: protocols}
	// This transport serves one probe. Release its connection after reading
	// and closing the response so repeated checks don't occupy the router's
	// bounded connection slots indefinitely.
	defer transport.CloseIdleConnections()
	if tlsConfig != nil {
		protocols.SetHTTP2(true)
		transport.TLSClientConfig = tlsConfig
		scheme = "https"
	} else {
		protocols.SetUnencryptedHTTP2(true)
	}
	client := &http.Client{Transport: transport}

	body := []byte{0, 0, 0, 0, 0} // uncompressed empty protobuf message
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, scheme+"://"+address+method, bytes.NewReader(body))
	if err != nil {
		return 0, "", fmt.Errorf("Lore readiness request: %w", err)
	}
	request.Header.Set("Content-Type", "application/grpc")
	request.Header.Set("TE", "trailers")
	request.Header.Set("Authorization", "Bearer "+token)
	response, err := client.Do(request)
	if err != nil {
		return 0, "", fmt.Errorf("Lore readiness RPC: %w", err)
	}
	defer func() { _ = response.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 64*1024))
	status := response.Trailer.Get("Grpc-Status")
	if status == "" {
		status = response.Header.Get("Grpc-Status")
	}
	if status == "" {
		if response.StatusCode == http.StatusOK {
			return 0, "", nil
		}
		return 0, "", fmt.Errorf("Lore readiness RPC returned HTTP %s without gRPC status", response.Status)
	}
	code, err := strconv.Atoi(status)
	if err != nil {
		return 0, "", fmt.Errorf("Lore readiness RPC returned malformed gRPC status %q", status)
	}
	message := response.Trailer.Get("Grpc-Message")
	if message == "" {
		message = response.Header.Get("Grpc-Message")
	}
	return code, message, nil
}
