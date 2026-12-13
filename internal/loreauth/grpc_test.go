package loreauth

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"testing"
	"time"
)

type fakeUsers struct {
	infos map[string]UserInfo
}

func (f fakeUsers) UserInfo(_ context.Context, _ string, ids []string) ([]UserInfo, error) {
	var out []UserInfo
	for _, id := range ids {
		if info, ok := f.infos[id]; ok {
			out = append(out, info)
		}
	}
	return out, nil
}

func (f fakeUsers) UserIDByDisplayName(_ context.Context, _, name string) (UserInfo, bool, error) {
	for _, info := range f.infos {
		if info.DisplayName == name {
			return info, true, nil
		}
	}
	return UserInfo{}, false, nil
}

type fakeRepos struct {
	permissions map[string]map[string][]string
	grants      []ResourceGrant
}

func (f fakeRepos) Permissions(_ context.Context, userID, resourceID string) ([]string, error) {
	return f.permissions[userID][resourceID], nil
}

func (f fakeRepos) ListReadable(_ context.Context, _ string, _ string, _ string, _ int) ([]ResourceGrant, string, error) {
	return f.grants, "", nil
}

type testFixture struct {
	service *Service
	store   *fakeTokenStore
	users   *fakeUsers
	repos   *fakeRepos
	now     time.Time
}

func newFixture(t *testing.T) *testFixture {
	t.Helper()
	return newFixtureWithReadOnly(t, false)
}

