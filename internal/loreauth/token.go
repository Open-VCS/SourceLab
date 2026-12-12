package loreauth

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Open-VCS/VersionLab/internal/authapi"
)

// PersistedToken is the VersionLab metadata row that makes a Lore token
// revocable. A token is never authorised from claims alone: the row binds the
// JWT subject to a VersionLab user and supplies the effective scope and
// persisted expiry.
type PersistedToken struct {
	UserID       string
	JTI          string
	Scopes       string
	ExpiresAt    time.Time
	RevokedAt    *time.Time
	ResourceID   string
	RepositoryID string
}

// TokenStore resolves a token's persisted revocation record by JTI.
type TokenStore interface {
	FindTokenByJTI(ctx context.Context, jti string) (PersistedToken, bool, error)
}

// Identity is an authenticated VersionLab principal as seen by Lore.
type Identity struct {
	// UserID is the persisted VersionLab user, already proven to equal the
	// JWT subject.
	UserID string
	// JTI is the token identifier. Rotation preserves it so revoking the
	// original row also revokes every exchanged token.
	JTI string
	// Scopes is the canonical, persisted Lore scope set: ScopeRead or
	// ScopeReadWrite. Repository grants are intersected with it during online
	// authorization; a scope claim in the JWT itself is never trusted.
	Scopes string
	// ExpiresAt is the earlier of the signed expiry and the persisted expiry.
	ExpiresAt time.Time
	// Legacy reports whether the presented token used the old HS256 format.
	Legacy bool
	// ResourceID is the exact canonical resource for a repository token.
	ResourceID   string
	RepositoryID string
}

// Claims is the only asymmetric token shape VersionLab mints. It deliberately
// has no resources, identity, or namespaced identity field: grants are checked
// online against VersionLab state so revocation and permission changes take
// effect without waiting for a token to expire.
type Claims struct {
	Subject           string   `json:"sub"`
	Audience          []string `json:"aud,omitempty"`
	Issuer            string   `json:"iss,omitempty"`
	IssuedAt          int64    `json:"iat"`
	ExpiresAt         int64    `json:"exp"`
	JTI               string   `json:"jti"`
	Scope             string   `json:"scope"`
	Name              string   `json:"name,omitempty"`
	Username          string   `json:"username,omitempty"`
	PreferredUsername string   `json:"preferred_username,omitempty"`
	// RootDomains is Lore's token-leak guard. It is not an authorization
	// grant; it names the deployment domains the client may send this token to.
	// Without it the official client refuses to present the token to a remote.
	RootDomains []string `json:"root_domains,omitempty"`
}

// rejected is the deliberately opaque error surfaced to Lore for any token
// failure. Callers may log it, but the gRPC layer maps it to UNAUTHENTICATED
// without echoing details.
var errTokenRejected = errors.New("loreauth: token rejected")

// TokenAuthenticator performs the strict verification VersionLab requires for
// native Lore clients:
//
//   - the signature is checked (authapi for legacy HS256, RSA for asymmetric);
//   - the subject is bound to the persisted row's user_id, not trusted alone;
//   - both the signed expiry and the persisted expiry must be in the future;
//   - scopes come from the persisted row, never from the JWT;
//   - resource grants and identity aliases in the token are rejected.
type TokenAuthenticator struct {
	signer       *Signer
	legacySecret string
	store        TokenStore
	now          func() time.Time
	issuer       string
	audience     []string
	rootDomains  []string
}

// NewTokenAuthenticator builds the verifier. store may be nil, in which case
// every token is rejected.
func NewTokenAuthenticator(
	signer *Signer,
	legacySecret string,
	store TokenStore,
	now func() time.Time,
	issuer string,
	audience []string,
	rootDomains []string,
) *TokenAuthenticator {
	if now == nil {
		now = time.Now
	}
	return &TokenAuthenticator{
		signer:       signer,
		legacySecret: legacySecret,
		store:        store,
		now:          now,
		issuer:       issuer,
		audience:     append([]string(nil), audience...),
		rootDomains:  append([]string(nil), rootDomains...),
	}
}

type rawToken struct {
	algorithm string
	keyID     string
	payload   map[string]json.RawMessage
}

