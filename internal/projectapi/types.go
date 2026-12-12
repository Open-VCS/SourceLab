package projectapi

import (
	"strings"
	"time"

	"github.com/Open-VCS/SourceLab/internal/timeutil"
	"github.com/Open-VCS/SourceLab/internal/uuidutil"
	"github.com/google/uuid"
)

// teamNamespaceResponse is the public teamNamespace DTO. Field names match the
// Rust handler and the web contract in apps/web/src/lib/api.
type teamNamespaceResponse struct {
	ID        string `json:"id"`
	Slug      string `json:"slug"`
	Name      string `json:"name"`
	CreatedAt string `json:"created_at"`
}

// membershipResponse is the public membership DTO.
type membershipResponse struct {
	ID        string `json:"id"`
	TeamID    string `json:"team_id"`
	UserID    string `json:"user_id"`
	Username  string `json:"username,omitempty"`
	Active    *bool  `json:"active,omitempty"`
	Role      string `json:"role"`
	CreatedAt string `json:"created_at"`
}

// projectResponse is the public project DTO.
type projectResponse struct {
	ID        string `json:"id"`
	TeamID    string `json:"team_id"`
	Slug      string `json:"slug"`
	Name      string `json:"name"`
	CreatedAt string `json:"created_at"`
}

type createTeamNamespaceRequest struct {
	Slug string `json:"slug"`
	Name string `json:"name"`
}

type updateTeamNamespaceRequest struct {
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

// teamNamespace, membership, and project are persistence-facing values shared by
// the SQL store and the handler layer. They never escape this package.
type teamNamespace struct {
	ID        string
	Slug      string
	Name      string
	CreatedAt time.Time
}

type membership struct {
	Active    *bool
	Username  string
	ID        string
	TeamID    string
	UserID    string
	Role      role
	CreatedAt time.Time
}

type project struct {
	ID        string
	TeamID    string
	Slug      string
	Name      string
	CreatedAt time.Time
}

func (o teamNamespace) response() teamNamespaceResponse {
	return teamNamespaceResponse{ID: o.ID, Slug: o.Slug, Name: o.Name, CreatedAt: formatTime(o.CreatedAt)}
}

func (m membership) response() membershipResponse {
	return membershipResponse{
		ID:        m.ID,
		TeamID:    m.TeamID,
		UserID:    m.UserID,
		Username:  m.Username,
		Active:    m.Active,
		Role:      string(m.Role),
		CreatedAt: formatTime(m.CreatedAt),
	}
}

func (p project) response() projectResponse {
	return projectResponse{
		ID:        p.ID,
		TeamID:    p.TeamID,
		Slug:      p.Slug,
		Name:      p.Name,
		CreatedAt: formatTime(p.CreatedAt),
	}
}

func formatTime(t time.Time) string {
	return timeutil.FormatTimestamp(t)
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
	return uuidutil.Valid(s)
}

// newUUID returns a lower-case RFC 4122 version 4 UUID.
func newUUID() string {
	return uuid.NewString()
}

func simpleUUID(s string) string {
	return strings.ReplaceAll(s, "-", "")
}

func validName(value string) bool {
	return len(value) >= 1 && len(value) <= 255
}
