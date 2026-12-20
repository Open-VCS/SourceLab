package loreauth

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
)

// gRPC status codes used by the auth callbacks.
const (
	grpcOK                 = 0
	grpcCanceled           = 1
	grpcUnknown            = 2
	grpcInvalidArgument    = 3
	grpcDeadlineExceeded   = 4
	grpcNotFound           = 5
	grpcPermissionDenied   = 7
	grpcResourceExhausted  = 8
	grpcFailedPrecondition = 9
	grpcUnimplemented      = 12
	grpcInternal           = 13
	grpcUnavailable        = 14
	grpcUnauthenticated    = 16
)

const (
	maxGRPCMessage = 4 << 20 // 4 MiB

	authServicePath  = "/epic_urc.UrcAuthApi/"
	rebacServicePath = "/ucs.auth.RebacApi/"
)

type rpcError struct {
	code    int
	message string
}

func (e *rpcError) Error() string { return e.message }

func rpcErrorf(code int, format string, args ...any) error {
	return &rpcError{code: code, message: fmt.Sprintf(format, args...)}
}

// ServeHTTP dispatches gRPC methods and the two HTTP documents official Lore
// fetches. The daemon mounts it on an HTTP/2-capable listener; see NewServer.
func (s *Service) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		switch r.URL.Path {
		case JWKSPath:
			s.ServeJWKS(w, r)
			return
		case DiscoveryPath:
			s.ServeDiscovery(w, r)
			return
		default:
			http.NotFound(w, r)
			return
		}
	}
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	switch r.URL.Path {
	case DeviceAuthorizationPath:
		s.ServeDeviceAuthorization(w, r)
		return
	case DeviceTokenPath:
		s.ServeDeviceToken(w, r)
		return
	case DeviceRevocationPath:
		s.ServeDeviceRevocation(w, r)
		return
	}

	message, err := readGRPCMessage(r)
	if err != nil {
		writeGRPCStatus(w, grpcInvalidArgument, "invalid gRPC request")
		return
	}

	var response []byte
	switch {
	case strings.HasPrefix(r.URL.Path, authServicePath):
		response, err = s.handleUrcAuth(r.Context(), r, strings.TrimPrefix(r.URL.Path, authServicePath), message)
	case strings.HasPrefix(r.URL.Path, rebacServicePath):
		response, err = s.handleRebac(r.Context(), r, strings.TrimPrefix(r.URL.Path, rebacServicePath), message)
	default:
		err = rpcErrorf(grpcUnimplemented, "unknown auth method %q", r.URL.Path)
	}
	if err != nil {
		code, text := grpcErrorStatus(err)
		writeGRPCStatus(w, code, text)
		return
	}
	writeGRPCResponse(w, response)
}

func (s *Service) handleUrcAuth(ctx context.Context, r *http.Request, method string, message []byte) ([]byte, error) {
	switch method {
	case "HealthCheck":
		return encodeStringField(1, "SERVING"), nil
	case "StartAuthSession":
		return s.handleStartAuthSession(ctx, r, message)
	case "GetAuthSession":
		return s.handleGetAuthSession(ctx, message)
	case "RefreshAuthSession", "VerifyUser":
		return nil, rpcErrorf(grpcUnimplemented, "%s requires the SourceLab web login flow", method)
	case "ExchangeExternalTokenForUserToken":
		return s.handleExchangeExternalToken(ctx, message)
	case "ExchangeAPIKeyForUserToken":
		return s.handleExchangeAPIKey(ctx, message)
	case "ExchangeUserTokenForMultiresourceToken":
		return s.handleExchangeMultiresource(ctx, r)
	case "CheckUserPermission":
		return s.handleCheckUserPermission(ctx, r, message)
	case "LookupUserPermissions":
		return s.handleLookupUserPermissions(ctx, r, message)
	case "GetUserInfo":
		return s.handleGetUserInfo(ctx, r, message)
	case "GetUserId":
		return s.handleGetUserId(ctx, r, message)
	case "GetProviderUserId":
		return s.handleGetProviderUserID(ctx, r, message)
	default:
		return nil, rpcErrorf(grpcUnimplemented, "unknown UrcAuthApi method %q", method)
	}
}

