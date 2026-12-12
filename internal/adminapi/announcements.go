package adminapi

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Open-VCS/VersionLab/internal/store"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const (
	adminAnnouncements     = "/api/v1/admin/announcements"
	visibleAnnouncements   = "/api/v1/instance/announcements"
	announcementPageSize   = 25
	maxActiveAnnouncements = 5
	announcementPublic     = "public"
	announcementMembers    = "signed_in"
)

type announcementDraft struct {
	Title       string     `json:"title"`
	Message     string     `json:"message"`
	Audience    string     `json:"audience"`
	Severity    string     `json:"severity"`
	Dismissible bool       `json:"dismissible"`
	StartsAt    *time.Time `json:"starts_at"`
	EndsAt      *time.Time `json:"ends_at"`
	Revision    string     `json:"revision,omitempty"`
}

// The same projection omits author IDs and other administrative metadata for
// both consumers. Only administrators receive inactive/scheduled rows.
type announcementView struct {
	ID          string     `json:"id"`
	Revision    string     `json:"revision"`
	Title       string     `json:"title"`
	Message     string     `json:"message"`
	Severity    string     `json:"severity"`
	Audience    string     `json:"audience"`
	Dismissible bool       `json:"dismissible"`
	StartsAt    time.Time  `json:"starts_at"`
	EndsAt      *time.Time `json:"ends_at"`
}

func (s *server) registerAnnouncements(mux *http.ServeMux) {
	mux.HandleFunc("GET "+visibleAnnouncements, s.listVisibleAnnouncements)
	mux.HandleFunc("GET "+adminAnnouncements, s.listAnnouncements)
	mux.HandleFunc("POST "+adminAnnouncements, s.createAnnouncement)
	mux.HandleFunc("PUT "+adminAnnouncements+"/{id}", s.updateAnnouncement)
	mux.HandleFunc("DELETE "+adminAnnouncements+"/{id}", s.deleteAnnouncement)
}

func privateAnnouncementResponse(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Add("Vary", "Cookie")
}

func projectAnnouncements(rows []store.InstanceAnnouncement) []announcementView {
	views := make([]announcementView, 0, len(rows))
	for _, row := range rows {
		view := announcementView{ID: row.ID, Revision: row.Revision, Title: row.Title, Message: row.Message,
			Severity: row.Severity, Audience: row.Audience, Dismissible: row.Dismissible, StartsAt: time.UnixMilli(row.StartsAt).UTC()}
		if row.EndsAt != nil {
			end := time.UnixMilli(*row.EndsAt).UTC()
			view.EndsAt = &end
		}
		views = append(views, view)
	}
	return views
}

func (s *server) listVisibleAnnouncements(w http.ResponseWriter, r *http.Request) {
	privateAnnouncementResponse(w)
	audiences := []string{announcementPublic}
	// UserID uses the real browser session and refuses suspended accounts.
	// Invalid, expired or unavailable identity always gets the public subset.
	if s.userID != nil {
		if id, err := s.userID(r); id != "" && err == nil {
			audiences = append(audiences, announcementMembers)
		}
	}
	now := s.now().UnixMilli()
	var rows []store.InstanceAnnouncement
	if err := s.announcementDB(r).Where("audience IN ? AND starts_at <= ? AND (ends_at IS NULL OR ends_at > ?)", audiences, now, now).
		Order("starts_at DESC, id DESC").Limit(maxActiveAnnouncements).Find(&rows).Error; err != nil {
		announcementStorageError(w, "list visible")
		return
	}
	writeJSON(w, http.StatusOK, projectAnnouncements(rows))
}

func (s *server) listAnnouncements(w http.ResponseWriter, r *http.Request) {
	privateAnnouncementResponse(w)
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	offset := 0
	if query := r.URL.Query().Get("offset"); query != "" {
		next, err := strconv.ParseInt(query, 10, 32)
		if err != nil || next < 0 {
			writeError(w, http.StatusBadRequest, "invalid announcement page")
			return
		}
		offset = int(next)
	}
	var rows []store.InstanceAnnouncement
	if err := s.announcementDB(r).Order("published_at DESC, id DESC").Offset(offset).Limit(announcementPageSize + 1).Find(&rows).Error; err != nil {
		announcementStorageError(w, "list admin")
		return
	}
	var next *int
	if len(rows) > announcementPageSize {
		rows = rows[:announcementPageSize]
		value := offset + announcementPageSize
		next = &value
	}
	writeJSON(w, http.StatusOK, struct {
		Items []announcementView `json:"items"`
		Next  *int               `json:"next_offset"`
	}{projectAnnouncements(rows), next})
}

