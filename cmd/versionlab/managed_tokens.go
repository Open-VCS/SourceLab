package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"strings"
	"sync"
	"time"

	"github.com/Open-VCS/VersionLab/internal/loreauth"
)

// managedTokenStore accepts short-lived, process-local managed credentials
// minted for the repository HTTP surface. It implements both loreauth's
// TokenStore (so the supervised server can authorize them online) and
// repoapi.TokenProvider (so the official CLI can present them as
// --access-token).
//
// Tokens are resource-free: Lore still asks VersionLab's authorizer for every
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

// managedTokenStoreOptions are the inputs for a managed credential store. The
// URLs exist separately so the shared root-domain helper can allow both the
// VersionLab origin and the published Lore host.
type managedTokenStoreOptions struct {
	Persistent    loreauth.TokenStore
	Issuer        string
	Audience      []string
	PublicURL     string
	LorePublicURL string
}

func newManagedTokenStore(opts managedTokenStoreOptions) *managedTokenStore {
	return &managedTokenStore{
		entries:     make(map[string]managedToken),
		persistent:  opts.Persistent,
		issuer:      opts.Issuer,
		audience:    append([]string(nil), opts.Audience...),
		rootDomains: loreauth.RootDomains(nil, opts.Issuer, opts.PublicURL, opts.LorePublicURL),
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
// persisted managed tokens VersionLab users create explicitly.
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
// still consults VersionLab's SQL ACL for the actual action.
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

var (
	errNoCaller = &managedTokenError{"managed credential requires an authenticated caller"}
	errNoSigner = &managedTokenError{"managed credential signer is not configured"}
)

type managedTokenError struct{ message string }

func (e *managedTokenError) Error() string { return e.message }

// LoreBranchReadToken is process-local, read-only, and pinned to exactly one
// VersionLab and one native repository. The normal Lore ACL still applies.
func (s *managedTokenStore) LoreBranchReadToken(ctx context.Context, actor, repo, native string) (string, func(), error) {
	return s.ephemeralRepositoryToken(ctx, actor, repo, native, false, false, 20*time.Second)
}

func (s *managedTokenStore) LoreMergeStageToken(ctx context.Context, actor, repo, native string, write bool) (string, func(), error) {
	return s.ephemeralRepositoryToken(ctx, actor, repo, native, write, false, 2*time.Minute)
}

func (s *managedTokenStore) LoreRepositoryInitializationToken(ctx context.Context, actor, reservation, native string) (string, func(), error) {
	// For initialization, the repository binding is the creation lease UUID.
	return s.ephemeralRepositoryToken(ctx, actor, reservation, native, true, true, 90*time.Second)
}

func (s *managedTokenStore) ephemeralRepositoryToken(ctx context.Context, actor, repo, native string, write, initialization bool, ttl time.Duration) (string, func(), error) {
	if err := ctx.Err(); err != nil {
		return "", nil, err
	}
	if strings.TrimSpace(actor) == "" || len(repo) != 36 || len(native) != 32 {
		return "", nil, errNoCaller
	}
	if _, err := hex.DecodeString(native); err != nil {
		return "", nil, errNoCaller
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.signer == nil {
		return "", nil, errNoSigner
	}
	now := s.now().UTC()
	s.sweep(now)
	id, err := randomID()
	if err != nil {
		return "", nil, err
	}
	jti := loreauth.RepositoryTokenJTI(id)
	scope := loreauth.ScopeRead
	if write {
		jti = loreauth.RepositoryMergeTokenJTI(id)
		scope = loreauth.ScopeReadWrite
	}
	if initialization {
		jti = loreauth.RepositoryInitializationTokenJTI(id)
	}
	expires := now.Add(ttl)
	claims := loreauth.Claims{Subject: actor, Audience: append([]string(nil), s.audience...),
		Issuer: s.issuer, IssuedAt: now.Unix(), ExpiresAt: expires.Unix(), JTI: jti,
		Scope: scope, RootDomains: append([]string(nil), s.rootDomains...)}
	raw, err := json.Marshal(claims)
	if err != nil {
		return "", nil, err
	}
	token, err := s.signer.SignPayload(raw)
	if err != nil {
		return "", nil, err
	}
	s.entries[jti] = managedToken{record: loreauth.PersistedToken{UserID: actor, JTI: jti, Scopes: scope,
		ExpiresAt: expires, ResourceID: "urc-" + native, RepositoryID: repo}}
	return token, func() { s.mu.Lock(); delete(s.entries, jti); s.mu.Unlock() }, nil
}
