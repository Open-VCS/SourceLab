package authapi

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// The header is fixed and includes the kid the previous Rust implementation
// wrote, so tokens produced by the Go backend remain byte-compatible for the
// short-lived managed-token flow.
const loreJWTHeader = `{"alg":"HS256","typ":"JWT","kid":"versionlab"}`

type managedTokenClaims struct {
	Subject           string   `json:"sub"`
	Audience          []string `json:"aud"`
	Issuer            string   `json:"iss"`
	IssuedAt          int64    `json:"iat"`
	ExpiresAt         int64    `json:"exp"`
	JTI               string   `json:"jti"`
	Scope             string   `json:"scope"`
	Environment       string   `json:"env"`
	Name              string   `json:"name"`
	Username          string   `json:"username"`
	PreferredUsername string   `json:"preferred_username"`
}

// TokenClaims is the verified subset of a VersionLab-issued managed Lore JWT.
type TokenClaims struct {
	// Subject is the VersionLab user ID from the `sub` claim.
	Subject string
	// JTI is the token identifier used for revocation lookup.
	JTI string
	// Scope is the canonical space-delimited scope claim.
	Scope string
	// ExpiresAt is the `exp` claim as a Unix timestamp.
	ExpiresAt int64
}

// mintLoreTokenForClient prefers the asymmetric issuer wired by cmd so stock
// Lore can verify the token against the JWKS, and falls back to the legacy
// HS256 format when no issuer is installed (unit tests, older wiring).
func mintLoreTokenForClient(
	secret, userID, username, jti, scope string,
	now, expiresAt time.Time,
	hostname string,
) (string, error) {
	if loreTokenIssuer != nil {
		return loreTokenIssuer(userID, username, jti, scope, expiresAt)
	}
	return mintManagedLoreToken(secret, userID, username, jti, scope, now, expiresAt, hostname)
}

// mintManagedLoreToken signs a managed Lore JWT. hostname is appended to the
// audience when non-empty, matching the Rust mint_managed behaviour.
func mintManagedLoreToken(
	secret, userID, username, jti, scope string,
	now, expiresAt time.Time,
	hostname string,
) (string, error) {
	audience := []string{"lore"}
	if hostname != "" {
		audience = append(audience, hostname)
	}
	claims := managedTokenClaims{
		Subject:           userID,
		Audience:          audience,
		Issuer:            "versionlab",
		IssuedAt:          now.Unix(),
		ExpiresAt:         expiresAt.Unix(),
		JTI:               jti,
		Scope:             scope,
		Environment:       "",
		Name:              username,
		Username:          username,
		PreferredUsername: username,
	}

	payload, err := json.Marshal(claims)
	if err != nil {
		return "", fmt.Errorf("marshal Lore JWT claims: %w", err)
	}
	signingInput := base64.RawURLEncoding.EncodeToString([]byte(loreJWTHeader)) +
		"." + base64.RawURLEncoding.EncodeToString(payload)
	signature := signLoreJWT(secret, signingInput)
	return signingInput + "." + base64.RawURLEncoding.EncodeToString(signature), nil
}

// VerifyManagedToken validates a managed Lore JWT signature and required
// claims. It deliberately does not consult the database; use LoreTokenVerifier
// for the revocation-aware check the Lore transport should rely on.
func VerifyManagedToken(secret, token string, now time.Time) (TokenClaims, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return TokenClaims{}, errors.New("invalid JWT structure")
	}

	provided, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return TokenClaims{}, errors.New("invalid JWT signature")
	}
	expected := signLoreJWT(secret, parts[0]+"."+parts[1])
	if !hmac.Equal(provided, expected) {
		return TokenClaims{}, errors.New("invalid JWT signature")
	}

	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return TokenClaims{}, errors.New("invalid base64url")
	}
	var claims struct {
		Subject   *string `json:"sub"`
		JTI       *string `json:"jti"`
		Scope     *string `json:"scope"`
		ExpiresAt *int64  `json:"exp"`
	}
	if err := json.Unmarshal(payload, &claims); err != nil {
		return TokenClaims{}, errors.New("invalid JSON")
	}
	if claims.Subject == nil {
		return TokenClaims{}, errors.New("missing sub")
	}
	if claims.JTI == nil {
		return TokenClaims{}, errors.New("missing jti")
	}
	if claims.Scope == nil {
		return TokenClaims{}, errors.New("missing scope")
	}
	if claims.ExpiresAt == nil {
		return TokenClaims{}, errors.New("missing exp")
	}
	if *claims.ExpiresAt < now.Unix() {
		return TokenClaims{}, errors.New("token expired")
	}

	return TokenClaims{
		Subject:   *claims.Subject,
		JTI:       *claims.JTI,
		Scope:     *claims.Scope,
		ExpiresAt: *claims.ExpiresAt,
	}, nil
}

func signLoreJWT(secret, signingInput string) []byte {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(signingInput))
	return mac.Sum(nil)
}
