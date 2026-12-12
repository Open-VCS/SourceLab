package loreauth

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestUCSBrowserSessionLifecycle(t *testing.T) {
	h := newDeviceHarness(t)
	h.service.publicURL = "https://web.example.com"
	const state = "97406395-d84a-4579-89e4-0bf2514973a8"
	start := func() (string, string) {
		t.Helper()
		recorder, payload := callGRPC(t, h.service, authServicePath+"StartAuthSession", "", encodeStringField(1, state))
		if grpcStatus(t, recorder) != grpcOK {
			t.Fatalf("start: %v", recorder.Header())
		}
		decoded, err := decodeProto(payload)
		if err != nil {
			t.Fatal(err)
		}
		code, link := protoString(decoded, 1), protoString(decoded, 2)
		approval, err := url.Parse(link)
		if err != nil || approval.Scheme != "https" || approval.Host != "web.example.com" || approval.Path != DeviceVerificationPath {
			t.Fatalf("web approval did not start on configured web origin")
		}
		if code == "" || strings.Contains(link, code) || strings.Contains(link, state) {
			t.Fatal("client credentials were not separated from the confirmation link")
		}
		userCode := approval.Query().Get("user_code")
		record, found, err := h.service.DeviceAuthorizationByUserCode(t.Context(), userCode)
		if err != nil || !found || record.ClientID != ucsDeviceClient || record.Scopes != ScopeReadWrite || record.DeviceCodeHash == code {
			t.Fatal("unexpected persisted request")
		}
		return code, userCode
	}
	get := func(code, state string, expected int) []byte {
		t.Helper()
		request := appendProtoString(encodeStringField(1, code), 2, state)
		recorder, payload := callGRPC(t, h.service, authServicePath+"GetAuthSession", "", request)
		if status := grpcStatus(t, recorder); status != expected {
			t.Fatalf("poll status = %d, want %d (%s)", status, expected, recorder.Header().Get("Grpc-Message"))
		}
		return payload
	}
	code, userCode := start()
	if value := get(code, state, grpcOK); len(value) != 0 {
		t.Fatal("an unapproved session emitted a token")
	}
	if err := h.service.ApproveDevice(t.Context(), "alice", userCode); err != nil {
		t.Fatal(err)
	}
	// An approved login is redeemable only by its initiating protocol/client.
	get(code, "other-client", grpcNotFound)
	oauth := h.post(t, h.service.ServeDeviceToken, url.Values{
		"grant_type": {DeviceGrantType}, "client_id": {"versionlab"}, "device_code": {code},
	})
	if oauth.Code != http.StatusBadRequest {
		t.Fatalf("unexpected non-UCS redemption response: %d", oauth.Code)
	}
	value := get(code, state, grpcOK)
	fields, err := decodeProto(value)
	if err != nil {
		t.Fatal(err)
	}
	token, found, err := protoMessage(fields, 1)
	if err != nil || !found || protoString(token, 3) != "alice" {
		t.Fatal("UCS did not return a token belonging to the approving account")
	}
	identity, err := h.service.tokens.Authenticate(t.Context(), protoString(token, 1))
	if err != nil || identity.UserID != "alice" || identity.Scopes != ScopeReadWrite || !identity.ExpiresAt.Equal(h.now.Add(DeviceTokenLifetime)) {
		t.Fatalf("new Lore token is not accepted by the normal bearer verifier: %v", err)
	}
	get(code, state, grpcFailedPrecondition)

	deniedCode, deniedUserCode := start()
	if err := h.service.DenyDevice(t.Context(), deniedUserCode); err != nil {
		t.Fatal(err)
	}
	get(deniedCode, state, grpcPermissionDenied)

	expiredCode, expiredUserCode := start()
	if err := h.service.ApproveDevice(t.Context(), "alice", expiredUserCode); err != nil {
		t.Fatal(err)
	}
	h.advance(ucsSessionLifetime)
	get(expiredCode, state, grpcDeadlineExceeded)

	recorder, _ := callGRPC(t, h.service, authServicePath+"StartAuthSession", "", nil)
	if grpcStatus(t, recorder) != grpcInvalidArgument {
		t.Fatal("a missing client state was accepted")
	}
}
