package adminapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/Open-VCS/SourceLab/internal/store"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const reportPageSize = 30

type repositoryReportSummary struct {
	ID                 string  `json:"id"`
	RepositoryID       string  `json:"repository_id,omitempty"`
	RepositoryPath     string  `json:"repository_path,omitempty"`
	Category           string  `json:"category"`
	Reason             string  `json:"reason"`
	Status             string  `json:"status"`
	CreatedAt          string  `json:"created_at"`
	ResolvedAt         *string `json:"resolved_at"`
	ProfileUsername    *string `json:"profile_username,omitempty"`
	ResolvedByUsername *string `json:"resolved_by_username,omitempty"`
}

// repositoryReportRow mirrors the repository_reports projection. It is a
// persistence type and never crosses the HTTP boundary directly.
type repositoryReportRow struct {
	ID                 string  `gorm:"column:id"`
	RepositoryID       string  `gorm:"column:repository_id"`
	RepositoryPath     string  `gorm:"column:repository_path"`
	Category           string  `gorm:"column:category"`
	Reason             string  `gorm:"column:reason"`
	Status             string  `gorm:"column:status"`
	CreatedAt          string  `gorm:"column:created_at"`
	ResolvedAt         *string `gorm:"column:resolved_at"`
	ProfileUsername    *string `gorm:"column:profile_username"`
	ResolvedByUsername *string `gorm:"column:resolved_by_username"`
}

func (s *server) listRepositoryReports(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	status := r.URL.Query().Get("status")
	if status == "" {
		status = "open"
	}
	if status != "open" && status != "resolved" && status != "dismissed" {
		writeError(w, http.StatusUnprocessableEntity, "invalid report status")
		return
	}
	db := s.orm.WithContext(r.Context()).Session(&gorm.Session{Logger: logger.Discard})
	query := db.Model(&store.RepositoryReport{}).Where("status = ?", status)
	// Existing clients see only repositories unless they opt into profile reports.
	switch r.URL.Query().Get("target") {
	case "", "repository":
		query = query.Where("profile_user_id IS NULL")
	case "profile":
		query = query.Where("profile_user_id IS NOT NULL")
	case "all":
	default:
		writeError(w, http.StatusUnprocessableEntity, "invalid report target")
		return
	}
	if cursor := r.URL.Query().Get("after"); cursor != "" {
		if !isUUID(cursor) {
			writeError(w, http.StatusUnprocessableEntity, "invalid report cursor")
			return
		}
		var anchor struct{ CreatedAt string }
		err := db.Model(&store.RepositoryReport{}).Select("created_at").Where("id = ?", cursor).Take(&anchor).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeError(w, http.StatusUnprocessableEntity, "invalid report cursor")
			return
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, "could not load reports")
			return
		}
		query = query.Where("(created_at > ? OR (created_at = ? AND id > ?))", anchor.CreatedAt, anchor.CreatedAt, cursor)
	}
	rows := make([]repositoryReportRow, 0, reportPageSize+1)
	columns := "id, repository_id, repository_path, category, reason, status, created_at, resolved_at, profile_username"
	if status != "open" {
		// Resolve only the deciding account by its immutable ID. Missing accounts
		// must not hide historical reports or fall back to the reporter.
		columns += ", (SELECT username FROM users WHERE users.id = repository_reports.resolved_by) AS resolved_by_username"
	}
	err := query.Select(columns).
		Order("created_at ASC, id ASC").Limit(reportPageSize + 1).Scan(&rows).Error
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load reports")
		return
	}
	var next *string
	if len(rows) > reportPageSize {
		rows = rows[:reportPageSize]
		next = &rows[len(rows)-1].ID
	}
	items := make([]repositoryReportSummary, 0, len(rows))
	for _, row := range rows {
		items = append(items, repositoryReportSummary{
			ID:                 row.ID,
			RepositoryID:       row.RepositoryID,
			RepositoryPath:     row.RepositoryPath,
			Category:           row.Category,
			Reason:             row.Reason,
			Status:             row.Status,
			CreatedAt:          row.CreatedAt,
			ResolvedAt:         row.ResolvedAt,
			ProfileUsername:    row.ProfileUsername,
			ResolvedByUsername: row.ResolvedByUsername,
		})
	}
	writeJSON(w, http.StatusOK, struct {
		Items     []repositoryReportSummary `json:"items"`
		NextAfter *string                   `json:"next_after"`
	}{items, next})
}

func (s *server) resolveRepositoryReport(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	userID, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	id := r.PathValue("report_id")
	if !isUUID(id) {
		writeError(w, http.StatusUnprocessableEntity, "invalid report ID")
		return
	}
	var input struct {
		Status string `json:"status"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 512))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&input) != nil || !errors.Is(decoder.Decode(new(json.RawMessage)), io.EOF) {
		writeError(w, http.StatusBadRequest, "invalid resolution body")
		return
	}
	if input.Status != "resolved" && input.Status != "dismissed" {
		writeError(w, http.StatusUnprocessableEntity, "choose resolved or dismissed")
		return
	}
	db := s.orm.WithContext(r.Context()).Session(&gorm.Session{Logger: logger.Discard})
	result := db.Model(&store.RepositoryReport{}).Where("id = ? AND status = ?", id, "open").Updates(map[string]any{
		"status": input.Status, "resolved_at": s.now().UTC().Format("2006-01-02T15:04:05.000000000Z"),
		"resolved_by": userID, "pending_key": nil,
	})
	if result.Error != nil {
		writeError(w, http.StatusInternalServerError, "could not close report")
		return
	}
	if result.RowsAffected != 1 {
		var count int64
		if err := db.Model(&store.RepositoryReport{}).Where("id = ?", id).Count(&count).Error; err != nil {
			writeError(w, http.StatusInternalServerError, "could not close report")
			return
		}
		if count == 0 {
			writeError(w, http.StatusNotFound, "report not found")
		} else {
			writeError(w, http.StatusConflict, "report is already closed")
		}
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
