package loreauth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Open-VCS/SourceLab/internal/httpjson"
	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/timeutil"
	"github.com/google/uuid"
)

// OIDC device authorization endpoints (RFC 8628). The paths are absolute on
// the discovery issuer; the discovery document derives them from that issuer so
// clients always talk to the origin they fetched discovery from.
const (
	DeviceAuthorizationPath = "/api/v1/lore/oidc/device"
	DeviceTokenPath         = "/api/v1/lore/oidc/token"
	DeviceRevocationPath    = "/api/v1/lore/oidc/revoke"

	// DeviceVerificationPath is the browser page where a signed-in user enters
	// a user code. The web lane owns its rendering; this package only needs the
	// stable path to advertise in the device authorization response.
	DeviceVerificationPath = "/device"

	// DeviceGrantType is the RFC 8628 device code grant.
	DeviceGrantType = "urn:ietf:params:oauth:grant-type:device_code"
	// TokenExchangeGrantType is advertised because native Lore clients may
	// exchange an already-issued Lore token in later flows.
	TokenExchangeGrantType = "urn:ietf:params:oauth:grant-type:token-exchange"
)

const (
	// DeviceAuthorizationLifetime is how long a user has to approve a device
	// code. RFC 8628 leaves the value to the authorization server.
	DeviceAuthorizationLifetime = 10 * time.Minute
	// DeviceDefaultInterval is the minimum polling interval in seconds.
	DeviceDefaultInterval = 5
	// DeviceTokenLifetime is the lifetime of a token minted by the device flow.
	DeviceTokenLifetime = time.Duration(instanceconfig.DefaultLoreDeviceCredentialHours) * time.Hour
)

// Device authorization states persisted in lore_device_codes.
const (
	DeviceStatusPending  = "pending"
	DeviceStatusApproved = "approved"
	DeviceStatusDenied   = "denied"
	DeviceStatusConsumed = "consumed"
	DeviceStatusExpired  = "expired"
)

var (
	// ErrDeviceApprovalDisabled reports an instance policy, not a credential error.
	ErrDeviceApprovalDisabled = errors.New("new Lore device sign-ins are disabled by an instance administrator")
	// ErrDeviceCodeNotFound means the user code is unknown.
	ErrDeviceCodeNotFound = errors.New("loreauth: device code not found")
	// ErrDeviceCodeExpired means the authorization window has closed.
	ErrDeviceCodeExpired = errors.New("loreauth: device code expired")
	// ErrDeviceCodeDecided means the code was already approved, denied, or
	// consumed. It is not a retryable state.
	ErrDeviceCodeDecided = errors.New("loreauth: device code already decided")
)

// DeviceAuthorization is one RFC 8628 authorization request. DeviceCode is
// deliberately absent: only its hash is persisted and the raw value is returned
// to the client exactly once.
type DeviceAuthorization struct {
	DeviceCodeHash  string
	UserCode        string
	ClientID        string
	RequestedScope  string
	Scopes          string
	Status          string
	UserID          string
	CreatedAt       time.Time
	ExpiresAt       time.Time
	ApprovedAt      *time.Time
	DeniedAt        *time.Time
	ConsumedAt      *time.Time
	IntervalSeconds int
	LastPolledAt    *time.Time
	JTI             string
}

// DeviceStore persists device authorizations and the Lore token metadata a
// device login produces. Implementations must make consumption and approval
// atomic so two pollers cannot both redeem an approved code.
type DeviceStore interface {
	CreateDeviceCode(ctx context.Context, code DeviceAuthorization) error
	FindDeviceCodeByUserCode(ctx context.Context, userCode string) (DeviceAuthorization, bool, error)
	FindDeviceCodeByHash(ctx context.Context, codeHash string) (DeviceAuthorization, bool, error)
	ApproveDeviceCode(ctx context.Context, userCode, userID string, now time.Time) (bool, error)
	DenyDeviceCode(ctx context.Context, userCode string, now time.Time) (bool, error)
	ConsumeDeviceCode(ctx context.Context, codeHash, jti string, now time.Time) (bool, error)
	NoteDevicePoll(ctx context.Context, codeHash string, now time.Time, intervalSeconds int) error
	SetDeviceExpired(ctx context.Context, codeHash string, now time.Time) error
	RecordLoreToken(ctx context.Context, token PersistedToken, name string) error
	RevokeLoreToken(ctx context.Context, jti string, now time.Time) error
}

