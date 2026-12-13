package loreauth

import (
	"context"
	"crypto/rsa"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// DefaultIssuer and DefaultAudience identify SourceLab-issued tokens. A daemon
// that advertises a different issuer/audience to loreserver must pass the same
// values here; they are the tokens' `iss` and `aud`.
const (
	DefaultIssuer   = "sourcelab"
	DefaultAudience = "lore"
)

// UserInfo is a SourceLab directory entry exposed through UrcAuthApi.
type UserInfo struct {
	UserID      string
	DisplayName string
}

// UserDirectory resolves Lore user IDs and display names. Implementations must
// return only users SourceLab knows; an unknown user is an omitted entry, never
// a fabricated one.
type UserDirectory interface {
	UserInfo(ctx context.Context, resourceID string, userIDs []string) ([]UserInfo, error)
	UserIDByDisplayName(ctx context.Context, resourceID, displayName string) (UserInfo, bool, error)
}

// ResourceGrant is one repository resource and the Lore actions the user holds
// on it.
type ResourceGrant struct {
	ResourceID  string
	Permissions []string
}

// RepositoryAccess is the injected SourceLab authorization callback. Lore
// never reads SourceLab tables or repoapi internals directly.
//
// Permissions returns the Lore action names (read, write, owner, admin,
// migrate, push-protected, set-protected, obliterate, presign) the user holds
// on resourceID. An empty result denies. An error is a failed lookup, not a
// grant.
//
// ListReadable returns only resources the user may read, starting after
// pageToken, with pageSize as a hint. The returned token continues the listing;
// an empty token ends it.
type RepositoryAccess interface {
	Permissions(ctx context.Context, userID, resourceID string) ([]string, error)
	ListReadable(ctx context.Context, userID, resourceFilter, pageToken string, pageSize int) ([]ResourceGrant, string, error)
}

// Options configures a Service. SigningKey may be nil for an ephemeral key;
// production deployments should load a persistent key so tokens survive a
// restart. Tokens is the revocation store; when nil every token is denied.
type Options struct {
	Issuer     string
	Audience   []string
	KeyID      string
	SigningKey *rsa.PrivateKey
	// SigningKeyPEM loads a persistent PKCS#1 or PKCS#8 RSA key when SigningKey
	// is nil. Deployments should use this or SigningKey so issued tokens survive
	// a restart.
	SigningKeyPEM []byte
	LegacySecret  string
	Tokens        TokenStore
	Users         UserDirectory
	Repositories  RepositoryAccess
	// CanCreateRepository applies the instance-wide restriction to stock Lore repository creation.
	// It cannot grant any native right that the token or resource type lacks.
	CanCreateRepository func(context.Context, string) (bool, error)
	// ReadOnly limits native repository access to already-authorized reads.
	// It is set at startup; restart the native server to discard old sessions.
	ReadOnly bool
	// Devices persists RFC 8628 device authorizations. It is required for the
	// device login endpoints; the gRPC and JWKS surfaces work without it.
	Devices DeviceStore
	// DeviceApprovalAllowed applies only to the shared new native device flow.
	// An absent policy keeps device authorization behavior unchanged.
	DeviceApprovalAllowed func() bool
	// DeviceCredentialLifetime is read when an approved device request is redeemed.
	// A nil policy retains the protocol-independent default.
	DeviceCredentialLifetime func() time.Duration
	// OIDCClientID is the public client identifier Lore advertises and native
	// clients send to the device and token endpoints. Empty disables them.
	OIDCClientID string
	Now          func() time.Time
	// PublicURL is SourceLab's externally visible origin. Its host becomes a
	// `root_domains` claim when RootDomains is empty, so official Lore clients
	// accept the token for the deployment domain.
	PublicURL string
	// LorePublicURL is the externally reachable native Lore endpoint. Its host is
	// added to `root_domains` so clients may present the token to the advertised
	// repository remote, which can differ from the SourceLab origin.
	LorePublicURL string
	// DiscoveryIssuer fixes the issuer the discovery document reports. It must
	// equal the URL Lore fetches discovery from (the first `jwt_issuer`), and is
	// used instead of the request Host so a forwarded or spoofed Host header
	// cannot change the advertised issuer. Empty falls back to PublicURL and
	// then the request.
	DiscoveryIssuer string
	// RootDomains overrides the domains a client may send issued tokens to.
	RootDomains []string
}

// Service implements the UrcAuthApi and RebacApi gRPC surfaces plus the JWKS
// and OIDC discovery documents. It is an http.Handler so the daemon can mount
// it directly on an unencrypted HTTP/2 listener.
type Service struct {
	signer                   *Signer
	tokens                   *TokenAuthenticator
	users                    UserDirectory
	repos                    RepositoryAccess
	canCreateRepository      func(context.Context, string) (bool, error)
	readOnly                 bool
	devices                  DeviceStore
	deviceApprovalAllowed    func() bool
	deviceCredentialLifetime func() time.Duration
	oidcClientID             string
	issuer                   string
	audience                 []string
	now                      func() time.Time
	publicURL                string
	discoveryIssuer          string
}

// New builds the Lore auth service.
func New(opts Options) (*Service, error) {
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.Issuer == "" {
		opts.Issuer = DefaultIssuer
	}
	if len(opts.Audience) == 0 {
		opts.Audience = []string{DefaultAudience}
	}
	if opts.KeyID == "" {
		opts.KeyID = DefaultKeyID
	}

	var signer *Signer
	var err error
	switch {
	case opts.SigningKey != nil:
		signer, err = NewSigner(opts.KeyID, opts.SigningKey)
	case len(opts.SigningKeyPEM) > 0:
		signer, err = LoadSignerPEM(opts.KeyID, opts.SigningKeyPEM)
	default:
		signer, err = GenerateSigner(opts.KeyID)
	}
	if err != nil {
		return nil, err
	}

	authenticator := NewTokenAuthenticator(
		signer,
		opts.LegacySecret,
		opts.Tokens,
		opts.Now,
		opts.Issuer,
		opts.Audience,
		configuredRootDomains(opts),
	)
	return &Service{
		signer:                   signer,
		tokens:                   authenticator,
		users:                    opts.Users,
		repos:                    opts.Repositories,
		canCreateRepository:      opts.CanCreateRepository,
		readOnly:                 opts.ReadOnly,
		devices:                  opts.Devices,
		deviceApprovalAllowed:    opts.DeviceApprovalAllowed,
		deviceCredentialLifetime: opts.DeviceCredentialLifetime,
		oidcClientID:             strings.TrimSpace(opts.OIDCClientID),
		issuer:                   opts.Issuer,
		audience:                 append([]string(nil), opts.Audience...),
		now:                      opts.Now,
		publicURL:                opts.PublicURL,
		discoveryIssuer:          opts.DiscoveryIssuer,
	}, nil
}

// Signer exposes the public half and key identifier for the daemon's startup
// diagnostics. Callers must not mutate it.
func (s *Service) Signer() *Signer { return s.signer }

// IssueForUser mints the asymmetric, resource-free token a native Lore client
// presents after authenticating with a SourceLab-issued credential.
func (s *Service) IssueForUser(userID, username, jti, scopes string, expiresAt time.Time) (string, error) {
	return s.tokens.Issue(Identity{
		UserID:    userID,
		JTI:       jti,
		Scopes:    scopes,
		ExpiresAt: expiresAt,
	}, username)
}

func (s *Service) displayName(ctx context.Context, resourceID, userID string) string {
	if s.users == nil {
		return userID
	}
	infos, err := s.users.UserInfo(ctx, resourceID, []string{userID})
	if err != nil {
		return userID
	}
	for _, info := range infos {
		if info.UserID == userID && info.DisplayName != "" {
			return info.DisplayName
		}
	}
	return userID
}

// loreActions is the exact action vocabulary official Lore v0.15.0 evaluates.
var loreActions = map[string]struct{}{
	"read":           {},
	"write":          {},
	"owner":          {},
	"admin":          {},
	"migrate":        {},
	"push-protected": {},
	"set-protected":  {},
	"obliterate":     {},
	"presign":        {},
}

func (s *Service) permissions(ctx context.Context, userID, resourceID string) ([]string, error) {
	if s.repos == nil || userID == "" {
		return nil, nil
	}
	raw, err := s.repos.Permissions(ctx, userID, resourceID)
	if err != nil {
		return nil, err
	}
	return normalizeActions(raw), nil
}

func normalizeActions(raw []string) []string {
	seen := make(map[string]struct{}, len(raw))
	actions := make([]string, 0, len(raw))
	for _, action := range raw {
		if _, ok := loreActions[action]; !ok {
			continue
		}
		if _, duplicate := seen[action]; duplicate {
			continue
		}
		seen[action] = struct{}{}
		actions = append(actions, action)
	}
	return actions
}

func (s *Service) listReadable(
	ctx context.Context,
	userID, resourceFilter, pageToken string,
	pageSize int,
) ([]ResourceGrant, string, error) {
	if s.repos == nil || userID == "" {
		return nil, "", nil
	}
	if pageSize < 1 {
		pageSize = 100
	}
	if pageSize > 1000 {
		pageSize = 1000
	}
	grants, next, err := s.repos.ListReadable(ctx, userID, resourceFilter, pageToken, pageSize)
	if err != nil {
		return nil, "", err
	}
	out := make([]ResourceGrant, 0, len(grants))
	for _, grant := range grants {
		actions := normalizeActions(grant.Permissions)
		if len(actions) == 0 {
			continue
		}
		out = append(out, ResourceGrant{ResourceID: grant.ResourceID, Permissions: actions})
	}
	return out, next, nil
}

// tokenFromRequest extracts the bearer token official Lore forwards on
// auth-service calls.
func tokenFromRequest(r *http.Request) (string, error) {
	value := strings.TrimSpace(r.Header.Get("Authorization"))
	if value == "" {
		return "", errMissingToken
	}
	parts := strings.SplitN(value, " ", 2)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
		return "", errTokenRejected
	}
	token := strings.TrimSpace(parts[1])
	if token == "" {
		return "", errTokenRejected
	}
	return token, nil
}

