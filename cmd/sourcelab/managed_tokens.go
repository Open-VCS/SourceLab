package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/Open-VCS/SourceLab/internal/loreauth"
)

// managedTokenStore accepts short-lived, process-local managed credentials
// minted for the repository HTTP surface. It implements both loreauth's
// TokenStore (so the supervised server can authorize them online) and
// repoapi.TokenProvider (so the official CLI can present them as
// --access-token).
//
// Tokens are resource-free: Lore still asks SourceLab's authorizer for every
// repository action, so the caller's real ACL applies. The store never writes
// a permanent lore_tokens row.
type managedTokenStore struct {
	mu          sync.Mutex
	entries     map[string]managedToken
	persistent  loreauth.TokenStore
	signer      *loreauth.Signer
	issuer      string
	audience    []string
	rootDomains []string
	now         func() time.Time
	lifetime    time.Duration
}

type managedToken struct {
	record loreauth.PersistedToken
}

func newManagedTokenStore(persistent loreauth.TokenStore, issuer string, audience []string, extraURLs ...string) *managedTokenStore {
	return &managedTokenStore{
		entries:     make(map[string]managedToken),
		persistent:  persistent,
		issuer:      issuer,
		audience:    append([]string(nil), audience...),
		rootDomains: tokenRootDomains(issuer, extraURLs...),
		now:         time.Now,
		lifetime:    2 * time.Minute,
	}
}

func (s *managedTokenStore) setSigner(signer *loreauth.Signer) {
	s.mu.Lock()
	s.signer = signer
	s.mu.Unlock()
}

// FindTokenByJTI resolves an ephemeral readiness/repoapi token first, then the
// persisted managed tokens SourceLab users create explicitly.
func (s *managedTokenStore) FindTokenByJTI(ctx context.Context, jti string) (loreauth.PersistedToken, bool, error) {
	s.mu.Lock()
	entry, found := s.entries[jti]
	if found && !s.now().UTC().Before(entry.record.ExpiresAt) {
		delete(s.entries, jti)
		found = false
	}
	s.mu.Unlock()
	if found {
		return entry.record, true, nil
	}
	if s.persistent == nil {
		return loreauth.PersistedToken{}, false, nil
	}
	return s.persistent.FindTokenByJTI(ctx, jti)
}

// LoreAccessToken mints a short-lived resource-free token for userID. It never
// broadens the caller's repository grants: Lore's per-partition authorizer
// still consults SourceLab's SQL ACL for the actual action.
func (s *managedTokenStore) LoreAccessToken(_ context.Context, userID string) (string, error) {
	if strings.TrimSpace(userID) == "" {
		return "", errNoCaller
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.signer == nil {
		return "", errNoSigner
	}
	now := s.now().UTC()
	s.sweep(now)

	jti, err := randomID()
	if err != nil {
		return "", err
	}
	expiresAt := now.Add(s.lifetime)
	scopes := "lore:read lore:write"
	claims := loreauth.Claims{
		Subject:     userID,
		Audience:    append([]string(nil), s.audience...),
		Issuer:      s.issuer,
		IssuedAt:    now.Unix(),
		ExpiresAt:   expiresAt.Unix(),
		JTI:         jti,
		Scope:       scopes,
		RootDomains: append([]string(nil), s.rootDomains...),
	}
	payload, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	token, err := s.signer.SignPayload(payload)
	if err != nil {
		return "", err
	}
	s.entries[jti] = managedToken{record: loreauth.PersistedToken{
		UserID:    userID,
		JTI:       jti,
		Scopes:    scopes,
		ExpiresAt: expiresAt,
	}}
	return token, nil
}

func (s *managedTokenStore) sweep(now time.Time) {
	for jti, entry := range s.entries {
		if !now.Before(entry.record.ExpiresAt) {
			delete(s.entries, jti)
		}
	}
}

func randomID() (string, error) {
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return hex.EncodeToString(raw), nil
}

func tokenRootDomains(issuer string, extraURLs ...string) []string {
	seen := make(map[string]struct{}, 1+len(extraURLs))
	domains := make([]string, 0, 1+len(extraURLs))
	add := func(value string) {
		parsed, err := url.Parse(strings.TrimSpace(value))
		if err != nil || parsed.Hostname() == "" {
			return
		}
		host := parsed.Hostname()
		if _, duplicate := seen[host]; duplicate {
			return
		}
		seen[host] = struct{}{}
		domains = append(domains, host)
	}
	add(issuer)
	for _, extra := range extraURLs {
		add(extra)
	}
	return domains
}

var (
	errNoCaller = &managedTokenError{"managed credential requires an authenticated caller"}
	errNoSigner = &managedTokenError{"managed credential signer is not configured"}
)

type managedTokenError struct{ message string }

func (e *managedTokenError) Error() string { return e.message }