type deviceAuthorizationResponse struct {
	DeviceCode              string `json:"device_code"`
	UserCode                string `json:"user_code"`
	VerificationURI         string `json:"verification_uri"`
	VerificationURIComplete string `json:"verification_uri_complete"`
	ExpiresIn               int    `json:"expires_in"`
	Interval                int    `json:"interval"`
}

type deviceTokenResponse struct {
	AccessToken string `json:"access_token"`
	TokenType   string `json:"token_type"`
	ExpiresIn   int    `json:"expires_in"`
	Scope       string `json:"scope,omitempty"`
}

type oauthErrorResponse struct {
	Error            string `json:"error"`
	ErrorDescription string `json:"error_description,omitempty"`
}

// ServeDeviceAuthorization implements the RFC 8628 device authorization
// endpoint. It accepts a public client (client_id, no secret) and returns the
// device code, user code, and verification URLs exactly once.
func (s *Service) ServeDeviceAuthorization(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if s.devices == nil {
		writeOAuthError(w, http.StatusInternalServerError, "server_error", "device authorization is not configured")
		return
	}
	form, ok := readOAuthForm(w, r)
	if !ok {
		return
	}

	clientID := strings.TrimSpace(form.Get("client_id"))
	if !s.validOIDCClient(clientID) {
		writeOAuthError(w, http.StatusUnauthorized, "invalid_client", "unknown client")
		return
	}
	scopes, requested, err := requestedDeviceScopes(form.Get("scope"))
	if err != nil {
		writeOAuthError(w, http.StatusBadRequest, "invalid_scope", "requested scope is not supported")
		return
	}

	created, deviceCode, err := s.createDeviceCode(r.Context(), clientID, requested, scopes, DeviceAuthorizationLifetime, hashDeviceCode)
	if errors.Is(err, ErrDeviceApprovalDisabled) {
		writeOAuthError(w, http.StatusForbidden, "access_denied", ErrDeviceApprovalDisabled.Error())
		return
	}
	if err != nil {
		writeOAuthError(w, http.StatusInternalServerError, "server_error", "could not create device authorization")
		return
	}

	verificationURI := s.browserOrigin(r) + DeviceVerificationPath
	writeOAuthJSON(w, http.StatusOK, deviceAuthorizationResponse{
		DeviceCode:              deviceCode,
		UserCode:                created.UserCode,
		VerificationURI:         verificationURI,
		VerificationURIComplete: verificationURI + "?user_code=" + url.QueryEscape(created.UserCode),
		ExpiresIn:               int(DeviceAuthorizationLifetime.Seconds()),
		Interval:                DeviceDefaultInterval,
	})
}

// browserOrigin keeps user approval on the web application even when native
// auth and OIDC discovery live on another host. Never use the HTTP Host header.
func (s *Service) browserOrigin(r *http.Request) string {
	if origin := strings.TrimRight(strings.TrimSpace(s.publicURL), "/"); origin != "" {
		return origin
	}
	return strings.TrimRight(s.issuerURL(r), "/")
}