func newFixtureWithReadOnly(t *testing.T, readOnly bool) *testFixture {
	t.Helper()
	now := time.Unix(1_800_000_000, 0).UTC()
	store := &fakeTokenStore{records: map[string]PersistedToken{
		"jti-1": persistedToken(now, "alice", "jti-1", ScopeRead),
	}}
	users := &fakeUsers{infos: map[string]UserInfo{
		"alice": {UserID: "alice", DisplayName: "Alice"},
		"bob":   {UserID: "bob", DisplayName: "Bob"},
	}}
	repos := &fakeRepos{permissions: map[string]map[string][]string{
		"alice": {"urc-abc": {"read", "write"}},
	}}
	key, err := rsa.GenerateKey(rand.Reader, 1024)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	service, err := New(Options{
		SigningKey:   key,
		KeyID:        "test-kid",
		LegacySecret: legacySecret,
		Tokens:       store,
		Users:        users,
		Repositories: repos,
		ReadOnly:     readOnly,
		Now:          func() time.Time { return now },
		PublicURL:    "https://sourcelab.example",
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return &testFixture{service: service, store: store, users: users, repos: repos, now: now}
}

func (f *testFixture) token(t *testing.T, expiresAt time.Time) string {
	t.Helper()
	return f.tokenWithScopes(t, ScopeRead, expiresAt)
}

// tokenWithScopes signs a token whose scope claim is claimScopes. Online
// authentication still takes the effective scope from the persisted row, so
// tests can prove which source is authoritative.
func (f *testFixture) tokenWithScopes(t *testing.T, claimScopes string, expiresAt time.Time) string {
	t.Helper()
	identity := Identity{UserID: "alice", JTI: "jti-1", Scopes: claimScopes, ExpiresAt: expiresAt}
	token, err := f.service.tokens.Issue(identity, "Alice")
	if err != nil {
		t.Fatalf("Issue: %v", err)
	}
	return token
}

func grpcFrame(message []byte) []byte {
	frame := make([]byte, 5+len(message))
	binary.BigEndian.PutUint32(frame[1:5], uint32(len(message)))
	copy(frame[5:], message)
	return frame
}

func callGRPC(t *testing.T, service *Service, path, token string, message []byte) (*httptest.ResponseRecorder, []byte) {
	t.Helper()
	request := httptest.NewRequest("POST", path, bytes.NewReader(grpcFrame(message)))
	request.Header.Set("Content-Type", "application/grpc")
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	recorder := httptest.NewRecorder()
	service.ServeHTTP(recorder, request)

	if grpcStatus(t, recorder) != grpcOK {
		return recorder, nil
	}
	body := recorder.Body.Bytes()
	if len(body) < 5 {
		t.Fatalf("short gRPC response: %d bytes", len(body))
	}
	length := int(binary.BigEndian.Uint32(body[1:5]))
	if length != len(body)-5 {
		t.Fatalf("invalid gRPC response frame length %d", length)
	}
	return recorder, body[5:]
}

func grpcStatus(t *testing.T, recorder *httptest.ResponseRecorder) int {
	t.Helper()
	response := recorder.Result()
	defer response.Body.Close()
	value := response.Trailer.Get("Grpc-Status")
	if value == "" {
		value = response.Header.Get("Grpc-Status")
	}
	status, err := strconv.Atoi(value)
	if err != nil {
		t.Fatalf("invalid Grpc-Status %q", value)
	}
	return status
}

func TestHealthCheckGRPC(t *testing.T) {
	fixture := newFixture(t)
	recorder, payload := callGRPC(t, fixture.service, authServicePath+"HealthCheck", "", nil)
	fields, err := decodeProto(payload)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got := protoString(fields, 1); got != "SERVING" {
		t.Fatalf("health status = %q", got)
	}
	if status := grpcStatus(t, recorder); status != grpcOK {
		t.Fatalf("grpc status = %d", status)
	}
}

func TestExchangeExternalTokenSwapsLegacyToken(t *testing.T) {
	fixture := newFixture(t)
	legacy := signLegacy(t, legacyClaims(fixture.now, "alice", "jti-1", ScopeRead))
	request := appendProtoString(nil, 1, legacy)

	_, payload := callGRPC(t, fixture.service, authServicePath+"ExchangeExternalTokenForUserToken", "", request)
	fields, err := decodeProto(payload)
	if err != nil {
		t.Fatalf("decode response: %v", err)
	}
	tokenFields, present, err := protoMessage(fields, 1)
	if err != nil || !present {
		t.Fatalf("user_token missing: %v", err)
	}
	issued := protoString(tokenFields, 1)
	if issued == legacy {
		t.Fatal("exchange returned the legacy token unchanged")
	}
	if protoString(tokenFields, 3) != "alice" || protoString(tokenFields, 4) != "Alice" {
		t.Fatalf("unexpected user token metadata: %+v", tokenFields)
	}

	identity, err := fixture.service.tokens.Authenticate(context.Background(), issued)
	if err != nil {
		t.Fatalf("Authenticate swapped token: %v", err)
	}
	if identity.UserID != "alice" || identity.JTI != "jti-1" || identity.Legacy {
		t.Fatalf("unexpected swapped identity: %+v", identity)
	}
	payload, err = fixture.service.signer.VerifyToken(issued)
	if err != nil {
		t.Fatalf("verify issued token: %v", err)
	}
	var claims struct {
		RootDomains []string `json:"root_domains"`
	}
	if err := json.Unmarshal(payload, &claims); err != nil {
		t.Fatalf("unmarshal issued claims: %v", err)
	}
	if len(claims.RootDomains) != 1 || claims.RootDomains[0] != "sourcelab.example" {
		t.Fatalf("root_domains = %v", claims.RootDomains)
	}
}

func TestCheckUserPermissionFiltersByTokenScope(t *testing.T) {
	for _, tc := range []struct {
		name   string
		scope  string
		grants []string
		want   []string
	}{
		{name: "read scope keeps read", scope: ScopeRead, grants: []string{"read", "write", "owner"}, want: []string{"read"}},
		{name: "write scope keeps all", scope: ScopeReadWrite, grants: []string{"read", "write", "owner"}, want: []string{"read", "write", "owner"}},
		{name: "read scope filters every non-read grant", scope: ScopeRead, grants: []string{"write"}, want: nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture := newFixture(t)
			fixture.repos.permissions["alice"]["urc-abc"] = tc.grants
			fixture.store.records["jti-1"] = persistedToken(fixture.now, "alice", "jti-1", tc.scope)
			token := fixture.tokenWithScopes(t, tc.scope, fixture.now.Add(time.Hour))

			request := appendProtoString(nil, 1, "urc-abc")
			_, payload := callGRPC(t, fixture.service, authServicePath+"CheckUserPermission", token, request)
			fields, err := decodeProto(payload)
			if err != nil {
				t.Fatalf("decode: %v", err)
			}
			if tc.want == nil {
				if len(protoStrings(fields, 1)) != 0 {
					t.Fatal("fully filtered resource must be denied by omission")
				}
				return
			}
			permissionFields, present, err := protoMessage(fields, 1)
			if err != nil || !present {
				t.Fatalf("allowed permission missing: %v", err)
			}
			if got := protoString(permissionFields, 1); got != "urc-abc" {
				t.Fatalf("allowed resource = %q", got)
			}
			if got := protoStrings(permissionFields, 2); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("allowed permissions = %v, want %v", got, tc.want)
			}
		})
	}
}

