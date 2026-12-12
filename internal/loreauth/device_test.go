package loreauth

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeDeviceStore struct {
	mu       sync.Mutex
	byUser   map[string]DeviceAuthorization
	byHash   map[string]DeviceAuthorization
	tokens   map[string]PersistedToken
	revoked  map[string]bool
	interval map[string]int
}

func newFakeDeviceStore() *fakeDeviceStore {
	return &fakeDeviceStore{
		byUser:   make(map[string]DeviceAuthorization),
		byHash:   make(map[string]DeviceAuthorization),
		tokens:   make(map[string]PersistedToken),
		revoked:  make(map[string]bool),
		interval: make(map[string]int),
	}
}

func cloneDevice(code DeviceAuthorization) DeviceAuthorization {
	for _, pointer := range []**time.Time{&code.ApprovedAt, &code.DeniedAt, &code.ConsumedAt, &code.LastPolledAt} {
		if *pointer != nil {
			value := **pointer
			*pointer = &value
		}
	}
	return code
}

func (s *fakeDeviceStore) CreateDeviceCode(_ context.Context, code DeviceAuthorization) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.byUser[code.UserCode]; exists {
		return errors.New("duplicate user code")
	}
	if _, exists := s.byHash[code.DeviceCodeHash]; exists {
		return errors.New("duplicate device code")
	}
	stored := cloneDevice(code)
	s.byUser[stored.UserCode] = stored
	s.byHash[stored.DeviceCodeHash] = stored
	return nil
}

func (s *fakeDeviceStore) FindDeviceCodeByUserCode(_ context.Context, userCode string) (DeviceAuthorization, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	code, found := s.byUser[userCode]
	return cloneDevice(code), found, nil
}

func (s *fakeDeviceStore) FindDeviceCodeByHash(_ context.Context, codeHash string) (DeviceAuthorization, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	code, found := s.byHash[codeHash]
	return cloneDevice(code), found, nil
}

func (s *fakeDeviceStore) ApproveDeviceCode(_ context.Context, userCode, userID string, now time.Time) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	code, found := s.byUser[userCode]
	if !found || code.Status != DeviceStatusPending {
		return false, nil
	}
	code.Status = DeviceStatusApproved
	code.UserID = userID
	code.ApprovedAt = &now
	s.byUser[userCode] = code
	s.byHash[code.DeviceCodeHash] = code
	return true, nil
}

func (s *fakeDeviceStore) DenyDeviceCode(_ context.Context, userCode string, now time.Time) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	code, found := s.byUser[userCode]
	if !found || code.Status != DeviceStatusPending {
		return false, nil
	}
	code.Status = DeviceStatusDenied
	code.DeniedAt = &now
	s.byUser[userCode] = code
	s.byHash[code.DeviceCodeHash] = code
	return true, nil
}

func (s *fakeDeviceStore) ConsumeDeviceCode(_ context.Context, codeHash, jti string, now time.Time) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	code, found := s.byHash[codeHash]
	if !found || code.Status != DeviceStatusApproved {
		return false, nil
	}
	code.Status = DeviceStatusConsumed
	code.ConsumedAt = &now
	code.JTI = jti
	s.byUser[code.UserCode] = code
	s.byHash[codeHash] = code
	return true, nil
}

func (s *fakeDeviceStore) NoteDevicePoll(_ context.Context, codeHash string, now time.Time, intervalSeconds int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	code, found := s.byHash[codeHash]
	if !found || code.Status != DeviceStatusPending {
		return nil
	}
	code.LastPolledAt = &now
	code.IntervalSeconds = intervalSeconds
	s.interval[codeHash] = intervalSeconds
	s.byUser[code.UserCode] = code
	s.byHash[codeHash] = code
	return nil
}

func (s *fakeDeviceStore) SetDeviceExpired(_ context.Context, codeHash string, _ time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	code, found := s.byHash[codeHash]
	if !found {
		return nil
	}
	if code.Status == DeviceStatusPending || code.Status == DeviceStatusApproved {
		code.Status = DeviceStatusExpired
		s.byUser[code.UserCode] = code
		s.byHash[codeHash] = code
	}
	return nil
}

