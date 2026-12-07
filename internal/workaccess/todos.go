package workaccess

import (
	"net/http"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type todo struct {
	UserID       string    `gorm:"type:varchar(36);not null;primaryKey;index:idx_work_todo_user_time,priority:1"`
	Kind         string    `gorm:"type:varchar(16);not null;primaryKey"`
	TargetID     string    `gorm:"type:varchar(36);not null;primaryKey"`
	RepositoryID string    `gorm:"type:varchar(36);not null"`
	SavedAt      time.Time `gorm:"not null;index:idx_work_todo_user_time,priority:2,sort:desc"`
}

func (todo) TableName() string { return "user_work_todos" }

func (h handler) saveTodo(w http.ResponseWriter, r *http.Request) {
	user, ok := h.authenticate(w, r)
	if !ok {
		return
	}
	target, ok := readTarget(w, r)
	if !ok {
		return
	}
	db := h.db.WithContext(r.Context())
	repoID := targetRepository(w, db, user, target)
	if repoID == "" {
		return
	}
	value := todo{UserID: user, Kind: target.Kind, TargetID: target.ID, RepositoryID: repoID, SavedAt: h.now().UTC()}
	if err := db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "user_id"}, {Name: "kind"}, {Name: "target_id"}},
		DoNothing: true,
	}).Create(&value).Error; err != nil {
		fail(w, http.StatusInternalServerError, "unable to save to-do")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h handler) completeTodo(w http.ResponseWriter, r *http.Request) {
	user, ok := h.authenticate(w, r)
	if !ok {
		return
	}
	target := workTarget{Kind: r.PathValue("kind"), ID: r.PathValue("id")}
	if !target.valid() {
		fail(w, http.StatusBadRequest, "invalid work item")
		return
	}
	// Completion modifies only the caller's private row. It remains possible
	// after a target is removed or a caller loses access, without revealing
	// whether either the target or the pending to-do exists.
	if err := h.db.WithContext(r.Context()).Where("user_id = ? AND kind = ? AND target_id = ?", user, target.Kind, target.ID).Delete(&todo{}).Error; err != nil {
		fail(w, http.StatusInternalServerError, "unable to complete to-do")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h handler) listTodos(w http.ResponseWriter, r *http.Request) {
	user, ok := h.authenticate(w, r)
	if !ok {
		return
	}
	offset, ok := readOffset(w, r)
	if !ok {
		return
	}
	db := h.db.WithContext(r.Context())
	base := joinWorkTargets(visibleRepositories(db, user, true).
		Joins("JOIN users u ON u.id = r.owner_id").
		Joins("JOIN user_work_todos v ON v.user_id = ? AND v.repository_id = r.id", user))
	var count int64
	if err := base.Session(&gorm.Session{}).Count(&count).Error; err != nil {
		fail(w, http.StatusInternalServerError, "unable to count to-dos")
		return
	}
	items, ok := loadPage(w, base.
		Joins("LEFT JOIN user_work_stars s ON s.user_id = ? AND s.repository_id = r.id", user).
		Order("v.saved_at DESC, v.kind ASC, v.target_id ASC"),
		commonItemFields+targetItemFields+", v.saved_at AS visited_at", offset)
	if ok {
		writePage(w, struct {
			accessPage
			Total int64 `json:"total"`
		}{items, count})
	}
}