func parseRawToken(token string) (rawToken, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return rawToken{}, errTokenRejected
	}
	headerJSON, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return rawToken{}, errTokenRejected
	}
	var header jwtHeader
	if err := json.Unmarshal(headerJSON, &header); err != nil {
		return rawToken{}, errTokenRejected
	}
	payloadJSON, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return rawToken{}, errTokenRejected
	}
	var payload map[string]json.RawMessage
	if err := json.Unmarshal(payloadJSON, &payload); err != nil {
		return rawToken{}, errTokenRejected
	}
	if payload == nil {
		return rawToken{}, errTokenRejected
	}
	return rawToken{algorithm: header.Algorithm, keyID: header.KeyID, payload: payload}, nil
}

// forbiddenClaims returns an error when the payload carries a claim VersionLab
// does not trust. Presence alone is enough: a null or empty value is still an
// unsupported identity or grant channel.
func (t rawToken) forbiddenClaims() error {
	for _, claim := range []string{
		"resources",
		"identity",
		"https://lore.org/claims/identity",
	} {
		if _, present := t.payload[claim]; present {
			return errTokenRejected
		}
	}
	return nil
}

func (t rawToken) stringClaim(name string) (string, error) {
	raw, present := t.payload[name]
	if !present {
		return "", errTokenRejected
	}
	var value string
	if err := json.Unmarshal(raw, &value); err != nil || value == "" {
		return "", errTokenRejected
	}
	return value, nil
}

func (t rawToken) int64Claim(name string) (int64, error) {
	raw, present := t.payload[name]
	if !present {
		return 0, errTokenRejected
	}
	var value int64
	if err := json.Unmarshal(raw, &value); err != nil || value <= 0 {
		return 0, errTokenRejected
	}
	return value, nil
}

func (t rawToken) audienceClaim() ([]string, error) {
	raw, present := t.payload["aud"]
	if !present {
		return nil, nil
	}
	var single string
	if err := json.Unmarshal(raw, &single); err == nil {
		if single == "" {
			return nil, errTokenRejected
		}
		return []string{single}, nil
	}
	var many []string
	if err := json.Unmarshal(raw, &many); err != nil {
		return nil, errTokenRejected
	}
	return many, nil
}

// Authenticate verifies a presented token and binds it to persisted VersionLab
// state.
func (a *TokenAuthenticator) Authenticate(ctx context.Context, token string) (Identity, error) {
	parsed, err := parseRawToken(token)
	if err != nil {
		return Identity{}, errTokenRejected
	}
	if err := parsed.forbiddenClaims(); err != nil {
		return Identity{}, err
	}

	now := a.now().UTC()
	var signedExpiresAt time.Time
	legacy := false

	switch parsed.algorithm {
	case AlgorithmHS256:
		if a.legacySecret == "" {
			return Identity{}, errTokenRejected
		}
		if parsed.keyID == "" {
			return Identity{}, errTokenRejected
		}
		legacy = true
		claims, err := authapi.VerifyManagedToken(a.legacySecret, token, now)
		if err != nil {
			return Identity{}, errTokenRejected
		}
		signedExpiresAt = time.Unix(claims.ExpiresAt, 0).UTC()
	case AlgorithmRS256:
		if a.signer == nil {
			return Identity{}, errTokenRejected
		}
		if _, err := a.signer.VerifyToken(token); err != nil {
			return Identity{}, errTokenRejected
		}
		expiresAt, err := parsed.int64Claim("exp")
		if err != nil {
			return Identity{}, errTokenRejected
		}
		signedExpiresAt = time.Unix(expiresAt, 0).UTC()
		if !signedExpiresAt.After(now) {
			return Identity{}, errTokenRejected
		}
		if a.issuer != "" {
			issuer, err := parsed.stringClaim("iss")
			if err != nil || issuer != a.issuer {
				return Identity{}, errTokenRejected
			}
		}
		if len(a.audience) > 0 {
			audience, err := parsed.audienceClaim()
			if err != nil || !audienceIntersects(audience, a.audience) {
				return Identity{}, errTokenRejected
			}
		}
	default:
		return Identity{}, errTokenRejected
	}

	subject, err := parsed.stringClaim("sub")
	if err != nil {
		return Identity{}, errTokenRejected
	}
	jti, err := parsed.stringClaim("jti")
	if err != nil {
		return Identity{}, errTokenRejected
	}
	signedScope, err := parsed.stringClaim("scope")
	if err != nil {
		return Identity{}, errTokenRejected
	}

	persisted, ok, err := a.lookup(ctx, jti)
	if err != nil {
		return Identity{}, err
	}
	if !ok {
		return Identity{}, errTokenRejected
	}
	if persisted.UserID != subject {
		return Identity{}, errTokenRejected
	}
	if persisted.RevokedAt != nil {
		return Identity{}, errTokenRejected
	}
	if persisted.ExpiresAt.IsZero() || !persisted.ExpiresAt.After(now) {
		return Identity{}, errTokenRejected
	}
	scopes, err := canonicalScopes(persisted.Scopes)
	if err != nil {
		return Identity{}, errTokenRejected
	}

	if IsRepositoryTokenJTI(jti) {
		if _, err := resourcePrefixID(persisted.ResourceID); err != nil || persisted.RepositoryID == "" || legacy || scopes != repositoryScopes(jti) || signedScope != scopes {
			return Identity{}, errTokenRejected
		}
	} else if persisted.ResourceID != "" || persisted.RepositoryID != "" {
		return Identity{}, errTokenRejected
	}

	effectiveExpiry := persisted.ExpiresAt.UTC()
	if signedExpiresAt.Before(effectiveExpiry) {
		effectiveExpiry = signedExpiresAt
	}
	return Identity{
		UserID:       persisted.UserID,
		JTI:          persisted.JTI,
		Scopes:       scopes,
		ExpiresAt:    effectiveExpiry,
		Legacy:       legacy,
		ResourceID:   persisted.ResourceID,
		RepositoryID: persisted.RepositoryID,
	}, nil
}