func (s *fakeDeviceStore) RecordLoreToken(_ context.Context, token PersistedToken, _ string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tokens[token.JTI] = token
	return nil
}

func (s *fakeDeviceStore) RevokeLoreToken(_ context.Context, jti string, _ time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.revoked[jti] = true
	return nil
}

func (s *fakeDeviceStore) findToken(_ context.Context, jti string) (PersistedToken, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	token, found := s.tokens[jti]
	if s.revoked[jti] {
		now := time.Now()
		token.RevokedAt = &now
	}
	return token, found, nil
}

func (s *fakeDeviceStore) FindTokenByJTI(ctx context.Context, jti string) (PersistedToken, bool, error) {
	return s.findToken(ctx, jti)
}

type deviceHarness struct {
	service *Service
	store   *fakeDeviceStore
	now     time.Time
}

func newDeviceHarness(t *testing.T) *deviceHarness {
	t.Helper()
	harness := &deviceHarness{
		store: newFakeDeviceStore(),
		now:   time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC),
	}
	service, err := New(Options{
		DiscoveryIssuer: "https://code.example.com",
		PublicURL:       "https://code.example.com",
		OIDCClientID:    "versionlab",
		Devices:         harness.store,
		Tokens:          harness.store,
		Now:             func() time.Time { return harness.now },
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	harness.service = service
	return harness
}

func (h *deviceHarness) advance(duration time.Duration) {
	h.now = h.now.Add(duration)
}

func (h *deviceHarness) post(t *testing.T, handler http.HandlerFunc, form url.Values) *httptest.ResponseRecorder {
	t.Helper()
	request := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(form.Encode()))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	recorder := httptest.NewRecorder()
	handler(recorder, request)
	return recorder
}

func (h *deviceHarness) authorize(t *testing.T, clientID, scope string) deviceAuthorizationResponse {
	t.Helper()
	recorder := h.post(t, h.service.ServeDeviceAuthorization, url.Values{
		"client_id": {clientID},
		"scope":     {scope},
	})
	if recorder.Code != http.StatusOK {
		t.Fatalf("device authorization status = %d body = %s", recorder.Code, recorder.Body.String())
	}
	var response deviceAuthorizationResponse
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode device authorization: %v", err)
	}
	return response
}

func (h *deviceHarness) token(t *testing.T, clientID, deviceCode string) (*httptest.ResponseRecorder, deviceTokenResponse, oauthErrorResponse) {
	t.Helper()
	recorder := h.post(t, h.service.ServeDeviceToken, url.Values{
		"grant_type":  {DeviceGrantType},
		"client_id":   {clientID},
		"device_code": {deviceCode},
	})
	var success deviceTokenResponse
	var failure oauthErrorResponse
	if recorder.Code == http.StatusOK {
		if err := json.Unmarshal(recorder.Body.Bytes(), &success); err != nil {
			t.Fatalf("decode token response: %v", err)
		}
	} else if err := json.Unmarshal(recorder.Body.Bytes(), &failure); err != nil {
		t.Fatalf("decode error response: %v", err)
	}
	return recorder, success, failure
}

