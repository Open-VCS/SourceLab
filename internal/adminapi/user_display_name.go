package adminapi

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"

	"github.com/Open-VCS/VersionLab/internal/store"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func (s *server) updateUserDisplayName(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	actorID, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	id, err := uuid.Parse(r.PathValue("user_id"))
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, "invalid user ID")
		return
	}
	var input struct {
		DisplayName *string `json:"display_name"`
	}
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	d.DisallowUnknownFields()
	if err := d.Decode(&input); err != nil || input.DisplayName == nil || !errors.Is(d.Decode(new(any)), io.EOF) {
		writeError(w, http.StatusBadRequest, "expected a display name")
		return
	}
	name, valid := store.NormaliseProfileDisplayName(*input.DisplayName)
	if !valid {
		writeError(w, http.StatusUnprocessableEntity, "display name must be at most 80 characters on one line")
		return
	}
	err = s.orm.WithContext(r.Context()).Transaction(func(tx *gorm.DB) error {
		// Confirm the exact account, not a username that can be reassigned.
		var account adminUserRow
		if err := tx.Select("id").Where("id=?", id.String()).Take(&account).Error; errors.Is(err, gorm.ErrRecordNotFound) {
			return errUserNotFound
		} else if err != nil {
			return err
		}
		profile := store.PersonalProfile{UserID: account.ID, DisplayName: name}
		return tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "user_id"}},
			DoUpdates: clause.AssignmentColumns([]string{"display_name"}),
		}).Omit("Owner").Create(&profile).Error
	})
	if err != nil {
		s.writeUserError(w, err)
		return
	}
	log.Printf("versionlab: instance_admin_audit actor=%s action=update_user_display_name target=%s", actorID, id.String())
	w.WriteHeader(http.StatusNoContent)
}