// TestCheckUserPermissionUsesPersistedScope proves the persisted row, not the
// signed scope claim, decides the effective scope: a token that claims write
// but was persisted as read-only is still filtered to read.
func TestCheckUserPermissionUsesPersistedScope(t *testing.T) {
	fixture := newFixture(t)
	fixture.repos.permissions["alice"]["urc-abc"] = []string{"read", "write"}
	token := fixture.tokenWithScopes(t, ScopeReadWrite, fixture.now.Add(time.Hour))

	request := appendProtoString(nil, 1, "urc-abc")
	_, payload := callGRPC(t, fixture.service, authServicePath+"CheckUserPermission", token, request)
	fields, err := decodeProto(payload)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	permissionFields, present, err := protoMessage(fields, 1)
	if err != nil || !present {
		t.Fatalf("allowed permission missing: %v", err)
	}
	want := []string{"read"}
	if got := protoStrings(permissionFields, 2); !reflect.DeepEqual(got, want) {
		t.Fatalf("persisted read scope permissions = %v, want %v", got, want)
	}
}

func TestCheckUserPermissionRequiresToken(t *testing.T) {
	fixture := newFixture(t)
	request := appendProtoString(nil, 1, "urc-abc")
	recorder, _ := callGRPC(t, fixture.service, authServicePath+"CheckUserPermission", "", request)
	if status := grpcStatus(t, recorder); status != grpcUnauthenticated {
		t.Fatalf("grpc status = %d, want %d", status, grpcUnauthenticated)
	}
}

func TestEffectivePermissionsIntersectsScopeWithGrants(t *testing.T) {
	for _, tc := range []struct {
		name   string
		scopes string
		grants []string
		want   []string
	}{
		{name: "read scope drops write and owner", scopes: ScopeRead, grants: []string{"read", "write", "owner"}, want: []string{"read"}},
		{name: "read scope drops grants without read", scopes: ScopeRead, grants: []string{"write", "owner"}, want: nil},
		{name: "write scope preserves every grant", scopes: ScopeReadWrite, grants: []string{"read", "write", "owner"}, want: []string{"read", "write", "owner"}},
		{name: "write scope preserves a read-only grant", scopes: ScopeReadWrite, grants: []string{"read"}, want: []string{"read"}},
		{name: "write scope with no grants", scopes: ScopeReadWrite, grants: nil, want: nil},
		{name: "unknown scope denies", scopes: "", grants: []string{"read", "write"}, want: nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := (&Service{}).effectivePermissions(Identity{Scopes: tc.scopes}, tc.grants)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("effectivePermissions(%q, %v) = %v, want %v", tc.scopes, tc.grants, got, tc.want)
			}
		})
	}
}

func TestCheckUserPermissionDeniesUnknownResource(t *testing.T) {
	fixture := newFixture(t)
	token := fixture.token(t, fixture.now.Add(time.Hour))
	request := appendProtoString(nil, 1, "urc-unknown")
	_, payload := callGRPC(t, fixture.service, authServicePath+"CheckUserPermission", token, request)
	fields, err := decodeProto(payload)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(protoStrings(fields, 1)) != 0 {
		t.Fatal("unknown resource must be denied by omission")
	}
}