func TestDiscoveryAdvertisesDeviceFlow(t *testing.T) {
	harness := newDeviceHarness(t)
	request := httptest.NewRequest(http.MethodGet, DiscoveryPath, nil)
	recorder := httptest.NewRecorder()
	harness.service.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("discovery status = %d", recorder.Code)
	}

	var document struct {
		Issuer                            string   `json:"issuer"`
		JWKSURI                           string   `json:"jwks_uri"`
		TokenEndpoint                     string   `json:"token_endpoint"`
		DeviceAuthorizationEndpoint       string   `json:"device_authorization_endpoint"`
		RevocationEndpoint                string   `json:"revocation_endpoint"`
		ScopesSupported                   []string `json:"scopes_supported"`
		GrantTypesSupported               []string `json:"grant_types_supported"`
		ResponseTypesSupported            []string `json:"response_types_supported"`
		TokenEndpointAuthMethodsSupported []string `json:"token_endpoint_auth_methods_supported"`
		SubjectTypesSupported             []string `json:"subject_types_supported"`
		SigningAlgorithms                 []string `json:"id_token_signing_alg_values_supported"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &document); err != nil {
		t.Fatalf("decode discovery: %v", err)
	}
	if document.Issuer != "https://code.example.com" {
		t.Fatalf("issuer = %q", document.Issuer)
	}
	if document.JWKSURI != "https://code.example.com"+JWKSPath {
		t.Fatalf("jwks_uri = %q", document.JWKSURI)
	}
	if document.TokenEndpoint != "https://code.example.com"+DeviceTokenPath {
		t.Fatalf("token_endpoint = %q", document.TokenEndpoint)
	}
	if document.DeviceAuthorizationEndpoint != "https://code.example.com"+DeviceAuthorizationPath {
		t.Fatalf("device_authorization_endpoint = %q", document.DeviceAuthorizationEndpoint)
	}
	if document.RevocationEndpoint != "https://code.example.com"+DeviceRevocationPath {
		t.Fatalf("revocation_endpoint = %q", document.RevocationEndpoint)
	}
	if got, want := strings.Join(document.ScopesSupported, " "), "lore:read lore:write"; got != want {
		t.Fatalf("scopes_supported = %q, want %q", got, want)
	}
	if got, want := strings.Join(document.GrantTypesSupported, " "), DeviceGrantType+" "+TokenExchangeGrantType; got != want {
		t.Fatalf("grant_types_supported = %q, want %q", got, want)
	}
	if len(document.TokenEndpointAuthMethodsSupported) != 1 || document.TokenEndpointAuthMethodsSupported[0] != "none" {
		t.Fatalf("token_endpoint_auth_methods_supported = %v", document.TokenEndpointAuthMethodsSupported)
	}
	if len(document.ResponseTypesSupported) != 1 || document.ResponseTypesSupported[0] != "id_token" {
		t.Fatalf("response_types_supported = %v", document.ResponseTypesSupported)
	}
	if len(document.SubjectTypesSupported) != 1 || document.SubjectTypesSupported[0] != "public" {
		t.Fatalf("subject_types_supported = %v", document.SubjectTypesSupported)
	}
	if len(document.SigningAlgorithms) != 1 || document.SigningAlgorithms[0] != AlgorithmRS256 {
		t.Fatalf("signing algorithms = %v", document.SigningAlgorithms)
	}
}

func TestDeviceAuthorizationLifecycleAndRevocation(t *testing.T) {
	harness := newDeviceHarness(t)
	authorization := harness.authorize(t, "versionlab", "lore:read")

	if authorization.DeviceCode == "" || authorization.UserCode == "" {
		t.Fatalf("missing codes: %+v", authorization)
	}
	if authorization.ExpiresIn != 600 || authorization.Interval != 5 {
		t.Fatalf("expires_in=%d interval=%d", authorization.ExpiresIn, authorization.Interval)
	}
	if authorization.VerificationURI != "https://code.example.com"+DeviceVerificationPath {
		t.Fatalf("verification_uri = %q", authorization.VerificationURI)
	}
	if !strings.HasPrefix(authorization.VerificationURIComplete, authorization.VerificationURI+"?user_code=") {
		t.Fatalf("verification_uri_complete = %q", authorization.VerificationURIComplete)
	}

	recorder, _, failure := harness.token(t, "versionlab", authorization.DeviceCode)
	if recorder.Code != http.StatusBadRequest || failure.Error != "authorization_pending" {
		t.Fatalf("first poll = %d %+v", recorder.Code, failure)
	}

	if err := harness.service.ApproveDevice(context.Background(), "alice", strings.ToLower(authorization.UserCode)); err != nil {
		t.Fatalf("ApproveDevice: %v", err)
	}
	harness.advance(5 * time.Second)

	recorder, success, failure := harness.token(t, "versionlab", authorization.DeviceCode)
	if recorder.Code != http.StatusOK {
		t.Fatalf("approved poll = %d %+v", recorder.Code, failure)
	}
	if success.AccessToken == "" || success.TokenType != "Bearer" || success.Scope != ScopeRead {
		t.Fatalf("token response = %+v", success)
	}
	identity, err := harness.service.tokens.Authenticate(context.Background(), success.AccessToken)
	if err != nil {
		t.Fatalf("Authenticate: %v", err)
	}
	if identity.UserID != "alice" || identity.Scopes != ScopeRead {
		t.Fatalf("identity = %+v", identity)
	}

	second, _, secondFailure := harness.token(t, "versionlab", authorization.DeviceCode)
	if second.Code != http.StatusBadRequest || secondFailure.Error != "invalid_grant" {
		t.Fatalf("second poll = %d %+v", second.Code, secondFailure)
	}

	revoke := harness.post(t, harness.service.ServeDeviceRevocation, url.Values{
		"client_id": {"versionlab"},
		"token":     {success.AccessToken},
	})
	if revoke.Code != http.StatusOK {
		t.Fatalf("revoke status = %d body = %s", revoke.Code, revoke.Body.String())
	}
	if _, err := harness.service.tokens.Authenticate(context.Background(), success.AccessToken); err == nil {
		t.Fatal("revoked token must not authenticate")
	}
}

func TestDevicePollSlowDown(t *testing.T) {
	harness := newDeviceHarness(t)
	authorization := harness.authorize(t, "versionlab", "lore:read")

	if recorder, _, failure := harness.token(t, "versionlab", authorization.DeviceCode); recorder.Code != http.StatusBadRequest || failure.Error != "authorization_pending" {
		t.Fatalf("first poll = %d %+v", recorder.Code, failure)
	}
	harness.advance(time.Second)
	recorder, _, failure := harness.token(t, "versionlab", authorization.DeviceCode)
	if recorder.Code != http.StatusBadRequest || failure.Error != "slow_down" {
		t.Fatalf("rapid poll = %d %+v", recorder.Code, failure)
	}
	record, found, err := harness.store.FindDeviceCodeByUserCode(context.Background(), authorization.UserCode)
	if err != nil || !found {
		t.Fatalf("find record: found=%v err=%v", found, err)
	}
	if record.IntervalSeconds != 10 {
		t.Fatalf("widened interval = %d", record.IntervalSeconds)
	}

	harness.advance(9 * time.Second)
	if recorder, _, failure := harness.token(t, "versionlab", authorization.DeviceCode); recorder.Code != http.StatusBadRequest || failure.Error != "slow_down" {
		t.Fatalf("unsatisfied widened interval = %d %+v", recorder.Code, failure)
	}
}

func TestDeviceDenial(t *testing.T) {
	harness := newDeviceHarness(t)
	authorization := harness.authorize(t, "versionlab", "lore:read")

	if err := harness.service.DenyDevice(context.Background(), authorization.UserCode); err != nil {
		t.Fatalf("DenyDevice: %v", err)
	}
	recorder, _, failure := harness.token(t, "versionlab", authorization.DeviceCode)
	if recorder.Code != http.StatusBadRequest || failure.Error != "access_denied" {
		t.Fatalf("denied poll = %d %+v", recorder.Code, failure)
	}
	if err := harness.service.DenyDevice(context.Background(), authorization.UserCode); !errors.Is(err, ErrDeviceCodeDecided) {
		t.Fatalf("second denial = %v", err)
	}
	if err := harness.service.ApproveDevice(context.Background(), "alice", authorization.UserCode); !errors.Is(err, ErrDeviceCodeDecided) {
		t.Fatalf("approve denied code = %v", err)
	}
	if err := harness.service.ApproveDevice(context.Background(), "alice", "AAAA-BBBB"); !errors.Is(err, ErrDeviceCodeNotFound) {
		t.Fatalf("approve unknown code = %v", err)
	}
}

func TestDeviceExpiry(t *testing.T) {
	harness := newDeviceHarness(t)
	authorization := harness.authorize(t, "versionlab", "lore:read")

	harness.advance(DeviceAuthorizationLifetime + time.Second)
	recorder, _, failure := harness.token(t, "versionlab", authorization.DeviceCode)
	if recorder.Code != http.StatusBadRequest || failure.Error != "expired_token" {
		t.Fatalf("expired poll = %d %+v", recorder.Code, failure)
	}
	record, found, err := harness.store.FindDeviceCodeByUserCode(context.Background(), authorization.UserCode)
	if err != nil || !found || record.Status != DeviceStatusExpired {
		t.Fatalf("expired record = %+v found=%v err=%v", record, found, err)
	}
	if err := harness.service.ApproveDevice(context.Background(), "alice", authorization.UserCode); !errors.Is(err, ErrDeviceCodeExpired) {
		t.Fatalf("approve expired code = %v", err)
	}
}

func TestDeviceInvalidClientAndScope(t *testing.T) {
	harness := newDeviceHarness(t)

	recorder := harness.post(t, harness.service.ServeDeviceAuthorization, url.Values{
		"client_id": {"someone-else"},
		"scope":     {"lore:read"},
	})
	if recorder.Code != http.StatusUnauthorized {
		t.Fatalf("invalid client status = %d", recorder.Code)
	}
	var failure oauthErrorResponse
	if err := json.Unmarshal(recorder.Body.Bytes(), &failure); err != nil || failure.Error != "invalid_client" {
		t.Fatalf("invalid client body = %s", recorder.Body.String())
	}

	recorder = harness.post(t, harness.service.ServeDeviceAuthorization, url.Values{
		"client_id": {"versionlab"},
		"scope":     {"lore:admin"},
	})
	if recorder.Code != http.StatusBadRequest || !strings.Contains(recorder.Body.String(), "invalid_scope") {
		t.Fatalf("invalid scope = %d %s", recorder.Code, recorder.Body.String())
	}

	authorization := harness.authorize(t, "versionlab", "lore:write")
	record, found, err := harness.store.FindDeviceCodeByUserCode(context.Background(), authorization.UserCode)
	if err != nil || !found {
		t.Fatalf("find scope record: found=%v err=%v", found, err)
	}
	if record.Scopes != ScopeReadWrite || record.RequestedScope != "lore:write" {
		t.Fatalf("persisted scopes = %+v", record)
	}

	tokenRecorder, _, tokenFailure := harness.token(t, "someone-else", authorization.DeviceCode)
	if tokenRecorder.Code != http.StatusUnauthorized || tokenFailure.Error != "invalid_client" {
		t.Fatalf("token invalid client = %d %+v", tokenRecorder.Code, tokenFailure)
	}

	missing := harness.post(t, harness.service.ServeDeviceToken, url.Values{
		"grant_type": {DeviceGrantType},
		"client_id":  {"versionlab"},
	})
	if missing.Code != http.StatusBadRequest || !strings.Contains(missing.Body.String(), "invalid_request") {
		t.Fatalf("missing device code = %d %s", missing.Code, missing.Body.String())
	}
}

func TestDeviceRevocationByJTI(t *testing.T) {
	harness := newDeviceHarness(t)
	authorization := harness.authorize(t, "versionlab", "lore:read")
	if err := harness.service.ApproveDevice(context.Background(), "alice", authorization.UserCode); err != nil {
		t.Fatalf("ApproveDevice: %v", err)
	}
	recorder, success, failure := harness.token(t, "versionlab", authorization.DeviceCode)
	if recorder.Code != http.StatusOK {
		t.Fatalf("token = %d %+v", recorder.Code, failure)
	}
	record, found, err := harness.store.FindDeviceCodeByHash(context.Background(), hashDeviceCode(authorization.DeviceCode))
	if err != nil || !found || record.JTI == "" {
		t.Fatalf("consumed record = %+v found=%v err=%v", record, found, err)
	}

	revoke := harness.post(t, harness.service.ServeDeviceRevocation, url.Values{
		"client_id": {"versionlab"},
		"jti":       {record.JTI},
	})
	if revoke.Code != http.StatusOK {
		t.Fatalf("revoke by jti = %d %s", revoke.Code, revoke.Body.String())
	}
	if !harness.store.revoked[record.JTI] {
		t.Fatal("JTI was not revoked")
	}
	if _, err := harness.service.tokens.Authenticate(context.Background(), success.AccessToken); err == nil {
		t.Fatal("revoked token must not authenticate")
	}
}

func TestSQLDeviceStoreLifecycle(t *testing.T) {
	db := newSQLTestDB(t)
	if _, err := db.Exec(`DROP TABLE lore_tokens`); err != nil {
		t.Fatalf("drop legacy token table: %v", err)
	}
	if _, err := db.Exec(`CREATE TABLE lore_tokens (
		id text NOT NULL PRIMARY KEY,
		user_id text NOT NULL,
		name text NOT NULL,
		jti text NOT NULL UNIQUE,
		scopes text NOT NULL,
		created_at text NOT NULL,
		expires_at text NOT NULL,
		revoked_at text,
		last_used_at text
	)`); err != nil {
		t.Fatalf("create token table: %v", err)
	}
	if _, err := db.Exec(`CREATE TABLE lore_device_codes (
		id text NOT NULL PRIMARY KEY,
		device_code_hash text NOT NULL UNIQUE,
		user_code text NOT NULL UNIQUE,
		client_id text NOT NULL,
		requested_scope text NOT NULL DEFAULT '',
		scopes text NOT NULL DEFAULT '',
		status text NOT NULL,
		user_id text,
		created_at text NOT NULL,
		expires_at text NOT NULL,
		approved_at text,
		denied_at text,
		consumed_at text,
		interval_seconds integer NOT NULL DEFAULT 5,
		last_polled_at text,
		jti text
	)`); err != nil {
		t.Fatalf("create device table: %v", err)
	}

	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	store := SQLDeviceStore{DB: db}
	code := DeviceAuthorization{
		DeviceCodeHash:  hashDeviceCode("device-secret"),
		UserCode:        "ABCD-EFGH",
		ClientID:        "versionlab",
		RequestedScope:  "lore:read",
		Scopes:          ScopeRead,
		Status:          DeviceStatusPending,
		CreatedAt:       now,
		ExpiresAt:       now.Add(DeviceAuthorizationLifetime),
		IntervalSeconds: DeviceDefaultInterval,
	}
	if err := store.CreateDeviceCode(context.Background(), code); err != nil {
		t.Fatalf("CreateDeviceCode: %v", err)
	}
	found, ok, err := store.FindDeviceCodeByUserCode(context.Background(), "ABCD-EFGH")
	if err != nil || !ok {
		t.Fatalf("FindDeviceCodeByUserCode: ok=%v err=%v", ok, err)
	}
	if found.Scopes != ScopeRead || !found.ExpiresAt.Equal(code.ExpiresAt) {
		t.Fatalf("found = %+v", found)
	}

	if ok, err := store.ApproveDeviceCode(context.Background(), "ABCD-EFGH", "alice", now); err != nil || !ok {
		t.Fatalf("ApproveDeviceCode: ok=%v err=%v", ok, err)
	}
	if ok, err := store.ConsumeDeviceCode(context.Background(), code.DeviceCodeHash, "jti-device", now); err != nil || !ok {
		t.Fatalf("ConsumeDeviceCode: ok=%v err=%v", ok, err)
	}
	if ok, err := store.ConsumeDeviceCode(context.Background(), code.DeviceCodeHash, "jti-second", now); err != nil || ok {
		t.Fatalf("second ConsumeDeviceCode: ok=%v err=%v", ok, err)
	}
	consumed, ok, err := store.FindDeviceCodeByHash(context.Background(), code.DeviceCodeHash)
	if err != nil || !ok || consumed.Status != DeviceStatusConsumed || consumed.JTI != "jti-device" || consumed.UserID != "alice" {
		t.Fatalf("consumed = %+v ok=%v err=%v", consumed, ok, err)
	}

	if err := store.RecordLoreToken(context.Background(), PersistedToken{
		UserID:    "alice",
		JTI:       "jti-device",
		Scopes:    ScopeRead,
		ExpiresAt: now.Add(DeviceTokenLifetime),
	}, "Device authorization"); err != nil {
		t.Fatalf("RecordLoreToken: %v", err)
	}
	if err := store.RevokeLoreToken(context.Background(), "jti-device", now); err != nil {
		t.Fatalf("RevokeLoreToken: %v", err)
	}
	var revoked string
	if err := db.QueryRow(`SELECT revoked_at FROM lore_tokens WHERE jti = ?`, "jti-device").Scan(&revoked); err != nil {
		t.Fatalf("read revoked token: %v", err)
	}
	if revoked == "" {
		t.Fatal("revoked_at was not persisted")
	}
}
