// Package deviceapi exposes browser approval for RFC 8628 and stock Lore gRPC
// device sign-in. The native protocol endpoints live on the Lore auth listener;
// these session-authenticated
// routes let a signed-in VersionLab user review, approve, or deny a pending
// native-client login.
//
// The handlers never return device code hashes, approving user IDs, or token
// metadata. They are additive to the session-cookie API contract:
//
//	GET  /api/v1/auth/device?user_code=ABCD-EFGH
//	POST /api/v1/auth/device/approve
//	POST /api/v1/auth/device/deny
package deviceapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/Open-VCS/VersionLab/internal/authapi"
	"github.com/Open-VCS/VersionLab/internal/instanceconfig"
	"github.com/Open-VCS/VersionLab/internal/loreauth"
)

// BrowserPath is the session-cookie device-approval mount. Native credential exchange uses different endpoints.
const BrowserPath = "/api/v1/auth/device"

// Service is the subset of the Lore auth service the approval handlers need.
// loreauth.Service implements it; tests can substitute a fake.
type Service interface {
	DeviceAuthorizationByUserCode(ctx context.Context, userCode string) (loreauth.DeviceAuthorization, bool, error)
	ApproveDeviceCode(ctx context.Context, userCode, userID string) error
	DenyDeviceCode(ctx context.Context, userCode string) error
}

type handler struct {
	db            *sql.DB
	service       Service
	configuration *instanceconfig.Manager
}

type deviceAuthorizationResponse struct {
	UserCode              string   `json:"user_code"`
	ClientID              string   `json:"client_id"`
	Scopes                []string `json:"scopes"`
	Status                string   `json:"status"`
	ExpiresAt             string   `json:"expires_at"`
	ApprovalBlockedReason string   `json:"approval_blocked_reason,omitempty"`
}

type deviceDecisionRequest struct {
	UserCode string `json:"user_code"`
}

type deviceDecisionResponse struct {
	UserCode string `json:"user_code"`
	Status   string `json:"status"`
}

// Register installs the authenticated device approval routes on mux. The
// handlers resolve the session user through authapi.UserID, which enforces the
// existing Origin and CSRF rules for unsafe methods.
func Register(mux *http.ServeMux, db *sql.DB, service Service, managers ...*instanceconfig.Manager) {
	if mux == nil || db == nil || service == nil {
		return
	}
	h := &handler{db: db, service: service}
	if len(managers) > 0 {
		h.configuration = managers[0]
	}
	mux.HandleFunc("GET /api/v1/auth/device", h.lookup)
	mux.HandleFunc("POST /api/v1/auth/device/approve", h.approve)
	mux.HandleFunc("POST /api/v1/auth/device/deny", h.deny)
}

func (h *handler) lookup(w http.ResponseWriter, r *http.Request) {
	if _, err := authapi.UserID(r, h.db, h.configuration); err != nil {
		authapi.WriteError(w, err)
		return
	}

	userCode := strings.TrimSpace(r.URL.Query().Get("user_code"))
	if userCode == "" {
		writeError(w, http.StatusBadRequest, "user_code is required")
		return
	}
	record, found, err := h.service.DeviceAuthorizationByUserCode(r.Context(), userCode)
	if err != nil {
		log.Printf("deviceapi: read device authorization: %v", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	if !found {
		writeError(w, http.StatusNotFound, "device code not found")
		return
	}
	if record.Status == loreauth.DeviceStatusExpired || expired(record) {
		writeError(w, http.StatusGone, "device code has expired")
		return
	}

	var approvalBlockedReason string
	if !h.configuration.LoreDeviceApprovalAllowed() {
		approvalBlockedReason = loreauth.ErrDeviceApprovalDisabled.Error()
	}
	writeJSON(w, http.StatusOK, deviceAuthorizationResponse{
		ApprovalBlockedReason: approvalBlockedReason,
		UserCode:              record.UserCode,
		ClientID:              record.ClientID,
		Scopes:                splitScopes(record.Scopes),
		Status:                record.Status,
		ExpiresAt:             record.ExpiresAt.UTC().Format(time.RFC3339),
	})
}

func (h *handler) approve(w http.ResponseWriter, r *http.Request) {
	userID, userCode, ok := h.beginDecision(w, r)
	if !ok {
		return
	}
	if err := h.service.ApproveDeviceCode(r.Context(), userCode, userID); err != nil {
		writeDecisionError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, deviceDecisionResponse{UserCode: userCode, Status: loreauth.DeviceStatusApproved})
}

func (h *handler) deny(w http.ResponseWriter, r *http.Request) {
	_, userCode, ok := h.beginDecision(w, r)
	if !ok {
		return
	}
	if err := h.service.DenyDeviceCode(r.Context(), userCode); err != nil {
		writeDecisionError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, deviceDecisionResponse{UserCode: userCode, Status: loreauth.DeviceStatusDenied})
}

// beginDecision authenticates the browser session, enforces the unsafe-method
// CSRF/Origin rules, and decodes the user code. It writes the response itself
// and reports false on failure.
func (h *handler) beginDecision(w http.ResponseWriter, r *http.Request) (userID, userCode string, ok bool) {
	userID, err := authapi.UserID(r, h.db, h.configuration)
	if err != nil {
		authapi.WriteError(w, err)
		return "", "", false
	}

	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	var req deviceDecisionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return "", "", false
	}
	userCode = strings.TrimSpace(req.UserCode)
	if userCode == "" {
		writeError(w, http.StatusBadRequest, "user_code is required")
		return "", "", false
	}
	return userID, userCode, true
}

func writeDecisionError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, loreauth.ErrDeviceApprovalDisabled):
		writeError(w, http.StatusForbidden, err.Error())
	case errors.Is(err, loreauth.ErrDeviceCodeNotFound):
		writeError(w, http.StatusNotFound, "device code not found")
	case errors.Is(err, loreauth.ErrDeviceCodeExpired):
		writeError(w, http.StatusGone, "device code has expired")
	case errors.Is(err, loreauth.ErrDeviceCodeDecided):
		writeError(w, http.StatusConflict, "device code was already decided")
	default:
		log.Printf("deviceapi: decide device authorization: %v", err)
		writeError(w, http.StatusInternalServerError, "internal error")
	}
}

func expired(record loreauth.DeviceAuthorization) bool {
	if record.Status != loreauth.DeviceStatusPending && record.Status != loreauth.DeviceStatusApproved {
		return false
	}
	return !time.Now().UTC().Before(record.ExpiresAt)
}

func splitScopes(scopes string) []string {
	fields := strings.Fields(scopes)
	if len(fields) == 0 {
		return []string{}
	}
	return fields
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
