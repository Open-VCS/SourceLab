package workfeed

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// A row records an explicit opt-out. No migration of existing users or
// watches is necessary, and new categories default to the existing behavior.
type notificationPreference struct {
	UserID   string `gorm:"primaryKey;size:36"`
	Category string `gorm:"primaryKey;size:24"`
}

func (notificationPreference) TableName() string { return "repository_notification_preferences" }

const (
	issueNotifications  = "issues"
	pullNotifications   = "pull_requests"
	reviewNotifications = "reviews"
)

var notificationCategories = [...]string{issueNotifications, pullNotifications, reviewNotifications}

func notificationCategory(source eventSource) string {
	switch source.kind {
	case openedIssues.kind, issueComments.kind:
		return issueNotifications
	case openedPulls.kind, mergedPulls.kind, commentedPulls.kind:
		return pullNotifications
	case reviewedPulls.kind:
		return reviewNotifications
	default:
		return ""
	}
}

func registerNotificationPreferences(mux *http.ServeMux, db *gorm.DB, signedIn func(http.ResponseWriter, *http.Request) string) {
	mux.HandleFunc("GET /api/v1/user/work/notification-preferences", func(w http.ResponseWriter, r *http.Request) {
		caller := signedIn(w, r)
		if caller == "" {
			return
		}
		enabled := make(map[string]bool, len(notificationCategories))
		for _, category := range notificationCategories {
			enabled[category] = true
		}
		var disabled []string
		if err := db.WithContext(r.Context()).Model(&notificationPreference{}).
			Where("user_id = ?", caller).Pluck("category", &disabled).Error; err != nil {
			writeError(w, http.StatusInternalServerError, "unable to load notification preferences")
			return
		}
		for _, category := range disabled {
			if _, known := enabled[category]; known {
				enabled[category] = false
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{"enabled": enabled})
	})
	mux.HandleFunc("PUT /api/v1/user/work/notification-preferences/{category}", func(w http.ResponseWriter, r *http.Request) {
		caller := signedIn(w, r)
		if caller == "" {
			return
		}
		category := r.PathValue("category")
		if category != issueNotifications && category != pullNotifications && category != reviewNotifications {
			writeError(w, http.StatusNotFound, "notification category not found")
			return
		}
		var input struct {
			Enabled *bool `json:"enabled"`
		}
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 128))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&input); err != nil || input.Enabled == nil || !errors.Is(dec.Decode(new(any)), io.EOF) {
			writeError(w, http.StatusBadRequest, "provide an enabled boolean")
			return
		}
		db := db.WithContext(r.Context())
		var err error
		if *input.Enabled {
			err = db.Where("user_id = ? AND category = ?", caller, category).Delete(&notificationPreference{}).Error
		} else {
			err = db.Clauses(clause.OnConflict{DoNothing: true}).Create(&notificationPreference{UserID: caller, Category: category}).Error
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, "unable to save notification preference")
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"enabled": *input.Enabled})
	})
}