// ServeDeviceToken implements the RFC 8628 token endpoint for the device code
// grant. Polling semantics (authorization_pending, slow_down), denial, expiry,
// and single use are enforced against persisted state.
func (s *Service) ServeDeviceToken(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if s.devices == nil {
		writeOAuthError(w, http.StatusInternalServerError, "server_error", "device login is not configured")
		return
	}
	form, ok := readOAuthForm(w, r)
	if !ok {
		return
	}

	grantType := strings.TrimSpace(form.Get("grant_type"))
	if grantType != DeviceGrantType {
		writeOAuthError(w, http.StatusBadRequest, "unsupported_grant_type", "only the device code grant is supported")
		return
	}
	clientID := strings.TrimSpace(form.Get("client_id"))
	if !s.validOIDCClient(clientID) {
		writeOAuthError(w, http.StatusUnauthorized, "invalid_client", "unknown client")
		return
	}
	deviceCode := strings.TrimSpace(form.Get("device_code"))
	if deviceCode == "" {
		writeOAuthError(w, http.StatusBadRequest, "invalid_request", "device_code is required")
		return
	}

	if !s.allowsDeviceApproval() {
		writeOAuthError(w, http.StatusBadRequest, "access_denied", ErrDeviceApprovalDisabled.Error())
		return
	}
	codeHash := hashDeviceCode(deviceCode)
	record, found, err := s.devices.FindDeviceCodeByHash(r.Context(), codeHash)
	if err != nil {
		writeOAuthError(w, http.StatusInternalServerError, "server_error", "could not read device authorization")
		return
	}
	if !found || record.ClientID != clientID {
		writeOAuthError(w, http.StatusBadRequest, "invalid_grant", "the device code is invalid")
		return
	}

	now := s.now().UTC()
	if record.Status == DeviceStatusPending || record.Status == DeviceStatusApproved {
		if !now.Before(record.ExpiresAt) {
			_ = s.devices.SetDeviceExpired(r.Context(), codeHash, now)
			writeOAuthError(w, http.StatusBadRequest, "expired_token", "the device code has expired")
			return
		}
	}

	switch record.Status {
	case DeviceStatusPending:
		interval := record.IntervalSeconds
		if interval <= 0 {
			interval = DeviceDefaultInterval
		}
		if record.LastPolledAt != nil && now.Sub(*record.LastPolledAt) < time.Duration(interval)*time.Second {
			// RFC 8628: slow_down asks the client to add five seconds to its
			// interval. Persisting the widened interval makes a misbehaving
			// client slow down instead of hammering the endpoint.
			_ = s.devices.NoteDevicePoll(r.Context(), codeHash, now, interval+5)
			writeOAuthError(w, http.StatusBadRequest, "slow_down", "polling too quickly")
			return
		}
		if err := s.devices.NoteDevicePoll(r.Context(), codeHash, now, interval); err != nil {
			writeOAuthError(w, http.StatusInternalServerError, "server_error", "could not record device poll")
			return
		}
		writeOAuthError(w, http.StatusBadRequest, "authorization_pending", "the user has not approved this login yet")
		return
	case DeviceStatusDenied:
		writeOAuthError(w, http.StatusBadRequest, "access_denied", "the user denied this login")
		return
	case DeviceStatusExpired:
		writeOAuthError(w, http.StatusBadRequest, "expired_token", "the device code has expired")
		return
	case DeviceStatusConsumed:
		writeOAuthError(w, http.StatusBadRequest, "invalid_grant", "the device code was already used")
		return
	case DeviceStatusApproved:
	default:
		writeOAuthError(w, http.StatusBadRequest, "invalid_grant", "the device code is invalid")
		return
	}

	token, err := s.redeemDeviceCode(r.Context(), record, now, "Device authorization")
	switch {
	case errors.Is(err, ErrDeviceApprovalDisabled):
		writeOAuthError(w, http.StatusBadRequest, "access_denied", ErrDeviceApprovalDisabled.Error())
		return
	case errors.Is(err, ErrDeviceCodeDecided), errors.Is(err, ErrDeviceCodeNotFound):
		writeOAuthError(w, http.StatusBadRequest, "invalid_grant", "this device authorization cannot be redeemed")
		return
	case err != nil:
		writeOAuthError(w, http.StatusInternalServerError, "server_error", "could not complete device authorization")
		return
	}

	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	writeOAuthJSON(w, http.StatusOK, deviceTokenResponse{
		AccessToken: token.value,
		TokenType:   "Bearer",
		ExpiresIn:   int(token.expiresAt.Unix() - now.Unix()),
		Scope:       token.scopes,
	})
}

func (s *Service) allowsDeviceApproval() bool {
	return s.deviceApprovalAllowed == nil || s.deviceApprovalAllowed()
}