func decodeAnnouncement(w http.ResponseWriter, r *http.Request, now time.Time) (store.InstanceAnnouncement, string, bool) {
	var input announcementDraft
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil || !errors.Is(decoder.Decode(new(any)), io.EOF) {
		writeError(w, http.StatusBadRequest, "invalid announcement")
		return store.InstanceAnnouncement{}, "", false
	}
	row := store.InstanceAnnouncement{
		Revision: uuid.NewString(), Title: strings.TrimSpace(input.Title), Message: strings.TrimSpace(input.Message),
		Audience: input.Audience, Severity: input.Severity, Dismissible: input.Dismissible, StartsAt: now.UnixMilli(),
	}
	if input.StartsAt != nil {
		row.StartsAt = input.StartsAt.UnixMilli()
	}
	if input.EndsAt != nil {
		end := input.EndsAt.UnixMilli()
		row.EndsAt = &end
	}
	var validation string
	switch {
	case !validAnnouncementText(row.Title, 120, false):
		validation = "Enter a title of 1–120 characters on one line."
	case !validAnnouncementText(row.Message, 1200, true):
		validation = "Enter a message of 1–1,200 characters in plain text."
	case row.Audience != announcementPublic && row.Audience != announcementMembers:
		validation = "Choose Everyone or Signed-in users."
	case row.Severity != "info" && row.Severity != "warning" && row.Severity != "critical":
		validation = "Choose Information, Warning or Critical."
	case row.EndsAt != nil && *row.EndsAt <= row.StartsAt:
		validation = "The end must be after the start."
	}
	if validation != "" {
		writeError(w, http.StatusUnprocessableEntity, validation)
		return row, "", false
	}
	return row, input.Revision, true
}

func validAnnouncementText(value string, maxChars int, multiline bool) bool {
	return value != "" && utf8.RuneCountInString(value) <= maxChars && !strings.ContainsFunc(value, func(r rune) bool {
		return unicode.IsControl(r) && (!multiline || r != '\n' && r != '\r' && r != '\t')
	})
}

func (s *server) createAnnouncement(w http.ResponseWriter, r *http.Request) {
	privateAnnouncementResponse(w)
	actor, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	now := s.now()
	row, _, ok := decodeAnnouncement(w, r, now)
	if !ok {
		return
	}
	row.ID, row.PublishedAt = uuid.NewString(), now.UnixMilli()
	if err := s.announcementDB(r).Create(&row).Error; err != nil {
		announcementStorageError(w, "create")
		return
	}
	log.Printf("versionlab: instance_announcement action=create actor=%s announcement=%s", actor, row.ID)
	writeJSON(w, http.StatusCreated, projectAnnouncements([]store.InstanceAnnouncement{row})[0])
}

func (s *server) updateAnnouncement(w http.ResponseWriter, r *http.Request) {
	privateAnnouncementResponse(w)
	actor, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	id := r.PathValue("id")
	if !isUUID(id) {
		writeError(w, http.StatusNotFound, "announcement not found")
		return
	}
	row, revision, ok := decodeAnnouncement(w, r, s.now())
	if !ok {
		return
	}
	if !isUUID(revision) {
		writeError(w, http.StatusBadRequest, "reload the announcement before updating it")
		return
	}
	row.ID = id
	result := s.announcementDB(r).Model(&store.InstanceAnnouncement{}).Where("id = ? AND revision = ?", id, revision).
		Select("revision", "title", "message", "audience", "severity", "dismissible", "starts_at", "ends_at").Updates(&row)
	if !announcementMutationResult(w, result, "update") {
		return
	}
	log.Printf("versionlab: instance_announcement action=update actor=%s announcement=%s", actor, id)
	writeJSON(w, http.StatusOK, projectAnnouncements([]store.InstanceAnnouncement{row})[0])
}

func (s *server) deleteAnnouncement(w http.ResponseWriter, r *http.Request) {
	privateAnnouncementResponse(w)
	actor, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	id, revision := r.PathValue("id"), r.Header.Get("If-Match")
	if !isUUID(id) {
		writeError(w, http.StatusNotFound, "announcement not found")
		return
	}
	if len(revision) != 38 || revision[0] != '"' || revision[37] != '"' || !isUUID(revision[1:37]) {
		writeError(w, http.StatusBadRequest, "reload the announcement before deleting it")
		return
	}
	result := s.announcementDB(r).Where("id = ? AND revision = ?", id, revision[1:37]).Delete(&store.InstanceAnnouncement{})
	if !announcementMutationResult(w, result, "delete") {
		return
	}
	log.Printf("versionlab: instance_announcement action=delete actor=%s announcement=%s", actor, id)
	w.WriteHeader(http.StatusNoContent)
}

func announcementMutationResult(w http.ResponseWriter, result *gorm.DB, action string) bool {
	if result.Error != nil {
		announcementStorageError(w, action)
		return false
	}
	if result.RowsAffected != 1 {
		writeError(w, http.StatusConflict, "This announcement changed or was removed. Reload before trying again.")
		return false
	}
	return true
}

func (s *server) announcementDB(r *http.Request) *gorm.DB {
	// GORM can interpolate values into its slow-query and failure logs.
	return s.orm.Session(&gorm.Session{Logger: logger.Discard}).WithContext(r.Context())
}

func announcementStorageError(w http.ResponseWriter, action string) {
	// Do not echo database errors: a dialect may embed authored content.
	log.Printf("versionlab: instance announcement storage failed (%s)", action)
	writeError(w, http.StatusInternalServerError, "Unable to access announcements.")
}