func (s *Service) handleRebac(ctx context.Context, r *http.Request, method string, message []byte) ([]byte, error) {
	identity, err := s.authenticateRequest(ctx, r)
	if err != nil {
		return nil, err
	}
	fields, err := decodeProto(message)
	if err != nil {
		return nil, err
	}
	resourceID := protoString(fields, 1)
	nativeID, err := resourcePrefixID(resourceID)
	if err != nil {
		return nil, rpcErrorf(grpcInvalidArgument, "invalid resource id")
	}
	switch method {
	case "CreateResource", "DeleteResource":
		if s.readOnly {
			return nil, rpcErrorf(grpcPermissionDenied, "this instance is read-only")
		}
		if identity.ResourceID != "" || identity.Scopes != ScopeReadWrite {
			return nil, rpcErrorf(grpcPermissionDenied, "repository mutation requires lore:write")
		}
		if method == "DeleteResource" {
			if wikis, ok := s.repos.(interface {
				WikiDeletionBlocked(context.Context, string) (bool, error)
			}); ok {
				blocked, err := wikis.WikiDeletionBlocked(ctx, nativeID)
				if err != nil {
					return nil, rpcErrorf(grpcInternal, "wiki deletion policy unavailable")
				}
				if blocked {
					return nil, rpcErrorf(grpcPermissionDenied, "cannot delete a bound wiki or its parent directly in Lore")
				}
			}
		}
		if method == "CreateResource" && s.canCreateRepository != nil {
			allowed, err := s.canCreateRepository(ctx, identity.UserID)
			if err != nil {
				return nil, rpcErrorf(grpcInternal, "repository creation policy unavailable")
			}
			if !allowed {
				return nil, rpcErrorf(grpcPermissionDenied, "only instance administrators can create repositories on this instance")
			}
		}
		return nil, nil
	default:
		return nil, rpcErrorf(grpcUnimplemented, "unknown RebacApi method %q", method)
	}
}

func (s *Service) handleExchangeExternalToken(ctx context.Context, message []byte) ([]byte, error) {
	fields, err := decodeProto(message)
	if err != nil {
		return nil, err
	}
	external := protoString(fields, 1)
	if external == "" {
		return nil, rpcErrorf(grpcUnauthenticated, "missing external token")
	}
	return s.exchangeToken(ctx, external)
}

func (s *Service) handleExchangeAPIKey(ctx context.Context, message []byte) ([]byte, error) {
	fields, err := decodeProto(message)
	if err != nil {
		return nil, err
	}
	key := protoString(fields, 1)
	if key == "" {
		return nil, rpcErrorf(grpcUnauthenticated, "missing API key")
	}
	return s.exchangeToken(ctx, key)
}

func (s *Service) exchangeToken(ctx context.Context, token string) ([]byte, error) {
	identity, err := s.tokens.Authenticate(ctx, token)
	if err != nil {
		return nil, err
	}
	name := s.displayName(ctx, "", identity.UserID)
	issued, err := s.tokens.Issue(identity, name)
	if err != nil {
		return nil, rpcErrorf(grpcInternal, "could not issue Lore token")
	}
	userToken := encodeUserToken(issued, identity.ExpiresAt.Unix(), identity.UserID, name)
	return appendProtoBytes(nil, 1, userToken), nil
}

func (s *Service) handleExchangeMultiresource(ctx context.Context, r *http.Request) ([]byte, error) {
	identity, err := s.authenticateRequest(ctx, r)
	if err != nil {
		return nil, err
	}
	name := s.displayName(ctx, "", identity.UserID)
	issued, err := s.tokens.Issue(identity, name)
	if err != nil {
		return nil, rpcErrorf(grpcInternal, "could not issue Lore token")
	}
	userToken := encodeUserToken(issued, identity.ExpiresAt.Unix(), identity.UserID, name)
	return appendProtoBytes(nil, 1, userToken), nil
}