// createDeviceCode persists only the verifier derived by the respective
// protocol, never the raw client code. The browser gets a separate user code.
func (s *Service) createDeviceCode(ctx context.Context, clientID, requested, scopes string, lifetime time.Duration, verifier func(string) string) (DeviceAuthorization, string, error) {
	now := s.now().UTC()
	for attempt := 0; attempt < 8; attempt++ {
		raw, err := newDeviceCode()
		if err != nil {
			return DeviceAuthorization{}, "", err
		}
		userCode, err := newUserCode()
		if err != nil {
			return DeviceAuthorization{}, "", err
		}
		record := DeviceAuthorization{
			DeviceCodeHash:  verifier(raw),
			UserCode:        userCode,
			ClientID:        clientID,
			RequestedScope:  requested,
			Scopes:          scopes,
			Status:          DeviceStatusPending,
			CreatedAt:       now,
			ExpiresAt:       now.Add(lifetime),
			IntervalSeconds: DeviceDefaultInterval,
		}
		if !s.allowsDeviceApproval() {
			return DeviceAuthorization{}, "", ErrDeviceApprovalDisabled
		}
		if err := s.devices.CreateDeviceCode(ctx, record); err == nil {
			return record, raw, nil
		}
	}
	return DeviceAuthorization{}, "", errors.New("loreauth: could not store device authorization")
}

type redeemedDeviceToken struct {
	value, scopes, userID, username string
	expiresAt                       time.Time
}

// redeemDeviceCode is shared by OIDC and the stock Lore gRPC login. Only the
// first poller can move the approved record to consumed and receive a token.
func (s *Service) redeemDeviceCode(ctx context.Context, record DeviceAuthorization, now time.Time, name string) (redeemedDeviceToken, error) {
	if record.UserID == "" {
		return redeemedDeviceToken{}, ErrDeviceCodeNotFound
	}
	scopes, err := canonicalScopes(record.Scopes)
	if err != nil {
		return redeemedDeviceToken{}, err
	}
	if !s.allowsDeviceApproval() {
		return redeemedDeviceToken{}, ErrDeviceApprovalDisabled
	}
	jti := uuid.NewString()
	consumed, err := s.devices.ConsumeDeviceCode(ctx, record.DeviceCodeHash, jti, now)
	if err != nil {
		return redeemedDeviceToken{}, err
	}
	if !consumed {
		return redeemedDeviceToken{}, ErrDeviceCodeDecided
	}
	lifetime := DeviceTokenLifetime
	if s.deviceCredentialLifetime != nil {
		lifetime = s.deviceCredentialLifetime()
	}
	expiresAt := now.Add(lifetime).Truncate(time.Second)
	username := s.displayName(ctx, "", record.UserID)
	if !s.allowsDeviceApproval() {
		return redeemedDeviceToken{}, ErrDeviceApprovalDisabled
	}
	token, err := s.IssueForUser(record.UserID, username, jti, scopes, expiresAt)
	if err != nil {
		return redeemedDeviceToken{}, err
	}
	if !s.allowsDeviceApproval() {
		return redeemedDeviceToken{}, ErrDeviceApprovalDisabled
	}
	if err := s.devices.RecordLoreToken(ctx, PersistedToken{
		UserID: record.UserID, JTI: jti, Scopes: scopes, ExpiresAt: expiresAt,
	}, name); err != nil {
		return redeemedDeviceToken{}, err
	}
	return redeemedDeviceToken{token, scopes, record.UserID, username, expiresAt}, nil
}