var errMissingToken = errors.New("loreauth: missing bearer token")

// deriveRootDomains builds the token-leak guard Lore clients require. An
// explicit value wins; otherwise SourceLab's public host and any domain-shaped
// audience entries contribute. The bare "lore" audience is intentionally not a
// domain and contributes nothing.
func deriveRootDomains(explicit []string, publicURL, issuer string, audience []string) []string {
	if len(explicit) != 0 {
		return RootDomains(explicit)
	}
	urls := []string{publicURL, issuer}
	candidates := make([]string, 0, len(audience))
	for _, value := range audience {
		if strings.Contains(value, "://") {
			urls = append(urls, value)
			continue
		}
		if strings.Contains(value, ".") {
			candidates = append(candidates, value)
		}
	}
	return RootDomains(append(RootDomains(nil, urls...), candidates...))
}

// RootDomains returns the de-duplicated `root_domains` set for issued tokens.
// Explicit domains are kept in order after trimming a leading dot; each URL
// contributes its hostname. It is the single place that turns configuration
// URLs into the host list official Lore clients accept.
func RootDomains(explicit []string, urls ...string) []string {
	seen := make(map[string]struct{}, len(explicit)+len(urls))
	domains := make([]string, 0, len(explicit)+len(urls))
	add := func(value string) {
		value = strings.TrimSpace(strings.TrimPrefix(value, "."))
		if value == "" {
			return
		}
		if _, duplicate := seen[value]; duplicate {
			return
		}
		seen[value] = struct{}{}
		domains = append(domains, value)
	}
	for _, domain := range explicit {
		add(domain)
	}
	for _, source := range urls {
		parsed, err := url.Parse(strings.TrimSpace(source))
		if err == nil {
			add(parsed.Hostname())
		}
	}
	return domains
}

// configuredRootDomains combines the explicit override with deployment and
// audience hosts. An explicit override keeps its existing meaning and is not
// widened.
func configuredRootDomains(opts Options) []string {
	if len(opts.RootDomains) != 0 {
		return RootDomains(opts.RootDomains)
	}
	urls := []string{opts.PublicURL, opts.Issuer, opts.LorePublicURL}
	candidates := make([]string, 0, len(opts.Audience))
	for _, value := range opts.Audience {
		if strings.Contains(value, "://") {
			urls = append(urls, value)
			continue
		}
		if strings.Contains(value, ".") {
			candidates = append(candidates, value)
		}
	}
	return RootDomains(append(RootDomains(nil, urls...), candidates...))
}

func resourcePrefixID(resourceID string) (string, error) {
	if !strings.HasPrefix(resourceID, "urc-") {
		return "", fmt.Errorf("loreauth: invalid resource id %q", resourceID)
	}
	id := strings.TrimPrefix(resourceID, "urc-")
	if id == "" || strings.ContainsAny(id, "/\\") {
		return "", fmt.Errorf("loreauth: invalid resource id %q", resourceID)
	}
	return id, nil
}
