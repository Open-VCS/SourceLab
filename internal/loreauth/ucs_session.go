package loreauth

import (
	"context"
	"encoding/base64"
	"errors"
	"github.com/Open-VCS/VersionLab/internal/brandmigration"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	// The UCS response cannot convey a lifetime. Stock Lore 0.14 and 0.15
	// wait up to 150 seconds, polling every five seconds.
	ucsSessionLifetime = 150 * time.Second
	ucsDeviceClient    = "Lore Desktop / CLI"
)

func validUCSClientState(state string) bool {
	// Both stock clients send a UUID. Accept other nonempty bounded opaque
	// states without assuming the format of any future compatible client.
	return len(state) > 0 && len(state) <= 256
}

func ucsSessionVerifier(code, state string) string {
	// Code is canonical fixed-length base64url. Domain-separate this from
	// normal OAuth device codes and bind redemption to the initiating client.
	return hashDeviceCode(brandmigration.DeviceSessionContext + code + ":" + state)
}

func (s *Service) handleStartAuthSession(ctx context.Context, r *http.Request, message []byte) ([]byte, error) {
	if s.devices == nil {
		return nil, rpcErrorf(grpcUnavailable, "device approval is unavailable")
	}
	fields, err := decodeProto(message)
	if err != nil {
		return nil, err
	}
	state := protoString(fields, 1)
	if !validUCSClientState(state) {
		return nil, rpcErrorf(grpcInvalidArgument, "invalid client state")
	}
	// Prefer the browser origin even if the native auth listener or discovery
	// uses a separate hostname. As with discovery, never trust request Host.
	browserOrigin := strings.TrimRight(strings.TrimSpace(s.publicURL), "/")
	if browserOrigin == "" {
		browserOrigin = strings.TrimRight(s.issuerURL(r), "/")
	}
	// The stock UCS method has no scope field. Its explicit web approval
	// shows the read/write access the client requests; repository policy is
	// still enforced exactly as for an approved OAuth device or PAT.
	record, code, err := s.createDeviceCode(ctx, ucsDeviceClient, ScopeReadWrite, ScopeReadWrite, ucsSessionLifetime, func(code string) string {
		return ucsSessionVerifier(code, state)
	})
	if errors.Is(err, ErrDeviceApprovalDisabled) {
		return nil, rpcErrorf(grpcPermissionDenied, "%s", ErrDeviceApprovalDisabled.Error())
	}
	if err != nil {
		return nil, rpcErrorf(grpcInternal, "could not start device approval")
	}
	loginURL := browserOrigin + DeviceVerificationPath + "?user_code=" + url.QueryEscape(record.UserCode)
	return appendProtoString(encodeStringField(1, code), 2, loginURL), nil
}

func (s *Service) handleGetAuthSession(ctx context.Context, message []byte) ([]byte, error) {
	if s.devices == nil {
		return nil, rpcErrorf(grpcUnavailable, "device approval is unavailable")
	}
	fields, err := decodeProto(message)
	if err != nil {
		return nil, err
	}
	code, state := protoString(fields, 1), protoString(fields, 2)
	if len(code) != base64.RawURLEncoding.EncodedLen(32) || !validUCSClientState(state) {
		return nil, rpcErrorf(grpcInvalidArgument, "invalid session credentials")
	}
	if !s.allowsDeviceApproval() {
		return nil, rpcErrorf(grpcPermissionDenied, "%s", ErrDeviceApprovalDisabled.Error())
	}
	hash := ucsSessionVerifier(code, state)
	record, found, err := s.devices.FindDeviceCodeByHash(ctx, hash)
	if err != nil {
		return nil, rpcErrorf(grpcInternal, "could not look up device approval")
	}
	if !found || record.ClientID != ucsDeviceClient {
		return nil, rpcErrorf(grpcNotFound, "device approval was not found")
	}
	now := s.now().UTC()
	if (record.Status == DeviceStatusPending || record.Status == DeviceStatusApproved) && !now.Before(record.ExpiresAt) {
		_ = s.devices.SetDeviceExpired(ctx, hash, now)
		return nil, rpcErrorf(grpcDeadlineExceeded, "device approval expired")
	}
	switch record.Status {
	case DeviceStatusPending:
		// No token is the pending response in the UCS protocol. Returning
		// a status error here would end the stock client's login.
		if record.LastPolledAt == nil || now.Sub(*record.LastPolledAt) >= time.Duration(DeviceDefaultInterval)*time.Second {
			if err := s.devices.NoteDevicePoll(ctx, hash, now, DeviceDefaultInterval); err != nil {
				return nil, rpcErrorf(grpcInternal, "could not record device poll")
			}
		}
		return nil, nil
	case DeviceStatusApproved:
		token, err := s.redeemDeviceCode(ctx, record, now, "Lore Desktop / CLI sign-in")
		if errors.Is(err, ErrDeviceApprovalDisabled) {
			return nil, rpcErrorf(grpcPermissionDenied, "%s", ErrDeviceApprovalDisabled.Error())
		}
		if errors.Is(err, ErrDeviceCodeDecided) || errors.Is(err, ErrDeviceCodeNotFound) {
			return nil, rpcErrorf(grpcFailedPrecondition, "device approval cannot be redeemed")
		}
		if err != nil {
			return nil, rpcErrorf(grpcInternal, "could not complete device approval")
		}
		value := encodeUserToken(token.value, token.expiresAt.Unix(), token.userID, token.username)
		return appendProtoBytes(nil, 1, value), nil
	case DeviceStatusDenied:
		return nil, rpcErrorf(grpcPermissionDenied, "the user denied device approval")
	case DeviceStatusExpired:
		return nil, rpcErrorf(grpcDeadlineExceeded, "device approval expired")
	default:
		return nil, rpcErrorf(grpcFailedPrecondition, "device approval cannot be redeemed")
	}
}
