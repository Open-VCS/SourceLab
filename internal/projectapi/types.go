package projectapi

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"
	"time"
)

// organisationResponse is the public organisation DTO. Field names match the
// Rust handler and the web contract in apps/web/src/lib/api.
type organisationResponse struct {
	ID        string `json:"id"`
	Slug      string `json:"slug"`
	Name      string `json:"name"`
	CreatedAt string `json:"created_at"`
}

// membershipResponse is the public membership DTO.
type membershipResponse struct {
	ID             string `json:"id"`
	OrganisationID string `json:"organisation_id"`
	UserID         string `json:"user_id"`
	Username       string `json:"username,omitempty"`
	Active         *bool  `json:"active,omitempty"`
	Role           string `json:"role"`
	CreatedAt      string `json:"created_at"`
}

// projectResponse is the public project DTO.
type projectResponse struct {
	ID             string `json:"id"`
	OrganisationID string `json:"organisation_id"`
	Slug           string `json:"slug"`
	Name           string `json:"name"`
	CreatedAt      string `json:"created_at"`
}

type createOrganisationRequest struct {
	Slug string `json:"slug"`
	Name string `json:"name"`
}

type updateOrganisationRequest struct {
	Slug string `json:"slug"`
	Name string `json:"name"`
}

type addMembershipRequest struct {
	UserID   string `json:"user_id"`
	Username string `json:"username"`
	Role     role   `json:"role"`
}

type updateMembershipRequest struct {
	Role role `json:"role"`
}

type createProjectRequest struct {
	Slug string `json:"slug"`
	Name string `json:"name"`
}

type updateProjectRequest struct {
	Slug string `json:"slug"`
	Name string `json:"name"`
}

// organisation, membership, and project are persistence-facing values shared by
// the SQL store and the handler layer. They never escape this package.
type organisation struct {
	ID        string
	Slug      string
	Name      string
	CreatedAt time.Time
}

type membership struct {
	Active         *bool
	Username       string
	ID             string
	OrganisationID string
	UserID         string
	Role           role
	CreatedAt      time.Time
}

type project struct {
	ID             string
	OrganisationID string
	Slug           string
	Name           string
	CreatedAt      time.Time
}

func (o organisation) response() organisationResponse {
	return organisationResponse{ID: o.ID, Slug: o.Slug, Name: o.Name, CreatedAt: formatTime(o.CreatedAt)}
}

func (m membership) response() membershipResponse {
	return membershipResponse{
		ID:             m.ID,
		OrganisationID: m.OrganisationID,
		UserID:         m.UserID,
		Username:       m.Username,
		Active:         m.Active,
		Role:           string(m.Role),
		CreatedAt:      formatTime(m.CreatedAt),
	}
}

func (p project) response() projectResponse {
	return projectResponse{
		ID:             p.ID,
		OrganisationID: p.OrganisationID,
		Slug:           p.Slug,
		Name:           p.Name,
		CreatedAt:      formatTime(p.CreatedAt),
	}
}

func formatTime(t time.Time) string {
	return t.UTC().Format(time.RFC3339Nano)
}

// parseTimeValue normalises the timestamp representations produced by the
// supported SQL drivers (time.Time, RFC3339 text, or SQLite-style text).
func parseTimeValue(v any) time.Time {
	switch value := v.(type) {
	case time.Time:
		return value
	case []byte:
		return parseTimeString(string(value))
	case string:
		return parseTimeString(value)
	default:
		return time.Time{}
	}
}

func parseTimeString(s string) time.Time {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}
	}
	layouts := []string{
		time.RFC3339Nano,
		"2006-01-02 15:04:05.999999999-07:00",
		"2006-01-02 15:04:05.999999999-07:00:00",
		"2006-01-02 15:04:05.999999999 -0700 MST",
		"2006-01-02 15:04:05.999999999",
		"2006-01-02T15:04:05.999999999",
		"2006-01-02 15:04:05",
		"2006-01-02",
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, s); err == nil {
			return t
		}
	}
	return time.Time{}
}

func validUUID(s string) bool {
	switch len(s) {
	case 32:
		_, err := hex.DecodeString(s)
		return err == nil
	case 36:
		if s[8] != '-' || s[13] != '-' || s[18] != '-' || s[23] != '-' {
			return false
		}
		_, err := hex.DecodeString(s[0:8] + s[9:13] + s[14:18] + s[19:23] + s[24:36])
		return err == nil
	default:
		return false
	}
}

// newUUID returns a lower-case RFC 4122 version 4 UUID.
func newUUID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(fmt.Sprintf("projectapi: crypto/rand failed: %v", err))
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	dst := make([]byte, 36)
	hex.Encode(dst[0:8], b[0:4])
	dst[8] = '-'
	hex.Encode(dst[9:13], b[4:6])
	dst[13] = '-'
	hex.Encode(dst[14:18], b[6:8])
	dst[18] = '-'
	hex.Encode(dst[19:23], b[8:10])
	dst[23] = '-'
	hex.Encode(dst[24:36], b[10:16])
	return string(dst)
}

func simpleUUID(s string) string {
	return strings.ReplaceAll(s, "-", "")
}

func validName(value string) bool {
	return len(value) >= 1 && len(value) <= 255
}
