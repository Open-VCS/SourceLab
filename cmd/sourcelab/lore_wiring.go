package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Open-VCS/SourceLab/internal/loreauth"
	"github.com/Open-VCS/SourceLab/internal/loreserver"
)

// loreEndpoints are the URLs the managed Lore child and auth service use.
// Naming them avoids positional string mistakes and records which issuer is
// used for discovery versus signing.
type loreEndpoints struct {
	// Discovery is the internal listener base URL. It is both the first
	// `jwt_issuer` and the issuer the discovery document must report.
	Discovery string
	// Signing is the `iss` minted into SourceLab tokens. It remains an accepted
	// issuer so existing tokens stay valid.
	Signing string
	// Auth is `auth_url`, the gRPC callbacks Lore makes for repository and
	// permission decisions.
	Auth string
	// JWKS is the signing-key endpoint.
	JWKS string
}

// acceptedIssuers builds the `jwt_issuer` list Lore verifies against. The
// internal discovery issuer comes first so Lore advertises and discovers OIDC
// on the internal listener, while the signing issuer remains accepted so tokens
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

func newLegacySecret() (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("generate Lore legacy token secret: %w", err)
	}
	return hex.EncodeToString(raw), nil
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
	loreConfig := loreserver.ConfigFromEnv()
	if cfg.loreServerBinary != "" {
		loreConfig.Binary = cfg.loreServerBinary
	}
	if cfg.loreDataRoot != "" {
		loreConfig.DataRoot = cfg.loreDataRoot
	}
	loreConfig.Auth = loreserver.AuthConfig{
		Issuers:      acceptedIssuers(endpoints.Discovery, endpoints.Signing),
		Audience:     append([]string(nil), cfg.loreAudience...),
		JWKSEndpoint: endpoints.JWKS,
		AuthURL:      endpoints.Auth,
		OIDC: &loreserver.OIDCConfig{
			// Tier 1: no resource or scope template, so a native client keeps
			// the token SourceLab issued instead of exchanging it. Preferred
			// routes clients to the OIDC path rather than the loopback gRPC
			// auth service, which stays available for server-side callbacks.
			ClientID:  cfg.loreOIDCClientID,
			Preferred: true,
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
		status, message, err := callLoreRPC(ctx, target.GRPCAddress, "/urc.rpc.StorageService/Ping", token)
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

// callLoreRPC performs a minimal gRPC-over-h2c unary call. It exists only for
// the readiness probe, keeping the daemon free of a generated gRPC client.
func callLoreRPC(ctx context.Context, address, method, token string) (int, string, error) {
	protocols := new(http.Protocols)
	protocols.SetUnencryptedHTTP2(true)
	client := &http.Client{Transport: &http.Transport{Protocols: protocols}}

	body := []byte{0, 0, 0, 0, 0} // uncompressed empty protobuf message
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+address+method, bytes.NewReader(body))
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
