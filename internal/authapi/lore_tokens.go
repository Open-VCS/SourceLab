package authapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
)

type loreTokenItem struct {
	ID         string  `json:"id"`
	Name       string  `json:"name"`
	Scopes     string  `json:"scopes"`
	CreatedAt  string  `json:"created_at"`
	ExpiresAt  string  `json:"expires_at"`
	LastUsedAt *string `json:"last_used_at"`
	RevokedAt  *string `json:"revoked_at"`
}

type createLoreTokenRequest struct {
	Name          string `json:"name"`
	Scopes        string `json:"scopes"`
	ExpiresInDays int    `json:"expires_in_days"`
}

type createLoreTokenResponse struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Token     string `json:"token"`
	Scopes    string `json:"scopes"`
	ExpiresAt string `json:"expires_at"`
	RemoteURL string `json:"remote_url"`
}

func (s *server) listLoreTokens(w http.ResponseWriter, r *http.Request) {
	session, err := s.authenticatedSession(r)
	if err != nil {
		WriteError(w, err)
		return
	}

	records, err := listLoreTokenRecords(r.Context(), s.orm, session.userID)
	if err != nil {
		WriteError(w, errInternal(err))
		return
	}

	items := make([]loreTokenItem, 0, len(records))
	for _, record := range records {
		items = append(items, loreTokenItem{
			ID:         record.id,
			Name:       record.name,
			Scopes:     record.scopes,
			CreatedAt:  formatLoreTime(record.createdAt),
			ExpiresAt:  formatLoreTime(record.expiresAt),
			LastUsedAt: formatOptionalLoreTime(record.lastUsedAt),
			RevokedAt:  formatOptionalLoreTime(record.revokedAt),
		})
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *server) createLoreToken(w http.ResponseWriter, r *http.Request) {
	userID, err := s.userID(r)
	if err != nil {
		WriteError(w, err)
		return
	}

	var req createLoreTokenRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		WriteError(w, newError(http.StatusBadRequest, "invalid request body"))
		return
	}

	name := strings.TrimSpace(req.Name)
	if name == "" || len(name) > 255 {
		WriteError(w, errInvalidOperation("token name must be 1-255 characters"))
		return
	}

	scopes, err := parseLoreScopeSet(req.Scopes)
	if err != nil {
		WriteError(w, errInvalidOperation("invalid scopes; use lore:read or lore:read lore:write"))
		return
	}

	switch req.ExpiresInDays {
	case 30, 90, 365:
	default:
		WriteError(w, errInvalidOperation("expires_in_days must be 30, 90, or 365"))
		return
	}

	user, err := s.findUserByID(r.Context(), userID)
	if err != nil {
		WriteError(w, err)
		return
	}

	now := time.Now().UTC()
	expiresAt := now.Add(time.Duration(req.ExpiresInDays) * 24 * time.Hour)
	jti := uuid.NewString()
	hostname := loreHostname(s.cfg.publicURL)

	token, err := mintManagedLoreToken(
		s.cfg.loreJWTSecret,
		user.id,
		user.username,
		jti,
		scopes.String(),
		now,
		expiresAt,
		hostname,
	)
	if err != nil {
		WriteError(w, errInternal(err))
		return
	}

	record, err := createLoreTokenRecord(
		r.Context(),
		s.orm,
		userID,
		name,
		jti,
		scopes.String(),
		expiresAt,
	)
	if err != nil {
		WriteError(w, errInternal(err))
		return
	}

	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusCreated, createLoreTokenResponse{
		ID:        record.id,
		Name:      record.name,
		Token:     token,
		Scopes:    record.scopes,
		ExpiresAt: formatLoreTime(record.expiresAt),
		RemoteURL: loreRemoteURL(s.cfg.publicURL, s.cfg.lorePort),
	})
}

func (s *server) revokeLoreToken(w http.ResponseWriter, r *http.Request) {
	userID, err := s.userID(r)
	if err != nil {
		WriteError(w, err)
		return
	}

	tokenID := r.PathValue("id")
	if _, err := uuid.Parse(tokenID); err != nil {
		WriteError(w, errInvalidOperation("invalid token ID"))
		return
	}

	err = revokeLoreTokenRecord(r.Context(), s.orm, tokenID, userID, time.Now().UTC())
	if errors.Is(err, errLoreTokenNotFound) {
		WriteError(w, errNotFound("Lore token "+tokenID))
		return
	}
	if err != nil {
		WriteError(w, errInternal(err))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func formatLoreTime(value time.Time) string {
	return value.UTC().Format(time.RFC3339Nano)
}

func formatOptionalLoreTime(value *time.Time) *string {
	if value == nil {
		return nil
	}
	formatted := formatLoreTime(*value)
	return &formatted
}

// loreHostname mirrors the old remote-URL derivation: scheme from the public
// URL and the bare host without an explicit port.
func loreHostname(publicURL string) string {
	parsed, err := url.Parse(publicURL)
	if err != nil {
		return ""
	}
	return parsed.Hostname()
}

func loreRemoteURL(publicURL string, port int) string {
	scheme := "lore"
	parsed, err := url.Parse(publicURL)
	if err == nil && parsed.Scheme == "https" {
		scheme = "lores"
	}
	return fmt.Sprintf("%s://%s:%d", scheme, loreHostname(publicURL), port)
}
