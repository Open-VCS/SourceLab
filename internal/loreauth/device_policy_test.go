package loreauth

import (
	"errors"
	"net/http"
	"net/url"
	"testing"
)

func TestDeviceApprovalPolicyGatesBothProtocolsAndKeepsIssuedTokens(t *testing.T) {
	h := newDeviceHarness(t)
	open := true
	h.service.deviceApprovalAllowed = func() bool { return open }
	const client = "versionlab"
	const state = "fixture-device-client-state"
	approved := h.authorize(t, client, ScopeRead)
	pending := h.authorize(t, client, ScopeRead)
	prior := h.authorize(t, client, ScopeRead)
	for _, code := range []string{approved.UserCode, prior.UserCode} {
		if err := h.service.ApproveDevice(t.Context(), "alice", code); err != nil {
			t.Fatal(err)
		}
	}
	old, token, _ := h.token(t, client, prior.DeviceCode)
	if old.Code != 200 || token.AccessToken == "" {
		t.Fatal("fixture failed to establish a pre-existing credential")
	}
	startReq := encodeStringField(1, state)
	start, payload := callGRPC(t, h.service, authServicePath+"StartAuthSession", "", startReq)
	if grpcStatus(t, start) != grpcOK {
		t.Fatal("fixture failed to start a gRPC device flow")
	}
	fields, err := decodeProto(payload)
	if err != nil {
		t.Fatal(err)
	}
	verification, err := url.Parse(protoString(fields, 2))
	if err != nil {
		t.Fatal(err)
	}
	if err := h.service.ApproveDevice(t.Context(), "alice", verification.Query().Get("user_code")); err != nil {
		t.Fatal(err)
	}
	grpcCode := protoString(fields, 1)
	open = false
	beforeCodes, beforeTokens := len(h.store.byHash), len(h.store.tokens)
	oidc := h.post(t, h.service.ServeDeviceAuthorization, url.Values{"client_id": {client}, "scope": {ScopeRead}})
	if oidc.Code != http.StatusForbidden {
		t.Fatalf("disabled OAuth start status = %d", oidc.Code)
	}
	blocked, payload := callGRPC(t, h.service, authServicePath+"StartAuthSession", "", startReq)
	if grpcStatus(t, blocked) != grpcPermissionDenied || len(payload) != 0 {
		t.Fatal("disabled gRPC start issued a device code")
	}
	if err := h.service.ApproveDevice(t.Context(), "alice", pending.UserCode); !errors.Is(err, ErrDeviceApprovalDisabled) {
		t.Fatalf("disabled browser approval: %v", err)
	}
	if err := h.service.DenyDevice(t.Context(), pending.UserCode); err != nil {
		t.Fatalf("device denial unavailable under policy: %v", err)
	}
	rec, leakedToken, reason := h.token(t, client, approved.DeviceCode)
	if rec.Code != 400 || reason.Error != "access_denied" || leakedToken.AccessToken != "" {
		t.Fatal("disabled RFC device redemption emitted a token")
	}
	blocked, payload = callGRPC(t, h.service, authServicePath+"GetAuthSession", "", appendProtoString(encodeStringField(1, grpcCode), 2, state))
	if grpcStatus(t, blocked) != grpcPermissionDenied || len(payload) != 0 {
		t.Fatal("disabled gRPC redemption emitted a token")
	}
	if len(h.store.byHash) != beforeCodes || len(h.store.tokens) != beforeTokens {
		t.Fatal("a disabled operation persisted a new code or token")
	}
	record, found, err := h.store.FindDeviceCodeByHash(t.Context(), hashDeviceCode(approved.DeviceCode))
	if err != nil || !found || record.Status != DeviceStatusApproved {
		t.Fatalf("blocked poll consumed the OAuth approval: %+v %v", record, err)
	}
	if _, err := h.service.tokens.Authenticate(t.Context(), token.AccessToken); err != nil {
		t.Fatalf("policy invalidated earlier device credential: %v", err)
	}
	open = true
	current, _, _ := h.token(t, client, approved.DeviceCode)
	if current.Code != 200 {
		t.Fatal("re-enabling did not restore the flow")
	}
	if used, _, _ := h.token(t, client, approved.DeviceCode); used.Code == 200 {
		t.Fatal("same device authorization was redeemed twice")
	}
}
