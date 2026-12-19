package adminapi

import (
	"errors"
	"net/http"

	"github.com/Open-VCS/SourceLab/internal/store"
	"gorm.io/gorm"
)

// Recorded timestamps are canonical UTC RFC3339Nano. Drop the final Z for
// ordering: within a second its bare prefix precedes fractional instants.
const auditInstant = "SUBSTR(a.occurred_at, 1, LENGTH(a.occurred_at) - 1)"

type accessGroupHistoryEntry struct {
	ID            string  `json:"id"`
	Action        string  `json:"action"`
	OccurredAt    string  `json:"occurred_at"`
	ActorID       string  `json:"actor_id"`
	ActorUsername *string `json:"actor_username"`
}

func (s *server) instanceAccessGroupHistory(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	id := r.PathValue("access_group_id")
	if !isUUID(id) {
		writeError(w, http.StatusNotFound, "access group not found")
		return
	}
	db := s.orm.WithContext(r.Context())
	var group store.AccessGroup
	err := db.Select("id", "team_id").Where("id = ?", id).Take(&group).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		writeError(w, http.StatusNotFound, "access group not found")
		return
	}
	if err != nil {
		writeInternal(w, err)
		return
	}
	history := func() *gorm.DB {
		return db.Table("admin_access_group_audit a").
			Where("a.access_group_id = ? AND a.team_id = ?", id, group.TeamID).
			Where("a.action IN ?", []string{"rename", "transfer_owner", "repair_owner"})
	}
	// Legacy installations may have email-shaped usernames. Keep them out
	// of this projection just like missing accounts; the actor ID remains.
	q := history().Joins("LEFT JOIN users u ON u.id = a.actor_id").
		Select("a.id, a.action, a.occurred_at, a.actor_id, CASE WHEN u.username NOT LIKE '%@%' THEN u.username END AS actor_username")
	if before := r.URL.Query().Get("before"); before != "" {
		if !isUUID(before) {
			writeError(w, http.StatusBadRequest, "invalid access group history cursor")
			return
		}
		var cursor struct{ Instant string }
		err = history().Select(auditInstant+" AS instant").Where("a.id = ?", before).Take(&cursor).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeError(w, http.StatusBadRequest, "invalid access group history cursor")
			return
		}
		if err != nil {
			writeInternal(w, err)
			return
		}
		q = q.Where("("+auditInstant+" < ? OR ("+auditInstant+" = ? AND a.id < ?))", cursor.Instant, cursor.Instant, before)
	}
	items := make([]accessGroupHistoryEntry, 0, adminTeamPage+1)
	if err := q.Order(auditInstant + " DESC, a.id DESC").Limit(adminTeamPage + 1).Scan(&items).Error; err != nil {
		writeInternal(w, err)
		return
	}
	var next *string
	if len(items) > adminTeamPage {
		items = items[:adminTeamPage]
		next = &items[len(items)-1].ID
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "next_before": next})
}