func TestLookupUserPermissionsFiltersByTokenScope(t *testing.T) {
	for _, tc := range []struct {
		name   string
		scope  string
		grants []string
		want   []string
	}{
		{name: "read scope keeps read", scope: ScopeRead, grants: []string{"read", "write", "owner"}, want: []string{"read"}},
		{name: "write scope keeps all", scope: ScopeReadWrite, grants: []string{"read", "write", "owner"}, want: []string{"read", "write", "owner"}},
		{name: "read scope filters every non-read grant", scope: ScopeRead, grants: []string{"write"}, want: nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture := newFixture(t)
			fixture.repos.grants = []ResourceGrant{{ResourceID: "urc-abc", Permissions: tc.grants}}
			fixture.store.records["jti-1"] = persistedToken(fixture.now, "alice", "jti-1", tc.scope)
			token := fixture.tokenWithScopes(t, tc.scope, fixture.now.Add(time.Hour))
			request := appendProtoString(nil, 1, "urc")

			_, payload := callGRPC(t, fixture.service, authServicePath+"LookupUserPermissions", token, request)
			fields, err := decodeProto(payload)
			if err != nil {
				t.Fatalf("decode: %v", err)
			}
			if tc.want == nil {
				if len(protoStrings(fields, 1)) != 0 {
					t.Fatal("fully filtered grant must be omitted")
				}
				return
			}
			grantFields, present, err := protoMessage(fields, 1)
			if err != nil || !present {
				t.Fatalf("grant missing: %v", err)
			}
			if got := protoString(grantFields, 1); got != "urc-abc" {
				t.Fatalf("grant resource = %q", got)
			}
			if got := protoStrings(grantFields, 2); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("listed permissions = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestGetUserInfoChecksRepositoryRead(t *testing.T) {
	fixture := newFixture(t)
	token := fixture.token(t, fixture.now.Add(time.Hour))
	request := appendProtoString(nil, 1, "urc-abc")
	request = appendProtoString(request, 2, "alice")
	request = appendProtoString(request, 2, "bob")

	_, payload := callGRPC(t, fixture.service, authServicePath+"GetUserInfo", token, request)
	fields, err := decodeProto(payload)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(fields) != 2 {
		t.Fatalf("expected two user entries, got %d fields", len(fields))
	}
	first, _, _ := protoMessage(fields[:1], 1)
	if protoString(first, 2) != "Alice" {
		t.Fatalf("first display name = %q", protoString(first, 2))
	}
}

func TestGetUserInfoDeniedWithoutRead(t *testing.T) {
	fixture := newFixture(t)
	fixture.repos.permissions["alice"] = map[string][]string{}
	token := fixture.token(t, fixture.now.Add(time.Hour))
	request := appendProtoString(nil, 1, "urc-abc")
	recorder, _ := callGRPC(t, fixture.service, authServicePath+"GetUserInfo", token, request)
	if status := grpcStatus(t, recorder); status != grpcPermissionDenied {
		t.Fatalf("grpc status = %d, want %d", status, grpcPermissionDenied)
	}
}

func TestRebacCreateAndDelete(t *testing.T) {
	fixture := newFixture(t)
	token := fixture.token(t, fixture.now.Add(time.Hour))
	request := appendProtoString(nil, 1, "urc-abc")
	request = appendProtoString(request, 2, "owner/repo")

	for _, method := range []string{"CreateResource", "DeleteResource"} {
		recorder, _ := callGRPC(t, fixture.service, rebacServicePath+method, token, request)
		if status := grpcStatus(t, recorder); status != grpcPermissionDenied {
			t.Fatalf("read-only %s status = %d, want permission denied", method, status)
		}
	}
	fixture.store.records["jti-1"] = persistedToken(fixture.now, "alice", "jti-1", ScopeReadWrite)
	for _, method := range []string{"CreateResource", "DeleteResource"} {
		recorder, payload := callGRPC(t, fixture.service, rebacServicePath+method, token, request)
		if status := grpcStatus(t, recorder); status != grpcOK {
			t.Fatalf("%s status = %d", method, status)
		}
		if len(payload) != 0 {
			t.Fatalf("%s response should be empty", method)
		}
	}
}

func TestReadOnlyInstanceDeniesNativeMutationsButPreservesExistingReaders(t *testing.T) {
	fixture := newFixtureWithReadOnly(t, true)
	fixture.store.records["jti-1"] = persistedToken(fixture.now, "alice", "jti-1", ScopeReadWrite)
	token := fixture.tokenWithScopes(t, ScopeReadWrite, fixture.now.Add(time.Hour))
	full := []string{"read", "write", "owner", "admin", "migrate", "push-protected", "set-protected", "obliterate", "presign"}
	fixture.repos.permissions["alice"] = map[string][]string{
		"urc-abc":     full,
		"urc-no-read": {"write"},
	}
	fixture.repos.grants = []ResourceGrant{
		{ResourceID: "urc-abc", Permissions: full},
		{ResourceID: "urc-no-read", Permissions: []string{"write"}},
	}
	const resource = "urc-abc"
	check := appendProtoString(nil, 1, resource)
	check = appendProtoString(check, 1, "urc-no-read")
	check = appendProtoString(check, 1, "urc-private")
	for _, request := range []struct {
		method  string
		payload []byte
	}{
		{"CheckUserPermission", check},
		{"LookupUserPermissions", appendProtoString(nil, 1, "urc")},
	} {
		t.Run(request.method, func(t *testing.T) {
			recorder, payload := callGRPC(t, fixture.service, authServicePath+request.method, token, request.payload)
			if got := grpcStatus(t, recorder); got != grpcOK {
				t.Fatalf("gRPC status = %d, want OK", got)
			}
			fields, err := decodeProto(payload)
			if err != nil {
				t.Fatal(err)
			}
			grants := protoStrings(fields, 1)
			if len(grants) != 1 {
				t.Fatalf("grants = %d, want only the pre-authorized reader", len(grants))
			}
			allowed, err := decodeProto([]byte(grants[0]))
			if err != nil {
				t.Fatal(err)
			}
			if id, actions := protoString(allowed, 1), protoStrings(allowed, 2); id != resource || !reflect.DeepEqual(actions, []string{"read"}) {
				t.Fatalf("grant = %q %v; want %q read", id, actions, resource)
			}
		})
	}
	for _, method := range []string{"CreateResource", "DeleteResource"} {
		recorder, _ := callGRPC(t, fixture.service, rebacServicePath+method, token, appendProtoString(nil, 1, resource))
		if got := grpcStatus(t, recorder); got != grpcPermissionDenied {
			t.Fatalf("%s gRPC status = %d, want permission denied", method, got)
		}
	}
	for _, tc := range []struct {
		resource string
		want     int
	}{{resource, grpcOK}, {"urc-private", grpcPermissionDenied}} {
		info := appendProtoString(nil, 1, tc.resource)
		info = appendProtoString(info, 2, "alice")
		recorder, _ := callGRPC(t, fixture.service, authServicePath+"GetUserInfo", token, info)
		if got := grpcStatus(t, recorder); got != tc.want {
			t.Fatalf("GetUserInfo(%q) status = %d, want %d", tc.resource, got, tc.want)
		}
	}
}

func TestJWKSAndDiscovery(t *testing.T) {
	fixture := newFixture(t)

	recorder := httptest.NewRecorder()
	request := httptest.NewRequest("GET", JWKSPath, nil)
	fixture.service.ServeHTTP(recorder, request)
	if recorder.Code != 200 {
		t.Fatalf("JWKS status = %d", recorder.Code)
	}
	var set JWKS
	if err := json.Unmarshal(recorder.Body.Bytes(), &set); err != nil {
		t.Fatalf("decode JWKS: %v", err)
	}
	if len(set.Keys) != 1 || set.Keys[0].KeyType != "RSA" || set.Keys[0].Algorithm != AlgorithmRS256 {
		t.Fatalf("unexpected JWKS: %+v", set)
	}
	if set.Keys[0].KeyID != "test-kid" {
		t.Fatalf("unexpected kid: %q", set.Keys[0].KeyID)
	}

	recorder = httptest.NewRecorder()
	request = httptest.NewRequest("GET", DiscoveryPath, nil)
	fixture.service.ServeHTTP(recorder, request)
	var discovery map[string]any
	if err := json.Unmarshal(recorder.Body.Bytes(), &discovery); err != nil {
		t.Fatalf("decode discovery: %v", err)
	}
	if discovery["jwks_uri"] == "" {
		t.Fatal("discovery document is missing jwks_uri")
	}
}

func TestNewHTTPServerAcceptsUnencryptedHTTP2(t *testing.T) {
	server := NewHTTPServer("127.0.0.1:0", http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	if server.Protocols == nil || !server.Protocols.UnencryptedHTTP2() {
		t.Fatal("auth gRPC listener must accept unencrypted HTTP/2")
	}
}
