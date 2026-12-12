package adminapi

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"strings"

	"github.com/Open-VCS/VersionLab/internal/issuelabel"
	"github.com/Open-VCS/VersionLab/internal/store"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const defaultLabelsRoute = "/api/v1/admin/default-labels"

var (
	errLabelAuthority = errors.New("active administrator access required")
	errLabelLimit     = errors.New("the instance can have at most 100 default labels")
)

type defaultLabelResponse struct {
	ID string `json:"id"`
	issuelabel.Definition
}

func defaultLabelView(row store.DefaultLabel) defaultLabelResponse {
	return defaultLabelResponse{ID: row.ID, Definition: issuelabel.Definition{
		Name: row.Name, Color: row.Color, Description: row.Description,
	}}
}

func (s *server) registerDefaultLabels(mux *http.ServeMux) {
	mux.HandleFunc("GET "+defaultLabelsRoute, s.listDefaultLabels)
	mux.HandleFunc("POST "+defaultLabelsRoute, s.writeDefaultLabel)
	mux.HandleFunc("PUT "+defaultLabelsRoute+"/{label_id}", s.writeDefaultLabel)
	mux.HandleFunc("DELETE "+defaultLabelsRoute+"/{label_id}", s.writeDefaultLabel)
}

func (s *server) listDefaultLabels(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	var labels []store.DefaultLabel
	if err := s.orm.WithContext(r.Context()).Order("name_key, id").Find(&labels).Error; err != nil {
		writeInternal(w, err)
		return
	}
	out := make([]defaultLabelResponse, 0, len(labels))
	for _, label := range labels {
		out = append(out, defaultLabelView(label))
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *server) writeDefaultLabel(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	actor, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	id := r.PathValue("label_id")
	if r.Method == http.MethodPost {
		id = uuid.NewString()
	} else if !isUUID(id) {
		writeError(w, http.StatusUnprocessableEntity, "invalid default label ID")
		return
	}
	label := store.DefaultLabel{ID: id}
	if r.Method != http.MethodDelete {
		var input issuelabel.Definition
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&input) != nil || !errors.Is(decoder.Decode(new(any)), io.EOF) {
			writeError(w, http.StatusBadRequest, "invalid default label")
			return
		}
		d, err := input.Normalize()
		if err != nil {
			writeError(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
		label.Name, label.NameKey = d.Name, strings.ToLower(d.Name)
		label.Color, label.Description = issuelabel.NormalizeColor(d.Color), d.Description
	}
	err := s.orm.WithContext(r.Context()).Session(&gorm.Session{Logger: logger.Discard}).Transaction(func(tx *gorm.DB) error {
		// Use the same lock as account demotions and suspensions. This also
		// serializes catalogue writers so the size bound is not advisory.
		if err := store.LockInstanceAdminLifecycle(tx); err != nil {
			return err
		}
		var account adminUserRow
		err := tx.Select("id").Where("id=? AND is_admin=TRUE AND suspended=FALSE", actor).Take(&account).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return errLabelAuthority
		}
		if err != nil {
			return err
		}
		if r.Method == http.MethodPost {
			var count int64
			if err := tx.Model(&store.DefaultLabel{}).Count(&count).Error; err != nil {
				return err
			}
			if count >= store.MaxDefaultLabels {
				return errLabelLimit
			}
			return tx.Create(&label).Error
		}
		var existing store.DefaultLabel
		if err := tx.Select("id").Take(&existing, "id=?", id).Error; err != nil {
			return err
		}
		if r.Method == http.MethodDelete {
			return tx.Delete(&existing).Error
		}
		return tx.Model(&label).Select("name", "name_key", "color", "description").Updates(label).Error
	})
	switch {
	case errors.Is(err, errLabelAuthority):
		writeError(w, http.StatusForbidden, err.Error())
	case errors.Is(err, errLabelLimit):
		writeError(w, http.StatusUnprocessableEntity, err.Error())
	case errors.Is(err, gorm.ErrRecordNotFound):
		writeError(w, http.StatusNotFound, "default label not found")
	case errors.Is(err, gorm.ErrDuplicatedKey):
		writeError(w, http.StatusConflict, "a default label with this name already exists")
	case err != nil:
		log.Print("versionlab: default label write failed")
		writeError(w, http.StatusInternalServerError, "could not save the default label")
	default:
		log.Printf("versionlab: instance_admin_audit actor=%s action=default_label_%s target=%s", actor, strings.ToLower(r.Method), id)
		switch r.Method {
		case http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		case http.MethodPost:
			writeJSON(w, http.StatusCreated, defaultLabelView(label))
		default:
			writeJSON(w, http.StatusOK, defaultLabelView(label))
		}
	}
}