func (a *TokenAuthenticator) lookup(ctx context.Context, jti string) (PersistedToken, bool, error) {
	if a.store == nil {
		return PersistedToken{}, false, nil
	}
	record, ok, err := a.store.FindTokenByJTI(ctx, jti)
	if err != nil {
		return PersistedToken{}, false, fmt.Errorf("loreauth: look up token: %w", err)
	}
	return record, ok, nil
}

func audienceIntersects(got, want []string) bool {
	for _, present := range got {
		for _, accepted := range want {
			if present == accepted {
				return true
			}
		}
	}
	return false
}

// Canonical persisted Lore scope sets. Authentication accepts exactly one of
// these spellings and rejects every other persisted value.
const (
	ScopeRead      = "lore:read"
	ScopeReadWrite = "lore:read lore:write"
)

func canonicalScopes(value string) (string, error) {
	switch value {
	case ScopeRead:
		return ScopeRead, nil
	case ScopeReadWrite:
		return ScopeReadWrite, nil
	default:
		return "", errors.New("loreauth: invalid persisted scope set")
	}
}

// Issue mints a fresh asymmetric, resource-free JWT for an authenticated
// identity. The JTI and effective expiry are preserved from the verified
// token, so revoking the original lore_tokens row revokes this token too.
func (a *TokenAuthenticator) Issue(identity Identity, username string) (string, error) {
	if a.signer == nil {
		return "", errors.New("loreauth: no signing key configured")
	}
	now := a.now().UTC()
	if !identity.ExpiresAt.After(now) {
		return "", errTokenRejected
	}
	claims := Claims{
		Subject:           identity.UserID,
		Audience:          append([]string(nil), a.audience...),
		Issuer:            a.issuer,
		IssuedAt:          now.Unix(),
		ExpiresAt:         identity.ExpiresAt.Unix(),
		JTI:               identity.JTI,
		Scope:             identity.Scopes,
		Name:              username,
		Username:          username,
		PreferredUsername: username,
		RootDomains:       append([]string(nil), a.rootDomains...),
	}
	payload, err := json.Marshal(claims)
	if err != nil {
		return "", fmt.Errorf("loreauth: marshal token claims: %w", err)
	}
	return a.signer.SignPayload(payload)
}
