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
	now := time.Unix(1_800_000_000, 0).UTC()
	store := &fakeTokenStore{records: map[string]PersistedToken{
		"jti-1": persistedToken(now, "alice", "jti-1", "lore:read"),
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
	identity := Identity{UserID: "alice", JTI: "jti-1", Scopes: "lore:read", ExpiresAt: expiresAt}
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

	status := recorder.Header().Get("Grpc-Status")
	if status != "0" {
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
	value := recorder.Header().Get("Grpc-Status")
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
	legacy := signLegacy(t, legacyClaims(fixture.now, "alice", "jti-1", "lore:read"))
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

func TestCheckUserPermissionAllowedAndDenied(t *testing.T) {
	fixture := newFixture(t)
	token := fixture.token(t, fixture.now.Add(time.Hour))

	request := appendProtoString(nil, 1, "urc-abc")
	request = appendProtoString(request, 1, "urc-unknown")
	_, payload := callGRPC(t, fixture.service, authServicePath+"CheckUserPermission", token, request)
	fields, err := decodeProto(payload)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	permissionFields, present, err := protoMessage(fields, 1)
	if err != nil || !present {
		t.Fatalf("allowed permission missing: %v", err)
	}
	if got := protoString(permissionFields, 1); got != "urc-abc" {
		t.Fatalf("allowed resource = %q", got)
	}
	permissions := protoStrings(permissionFields, 2)
	if len(permissions) != 2 || permissions[0] != "read" || permissions[1] != "write" {
		t.Fatalf("allowed permissions = %v", permissions)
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

func TestLookupUserPermissions(t *testing.T) {
	fixture := newFixture(t)
	fixture.repos.grants = []ResourceGrant{{ResourceID: "urc-abc", Permissions: []string{"read"}}}
	token := fixture.token(t, fixture.now.Add(time.Hour))
	request := appendProtoString(nil, 1, "urc")

	_, payload := callGRPC(t, fixture.service, authServicePath+"LookupUserPermissions", token, request)
	fields, err := decodeProto(payload)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	grantFields, present, err := protoMessage(fields, 1)
	if err != nil || !present {
		t.Fatalf("grant missing: %v", err)
	}
	if protoString(grantFields, 1) != "urc-abc" {
		t.Fatalf("grant resource = %q", protoString(grantFields, 1))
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
		recorder, payload := callGRPC(t, fixture.service, rebacServicePath+method, token, request)
		if status := grpcStatus(t, recorder); status != grpcOK {
			t.Fatalf("%s status = %d", method, status)
		}
		if len(payload) != 0 {
			t.Fatalf("%s response should be empty", method)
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