// ServeDeviceRevocation implements RFC 7009 revocation for tokens minted by the
// device flow. Revoking an unknown or already-revoked token still succeeds so
// the endpoint cannot be used to probe token existence.
func (s *Service) ServeDeviceRevocation(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if s.devices == nil {
		writeOAuthError(w, http.StatusInternalServerError, "server_error", "revocation is not configured")
		return
	}
	form, ok := readOAuthForm(w, r)
	if !ok {
		return
	}
	if clientID := strings.TrimSpace(form.Get("client_id")); clientID != "" && !s.validOIDCClient(clientID) {
		writeOAuthError(w, http.StatusUnauthorized, "invalid_client", "unknown client")
		return
	}

	jti := strings.TrimSpace(form.Get("jti"))
	if jti == "" {
		jti = tokenJTI(strings.TrimSpace(form.Get("token")))
	}
	if jti == "" {
		writeOAuthError(w, http.StatusBadRequest, "invalid_request", "token or jti is required")
		return
	}
	if err := s.devices.RevokeLoreToken(r.Context(), jti, s.now().UTC()); err != nil {
		writeOAuthError(w, http.StatusInternalServerError, "server_error", "could not revoke the token")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	writeOAuthJSON(w, http.StatusOK, map[string]any{})
}

// DeviceAuthorizationByUserCode returns the pending or decided authorization
// for the web approval page. An unknown or malformed code reports found=false
// rather than an error.
func (s *Service) DeviceAuthorizationByUserCode(ctx context.Context, userCode string) (DeviceAuthorization, bool, error) {
	if s.devices == nil {
		return DeviceAuthorization{}, false, errors.New("loreauth: device login is not configured")
	}
	normalized := normalizeUserCode(userCode)
	if normalized == "" {
		return DeviceAuthorization{}, false, nil
	}
	return s.devices.FindDeviceCodeByUserCode(ctx, normalized)
}

// ApproveDevice authorizes userCode for userID. It is the exported entry point
// for the web approval lane; the handler that authenticates the browser user
// lives in the application API, not on the internal auth listener.
func (s *Service) ApproveDevice(ctx context.Context, userID, userCode string) error {
	if !s.allowsDeviceApproval() {
		return ErrDeviceApprovalDisabled
	}
	if strings.TrimSpace(userID) == "" {
		return errors.New("loreauth: device approval requires a user")
	}
	record, err := s.pendingDevice(ctx, userCode)
	if err != nil {
		return err
	}
	if !s.allowsDeviceApproval() {
		return ErrDeviceApprovalDisabled
	}
	approved, err := s.devices.ApproveDeviceCode(ctx, record.UserCode, userID, s.now().UTC())
	if err != nil {
		return fmt.Errorf("loreauth: approve device code: %w", err)
	}
	if !approved {
		return ErrDeviceCodeDecided
	}
	return nil
}

// ApproveDeviceCode is the user-code-first spelling used by approval handlers.
func (s *Service) ApproveDeviceCode(ctx context.Context, userCode, userID string) error {
	return s.ApproveDevice(ctx, userID, userCode)
}

// DenyDevice rejects userCode for the current user. A denied code can never be
// approved afterwards and the polling client receives access_denied.
func (s *Service) DenyDevice(ctx context.Context, userCode string) error {
	record, err := s.pendingDevice(ctx, userCode)
	if err != nil {
		return err
	}
	denied, err := s.devices.DenyDeviceCode(ctx, record.UserCode, s.now().UTC())
	if err != nil {
		return fmt.Errorf("loreauth: deny device code: %w", err)
	}
	if !denied {
		return ErrDeviceCodeDecided
	}
	return nil
}

// DenyDeviceCode is the explicit spelling for approval handlers.
func (s *Service) DenyDeviceCode(ctx context.Context, userCode string) error {
	return s.DenyDevice(ctx, userCode)
}

func (s *Service) pendingDevice(ctx context.Context, userCode string) (DeviceAuthorization, error) {
	if s.devices == nil {
		return DeviceAuthorization{}, errors.New("loreauth: device login is not configured")
	}
	normalized := normalizeUserCode(userCode)
	if normalized == "" {
		return DeviceAuthorization{}, ErrDeviceCodeNotFound
	}
	record, found, err := s.devices.FindDeviceCodeByUserCode(ctx, normalized)
	if err != nil {
		return DeviceAuthorization{}, fmt.Errorf("loreauth: look up device code: %w", err)
	}
	if !found {
		return DeviceAuthorization{}, ErrDeviceCodeNotFound
	}
	now := s.now().UTC()
	if record.Status == DeviceStatusExpired {
		return DeviceAuthorization{}, ErrDeviceCodeExpired
	}
	if record.Status == DeviceStatusPending || record.Status == DeviceStatusApproved {
		if !now.Before(record.ExpiresAt) {
			_ = s.devices.SetDeviceExpired(ctx, record.DeviceCodeHash, now)
			return DeviceAuthorization{}, ErrDeviceCodeExpired
		}
	}
	if record.Status != DeviceStatusPending {
		return DeviceAuthorization{}, ErrDeviceCodeDecided
	}
	return record, nil
}

func (s *Service) validOIDCClient(clientID string) bool {
	if clientID == "" || s.oidcClientID == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(clientID), []byte(s.oidcClientID)) == 1
}