func (s *Service) handleCheckUserPermission(ctx context.Context, r *http.Request, message []byte) ([]byte, error) {
	fields, err := decodeProto(message)
	if err != nil {
		return nil, err
	}
	resourceIDs := protoStrings(fields, 1)

	token, err := tokenFromRequest(r)
	if targetFields, present, targetErr := protoMessage(fields, 2); targetErr != nil {
		return nil, targetErr
	} else if present {
		if target := protoString(targetFields, 1); target != "" {
			token = target
		}
	}
	if err != nil && token == "" {
		return nil, rpcErrorf(grpcUnauthenticated, "missing bearer token")
	}
	identity, authErr := s.tokens.Authenticate(ctx, token)
	if authErr != nil {
		return nil, rpcErrorf(grpcUnauthenticated, "invalid bearer token")
	}

	var allowed []byte
	for _, resourceID := range resourceIDs {
		if _, err := resourcePrefixID(resourceID); err != nil {
			continue
		}
		permissions, err := s.identityPermissions(ctx, identity, resourceID)
		if err != nil {
			return nil, rpcErrorf(grpcInternal, "repository authorization failed")
		}
		permissions = s.effectivePermissions(identity, permissions)
		if len(permissions) == 0 {
			continue
		}
		allowed = appendProtoBytes(allowed, 1, encodeResourcePermission(resourceID, permissions))
	}
	return allowed, nil
}

func (s *Service) handleLookupUserPermissions(ctx context.Context, r *http.Request, message []byte) ([]byte, error) {
	identity, err := s.authenticateRequest(ctx, r)
	if err != nil {
		return nil, err
	}
	fields, err := decodeProto(message)
	if err != nil {
		return nil, err
	}
	filter := protoString(fields, 1)
	pageToken := protoString(fields, 4)
	pageSize := 0
	if value, ok := protoInt32(fields, 3); ok {
		pageSize = value
	}
	grants, next, err := s.identityReadable(ctx, identity, filter, pageToken, pageSize)
	if err != nil {
		return nil, rpcErrorf(grpcInternal, "repository listing failed")
	}
	var response []byte
	for _, grant := range grants {
		if permissions := s.effectivePermissions(identity, grant.Permissions); len(permissions) != 0 {
			response = appendProtoBytes(response, 1, encodeResourcePermission(grant.ResourceID, permissions))
		}
	}
	if next != "" {
		response = appendProtoString(response, 2, next)
	}
	return response, nil
}

func (s *Service) handleGetUserInfo(ctx context.Context, r *http.Request, message []byte) ([]byte, error) {
	identity, err := s.authenticateRequest(ctx, r)
	if err != nil {
		return nil, err
	}
	fields, err := decodeProto(message)
	if err != nil {
		return nil, err
	}
	resourceID := protoString(fields, 1)
	if resourceID != "" {
		if _, err := resourcePrefixID(resourceID); err != nil {
			return nil, rpcErrorf(grpcInvalidArgument, "invalid resource id")
		}
		if err := s.requireRead(ctx, identity, resourceID); err != nil {
			return nil, err
		}
	}
	if resourceID == "" && identity.ResourceID != "" {
		return nil, rpcErrorf(grpcPermissionDenied, "repository resource required")
	}
	userIDs := protoStrings(fields, 2)
	if identity.ResourceID != "" {
		// The SourceLab user directory is instance-wide, not repo-scoped.
		// Scoped tokens may resolve their own identity only.
		if !slices.Contains(userIDs, identity.UserID) {
			return nil, nil
		}
		userIDs = []string{identity.UserID}
	}
	if s.users == nil || len(userIDs) == 0 {
		return nil, nil
	}
	infos, err := s.users.UserInfo(ctx, resourceID, userIDs)
	if err != nil {
		return nil, rpcErrorf(grpcInternal, "user lookup failed")
	}
	var response []byte
	for _, info := range infos {
		if info.UserID == "" || (identity.ResourceID != "" && info.UserID != identity.UserID) {
			continue
		}
		response = appendProtoBytes(response, 1, encodeUserInfo(info))
	}
	return response, nil
}

