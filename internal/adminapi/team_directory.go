package adminapi

import (
	"context"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Open-VCS/VersionLab/internal/accountnamespace"
)

// Keep the directory and overview count in agreement. A prefix alone is not
// sufficient: a Team is personal only when its slug matches a member's ID.
const sharedTeamPredicate = `NOT (
	SUBSTR(teams.slug, 1, ?) = ? AND EXISTS (
		SELECT 1 FROM memberships
		WHERE memberships.team_id = teams.id
		AND SUBSTR(teams.slug, ?) = REPLACE(memberships.user_id, '-', '')
	))`

func sharedTeamArguments() []any {
	prefix := accountnamespace.DefaultNamespaceSlugPrefix
	return []any{len(prefix), prefix, len(prefix) + 1}
}

const teamDirectoryPageSize = 25

type teamDirectoryEntry struct {
	ID                string `json:"id"`
	Name              string `json:"name"`
	Slug              string `json:"slug"`
	ActiveMemberCount int64  `json:"active_member_count"`
	ActiveOwnerCount  int64  `json:"active_owner_count"`
	RepositoryCount   int64  `json:"repository_count"`
}

type teamDirectoryPage struct {
	Items []teamDirectoryEntry `json:"items"`
	Next  *string              `json:"next_after"`
}

func (s *server) listTeamDirectory(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	args := r.URL.Query()
	search, after := strings.TrimSpace(args.Get("q")), args.Get("after")
	if len(search) > 128 || len(after) > 255 || !utf8.ValidString(search) || !utf8.ValidString(after) {
		writeError(w, http.StatusBadRequest, "invalid Team search or page cursor")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	query := s.orm.WithContext(ctx).Table("teams").
		Select(`teams.id, teams.name, teams.slug,
			(SELECT COUNT(*) FROM memberships m JOIN users u ON u.id=m.user_id AND u.suspended=FALSE
			 WHERE m.team_id=teams.id) AS active_member_count,
			(SELECT COUNT(*) FROM memberships m JOIN users u ON u.id=m.user_id AND u.suspended=FALSE
			 WHERE m.team_id=teams.id AND m.role='owner') AS active_owner_count,
			(SELECT COUNT(*) FROM projects p JOIN repositories rr ON rr.project_id=p.id
			 WHERE p.team_id=teams.id AND rr.provisioning_state='active') AS repository_count`).
		Where(sharedTeamPredicate, sharedTeamArguments()...)
	if after != "" {
		// The canonical slug is unique in all supported databases.
		query = query.Where("teams.slug > ?", after)
	}
	if search != "" {
		like := "%" + strings.NewReplacer("!", "!!", "%", "!%", "_", "!_").Replace(strings.ToLower(search)) + "%"
		query = query.Where("(LOWER(teams.name) LIKE ? ESCAPE '!' OR LOWER(teams.slug) LIKE ? ESCAPE '!')", like, like)
	}
	reply := teamDirectoryPage{Items: []teamDirectoryEntry{}}
	if err := query.Order("teams.slug ASC").Limit(teamDirectoryPageSize + 1).Scan(&reply.Items).Error; err != nil {
		writeInternal(w, err)
		return
	}
	if len(reply.Items) > teamDirectoryPageSize {
		reply.Items = reply.Items[:teamDirectoryPageSize]
		reply.Next = &reply.Items[teamDirectoryPageSize-1].Slug
	}
	writeJSON(w, http.StatusOK, reply)
}