func readOAuthForm(w http.ResponseWriter, r *http.Request) (url.Values, bool) {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if err := r.ParseForm(); err != nil {
		writeOAuthError(w, http.StatusBadRequest, "invalid_request", "malformed form body")
		return nil, false
	}
	return r.PostForm, true
}

func writeOAuthError(w http.ResponseWriter, status int, code, description string) {
	writeOAuthJSON(w, status, oauthErrorResponse{Error: code, ErrorDescription: description})
}

func writeOAuthJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	httpjson.WriteJSON(w, status, value)
}

// requestedDeviceScopes normalizes the requested scope. An absent scope grants
// read-only access; write implies read because Lore has exactly two supported
// scope sets.
func requestedDeviceScopes(raw string) (canonical, requested string, err error) {
	requested = strings.TrimSpace(raw)
	if requested == "" {
		return ScopeRead, "", nil
	}
	read, write := false, false
	for _, scope := range strings.Fields(requested) {
		switch scope {
		case "offline_access":
			// Stock Lore always requests this optional OIDC hint. An
			// approval never grants offline access or a refresh token.
		case "lore:read":
			read = true
		case "lore:write":
			write = true
		default:
			return "", "", errors.New("loreauth: unsupported scope")
		}
	}
	if write {
		return ScopeReadWrite, requested, nil
	}
	if read {
		return ScopeRead, requested, nil
	}
	return ScopeRead, requested, nil
}

func newDeviceCode() (string, error) {
	buffer := make([]byte, 32)
	if _, err := rand.Read(buffer); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buffer), nil
}

func hashDeviceCode(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

const userCodeAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

func newUserCode() (string, error) {
	buffer := make([]byte, 8)
	random := make([]byte, len(buffer))
	if _, err := rand.Read(random); err != nil {
		return "", err
	}
	for index := range buffer {
		buffer[index] = userCodeAlphabet[int(random[index])%len(userCodeAlphabet)]
	}
	return string(buffer[:4]) + "-" + string(buffer[4:]), nil
}

// normalizeUserCode accepts the code with or without the display hyphen and in
// any case, then returns the canonical stored form.
func normalizeUserCode(value string) string {
	var builder strings.Builder
	for _, char := range strings.ToUpper(strings.TrimSpace(value)) {
		if (char >= 'A' && char <= 'Z') || (char >= '0' && char <= '9') {
			builder.WriteRune(char)
		}
	}
	code := builder.String()
	if len(code) != 8 {
		return ""
	}
	return code[:4] + "-" + code[4:]
}

// tokenJTI extracts the jti claim from a JWT without trusting its signature;
// possession of the token is the revocation credential. A bare identifier is
// accepted for clients that store only the JTI.
func tokenJTI(token string) string {
	if token == "" {
		return ""
	}
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		if len(token) <= 64 && !strings.ContainsAny(token, " \t\r\n") {
			return token
		}
		return ""
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return ""
	}
	var claims struct {
		JTI string `json:"jti"`
	}
	if err := json.Unmarshal(payload, &claims); err != nil {
		return ""
	}
	return strings.TrimSpace(claims.JTI)
}

// SQLDeviceStore implements DeviceStore against lore_device_codes and
// lore_tokens. The tables are additive migrations; the queries use the same
// portable `?` placeholders as the rest of the transitional SQL layer.
type SQLDeviceStore struct {
	DB *sql.DB
}

const deviceCodeColumns = `device_code_hash, user_code, client_id, requested_scope, scopes,
	status, user_id, created_at, expires_at, approved_at, denied_at, consumed_at,
	interval_seconds, last_polled_at, jti`