func (s *Service) handleGetUserId(ctx context.Context, r *http.Request, message []byte) ([]byte, error) {
	identity, err := s.authenticateRequest(ctx, r)
	if err != nil {
		return nil, err
	}
	fields, err := decodeProto(message)
	if err != nil {
		return nil, err
	}
	resourceID := protoString(fields, 1)
	if resourceID != "" {
		if _, err := resourcePrefixID(resourceID); err != nil {
			return nil, rpcErrorf(grpcInvalidArgument, "invalid resource id")
		}
		if err := s.requireRead(ctx, identity, resourceID); err != nil {
			return nil, err
		}
	}
	if resourceID == "" && identity.ResourceID != "" {
		return nil, rpcErrorf(grpcPermissionDenied, "repository resource required")
	}
	name := protoString(fields, 2)
	if s.users == nil || name == "" {
		return nil, nil
	}
	info, found, err := s.users.UserIDByDisplayName(ctx, resourceID, name)
	if err != nil {
		return nil, rpcErrorf(grpcInternal, "user lookup failed")
	}
	if !found || (identity.ResourceID != "" && info.UserID != identity.UserID) {
		return nil, nil
	}
	return appendProtoBytes(nil, 1, encodeUserInfo(info)), nil
}

func (s *Service) handleGetProviderUserID(ctx context.Context, r *http.Request, message []byte) ([]byte, error) {
	identity, err := s.authenticateRequest(ctx, r)
	if err != nil {
		return nil, err
	}
	fields, err := decodeProto(message)
	if err != nil {
		return nil, err
	}
	userID := protoString(fields, 1)
	if userID == "" || userID != identity.UserID {
		// A provider identifier is only safe to return for the caller.
		return nil, rpcErrorf(grpcPermissionDenied, "provider user id is not available")
	}
	response := appendProtoString(nil, 1, userID)
	response = appendProtoString(response, 2, userID)
	return response, nil
}

// effectivePermissions intersects the verified repository grant with the
// token's persisted scope and the instance policy. A read-only scope can only
// preserve "read". Unrestricted write scope borrows the grant verbatim;
// callers must not modify it. An empty result denies the resource.
func (s *Service) effectivePermissions(identity Identity, permissions []string) []string {
	if s.readOnly && identity.Scopes == ScopeReadWrite {
		identity.Scopes = ScopeRead
	}
	switch identity.Scopes {
	case ScopeReadWrite:
		return permissions
	case ScopeRead:
		for _, action := range permissions {
			if action == "read" {
				return []string{"read"}
			}
		}
	}
	return nil
}

func (s *Service) requireRead(ctx context.Context, identity Identity, resourceID string) error {
	permissions, err := s.identityPermissions(ctx, identity, resourceID)
	if err != nil {
		return rpcErrorf(grpcInternal, "repository authorization failed")
	}
	for _, permission := range s.effectivePermissions(identity, permissions) {
		if permission == "read" {
			return nil
		}
	}
	return rpcErrorf(grpcPermissionDenied, "not permitted for resource")
}

func (s *Service) authenticateRequest(ctx context.Context, r *http.Request) (Identity, error) {
	token, err := tokenFromRequest(r)
	if err != nil {
		return Identity{}, rpcErrorf(grpcUnauthenticated, "missing bearer token")
	}
	identity, err := s.tokens.Authenticate(ctx, token)
	if err != nil {
		return Identity{}, rpcErrorf(grpcUnauthenticated, "invalid bearer token")
	}
	return identity, nil
}