func (s SQLDeviceStore) CreateDeviceCode(ctx context.Context, code DeviceAuthorization) error {
	if s.DB == nil {
		return errors.New("loreauth: device store has no database")
	}
	_, err := s.DB.ExecContext(ctx, `INSERT INTO lore_device_codes
		(id, device_code_hash, user_code, client_id, requested_scope, scopes, status,
		 user_id, created_at, expires_at, approved_at, denied_at, consumed_at,
		 interval_seconds, last_polled_at, jti)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		uuid.NewString(),
		code.DeviceCodeHash,
		code.UserCode,
		code.ClientID,
		code.RequestedScope,
		code.Scopes,
		code.Status,
		nullableDeviceString(code.UserID),
		formatDeviceTime(code.CreatedAt),
		formatDeviceTime(code.ExpiresAt),
		nullableDeviceTime(code.ApprovedAt),
		nullableDeviceTime(code.DeniedAt),
		nullableDeviceTime(code.ConsumedAt),
		code.IntervalSeconds,
		nullableDeviceTime(code.LastPolledAt),
		nullableDeviceString(code.JTI),
	)
	return err
}

func (s SQLDeviceStore) FindDeviceCodeByUserCode(ctx context.Context, userCode string) (DeviceAuthorization, bool, error) {
	return s.findDeviceCode(ctx, `SELECT `+deviceCodeColumns+`
		FROM lore_device_codes WHERE user_code = ? LIMIT 1`, userCode)
}

func (s SQLDeviceStore) FindDeviceCodeByHash(ctx context.Context, codeHash string) (DeviceAuthorization, bool, error) {
	return s.findDeviceCode(ctx, `SELECT `+deviceCodeColumns+`
		FROM lore_device_codes WHERE device_code_hash = ? LIMIT 1`, codeHash)
}

func (s SQLDeviceStore) findDeviceCode(ctx context.Context, query, value string) (DeviceAuthorization, bool, error) {
	if s.DB == nil {
		return DeviceAuthorization{}, false, errors.New("loreauth: device store has no database")
	}
	row := s.DB.QueryRowContext(ctx, query, value)
	record, err := scanDeviceCode(row)
	if errors.Is(err, sql.ErrNoRows) {
		return DeviceAuthorization{}, false, nil
	}
	if err != nil {
		return DeviceAuthorization{}, false, err
	}
	return record, true, nil
}

func (s SQLDeviceStore) ApproveDeviceCode(ctx context.Context, userCode, userID string, now time.Time) (bool, error) {
	return s.updateDeviceCode(ctx, `UPDATE lore_device_codes
		SET status = ?, user_id = ?, approved_at = ?
		WHERE user_code = ? AND status = ?`,
		DeviceStatusApproved, userID, formatDeviceTime(now), userCode, DeviceStatusPending)
}

func (s SQLDeviceStore) DenyDeviceCode(ctx context.Context, userCode string, now time.Time) (bool, error) {
	return s.updateDeviceCode(ctx, `UPDATE lore_device_codes
		SET status = ?, denied_at = ?
		WHERE user_code = ? AND status = ?`,
		DeviceStatusDenied, formatDeviceTime(now), userCode, DeviceStatusPending)
}

func (s SQLDeviceStore) ConsumeDeviceCode(ctx context.Context, codeHash, jti string, now time.Time) (bool, error) {
	return s.updateDeviceCode(ctx, `UPDATE lore_device_codes
		SET status = ?, consumed_at = ?, jti = ?
		WHERE device_code_hash = ? AND status = ?`,
		DeviceStatusConsumed, formatDeviceTime(now), jti, codeHash, DeviceStatusApproved)
}

func (s SQLDeviceStore) NoteDevicePoll(ctx context.Context, codeHash string, now time.Time, intervalSeconds int) error {
	_, err := s.db().ExecContext(ctx, `UPDATE lore_device_codes
		SET last_polled_at = ?, interval_seconds = ?
		WHERE device_code_hash = ? AND status = ?`,
		formatDeviceTime(now), intervalSeconds, codeHash, DeviceStatusPending)
	return err
}

func (s SQLDeviceStore) SetDeviceExpired(ctx context.Context, codeHash string, _ time.Time) error {
	_, err := s.db().ExecContext(ctx, `UPDATE lore_device_codes
		SET status = ? WHERE device_code_hash = ? AND status IN (?, ?)`,
		DeviceStatusExpired, codeHash, DeviceStatusPending, DeviceStatusApproved)
	return err
}

func (s SQLDeviceStore) RecordLoreToken(ctx context.Context, token PersistedToken, name string) error {
	if strings.TrimSpace(name) == "" {
		name = "Device authorization"
	}
	_, err := s.db().ExecContext(ctx, `INSERT INTO lore_tokens
		(id, user_id, name, jti, scopes, created_at, expires_at, revoked_at, last_used_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, NULL, NULL)`,
		uuid.NewString(),
		token.UserID,
		name,
		token.JTI,
		token.Scopes,
		formatDeviceTime(time.Now().UTC()),
		formatDeviceTime(token.ExpiresAt),
	)
	return err
}

func (s SQLDeviceStore) RevokeLoreToken(ctx context.Context, jti string, now time.Time) error {
	_, err := s.db().ExecContext(ctx, `UPDATE lore_tokens
		SET revoked_at = ? WHERE jti = ? AND revoked_at IS NULL`,
		formatDeviceTime(now), jti)
	return err
}

func (s SQLDeviceStore) db() *sql.DB {
	return s.DB
}

func (s SQLDeviceStore) updateDeviceCode(ctx context.Context, query string, args ...any) (bool, error) {
	if s.DB == nil {
		return false, errors.New("loreauth: device store has no database")
	}
	result, err := s.DB.ExecContext(ctx, query, args...)
	if err != nil {
		return false, err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, err
	}
	return affected > 0, nil
}

func scanDeviceCode(scanner interface{ Scan(dest ...any) error }) (DeviceAuthorization, error) {
	var (
		record       DeviceAuthorization
		userID       sql.NullString
		createdAt    string
		expiresAt    string
		approvedAt   sql.NullString
		deniedAt     sql.NullString
		consumedAt   sql.NullString
		lastPolledAt sql.NullString
		jti          sql.NullString
	)
	if err := scanner.Scan(
		&record.DeviceCodeHash,
		&record.UserCode,
		&record.ClientID,
		&record.RequestedScope,
		&record.Scopes,
		&record.Status,
		&userID,
		&createdAt,
		&expiresAt,
		&approvedAt,
		&deniedAt,
		&consumedAt,
		&record.IntervalSeconds,
		&lastPolledAt,
		&jti,
	); err != nil {
		return DeviceAuthorization{}, err
	}
	var err error
	if record.CreatedAt, err = parseTimeString(createdAt); err != nil {
		return DeviceAuthorization{}, err
	}
	if record.ExpiresAt, err = parseTimeString(expiresAt); err != nil {
		return DeviceAuthorization{}, err
	}
	if record.ApprovedAt, err = parseNullableDeviceTime(approvedAt); err != nil {
		return DeviceAuthorization{}, err
	}
	if record.DeniedAt, err = parseNullableDeviceTime(deniedAt); err != nil {
		return DeviceAuthorization{}, err
	}
	if record.ConsumedAt, err = parseNullableDeviceTime(consumedAt); err != nil {
		return DeviceAuthorization{}, err
	}
	if record.LastPolledAt, err = parseNullableDeviceTime(lastPolledAt); err != nil {
		return DeviceAuthorization{}, err
	}
	if userID.Valid {
		record.UserID = userID.String
	}
	if jti.Valid {
		record.JTI = jti.String
	}
	return record, nil
}

func formatDeviceTime(value time.Time) string {
	return timeutil.FormatTimestamp(value)
}

func nullableDeviceString(value string) any {
	if value == "" {
		return nil
	}
	return value
}

func nullableDeviceTime(value *time.Time) any {
	if value == nil {
		return nil
	}
	return formatDeviceTime(*value)
}

func parseNullableDeviceTime(value sql.NullString) (*time.Time, error) {
	if !value.Valid || value.String == "" {
		return nil, nil
	}
	parsed, err := parseTimeString(value.String)
	if err != nil {
		return nil, err
	}
	return &parsed, nil
}