func encodeUserToken(token string, expiresAt int64, userID, userName string) []byte {
	message := appendProtoString(nil, 1, token)
	message = appendProtoVarint(message, 2, uint64(expiresAt))
	message = appendProtoString(message, 3, userID)
	return appendProtoString(message, 4, userName)
}

func encodeUserInfo(info UserInfo) []byte {
	message := appendProtoString(nil, 1, info.UserID)
	return appendProtoString(message, 2, info.DisplayName)
}

func encodeResourcePermission(resourceID string, permissions []string) []byte {
	message := appendProtoString(nil, 1, resourceID)
	for _, permission := range permissions {
		message = appendProtoString(message, 2, permission)
	}
	return message
}

func encodeStringField(number int, value string) []byte {
	return appendProtoString(nil, number, value)
}

func grpcErrorStatus(err error) (int, string) {
	var rpc *rpcError
	if errors.As(err, &rpc) {
		return rpc.code, rpc.message
	}
	switch {
	case errors.Is(err, errInvalidProto):
		return grpcInvalidArgument, "invalid protobuf message"
	case errors.Is(err, errTokenRejected), errors.Is(err, errMissingToken):
		return grpcUnauthenticated, "invalid bearer token"
	case errors.Is(err, context.Canceled):
		return grpcCanceled, "request canceled"
	case errors.Is(err, context.DeadlineExceeded):
		return grpcDeadlineExceeded, "request deadline exceeded"
	default:
		return grpcInternal, "internal auth failure"
	}
}

func readGRPCMessage(r *http.Request) ([]byte, error) {
	body, err := io.ReadAll(io.LimitReader(r.Body, maxGRPCMessage+5))
	if err != nil {
		return nil, err
	}
	if len(body) < 5 {
		return nil, errors.New("short gRPC frame")
	}
	if body[0] != 0 {
		return nil, errors.New("compressed gRPC messages are not supported")
	}
	length := int(binary.BigEndian.Uint32(body[1:5]))
	if length < 0 || length > maxGRPCMessage || len(body)-5 != length {
		return nil, errors.New("invalid gRPC frame length")
	}
	return body[5:], nil
}

func writeGRPCResponse(w http.ResponseWriter, message []byte) {
	header := w.Header()
	header.Set("Content-Type", "application/grpc")
	// A status in the initial headers denotes a trailers-only response.
	// For a response with a message, send the status only after its frame.
	header.Set("Trailer", "Grpc-Status")
	w.WriteHeader(http.StatusOK)

	frame := make([]byte, 5+len(message))
	frame[0] = 0
	binary.BigEndian.PutUint32(frame[1:5], uint32(len(message)))
	copy(frame[5:], message)
	if _, err := w.Write(frame); err != nil {
		return
	}
	header.Set("Grpc-Status", strconv.Itoa(grpcOK))
}

func writeGRPCStatus(w http.ResponseWriter, code int, message string) {
	header := w.Header()
	header.Set("Content-Type", "application/grpc")
	header.Set("Grpc-Status", strconv.Itoa(code))
	header.Set("Grpc-Message", encodeGRPCMessage(message))
	w.WriteHeader(http.StatusOK)
}

// encodeGRPCMessage applies the percent-encoding gRPC specifies for status
// messages. Percent signs are escaped first so the result stays unambiguous.
func encodeGRPCMessage(message string) string {
	var builder strings.Builder
	for i := 0; i < len(message); i++ {
		c := message[i]
		switch {
		case c == '%':
			builder.WriteString("%25")
		case c < 0x20 || c > 0x7e:
			builder.WriteString("%")
			builder.WriteByte("0123456789ABCDEF"[c>>4])
			builder.WriteByte("0123456789ABCDEF"[c&0xf])
		default:
			builder.WriteByte(c)
		}
	}
	return builder.String()
}
