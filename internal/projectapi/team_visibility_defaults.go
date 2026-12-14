package projectapi

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"

	"github.com/Open-VCS/SourceLab/internal/instance"
	"github.com/Open-VCS/SourceLab/internal/teamcreation"
	"gorm.io/gorm"
)

type teamVisibilityDefaultsAPI struct {
	server *server
	db     *gorm.DB
}

type teamVisibilityDefaultsView struct {
	Default             string `json:"default"`
	InstanceVisibility  string `json:"instance_visibility"`
	EffectiveVisibility string `json:"effective_visibility"`
}

func (a teamVisibilityDefaultsAPI) register(mux *http.ServeMux) {
	const path = "/api/v1/teams/{team_id}/visibility-defaults"
	mux.HandleFunc("GET "+path, a.handle)
	mux.HandleFunc("PUT "+path, a.handle)
}

func (a teamVisibilityDefaultsAPI) handle(w http.ResponseWriter, r *http.Request) {
	actor, ok := a.server.caller(w, r)
	if !ok {
		return
	}
	team := r.PathValue("team_id")
	if !validUUID(team) {
		writeError(w, errNotFound("team"))
		return
	}
	var input struct {
		Default string `json:"default"`
	}
	if r.Method == http.MethodPut {
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256))
		dec.DisallowUnknownFields()
		if dec.Decode(&input) != nil || !errors.Is(dec.Decode(new(any)), io.EOF) || (input.Default != "inherit" && input.Default != "public" && input.Default != "private") {
			writeError(w, errInvalidOperation("choose inherit, public or private"))
			return
		}
	}
	settings, err := instance.Policy(r.Context(), a.db, a.server.configuration)
	if err != nil {
		writeInternal(w, err)
		return
	}
	view := teamVisibilityDefaultsView{Default: "inherit", InstanceVisibility: settings.DefaultRepositoryVisibility}
	changed := false
	err = a.db.WithContext(r.Context()).Transaction(func(tx *gorm.DB) error {
		if r.Method == http.MethodPut {
			if err := teamcreation.LockTeamNamespace(tx, team); err != nil {
				return err
			}
		}
		var stored struct{ DefaultRepositoryVisibility *string }
		q := tx.Table("teams t").Select("t.default_repository_visibility").
			Joins("JOIN memberships m ON m.team_id=t.id AND m.user_id=? AND m.role='owner'", actor).
			Joins("JOIN users u ON u.id=m.user_id AND u.suspended=FALSE").Where("t.id=?", team)
		if err := q.Take(&stored).Error; err != nil {
			return err
		}
		current := stored.DefaultRepositoryVisibility
		if input.Default != "" {
			var wanted *string
			if input.Default != "inherit" {
				value := input.Default
				wanted = &value
			}
			changed = (current == nil) != (wanted == nil) || (current != nil && wanted != nil && *current != *wanted)
			if changed {
				if err := tx.Table("teams").Where("id=?", team).UpdateColumn("default_repository_visibility", wanted).Error; err != nil {
					return err
				}
			}
			current = wanted
		}
		view.EffectiveVisibility = view.InstanceVisibility
		if current != nil {
			view.EffectiveVisibility = *current
			view.Default = *current
		}
		return nil
	})
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeError(w, errPermissionDenied("only active team owners can manage visibility defaults"))
		} else {
			writeInternal(w, err)
		}
		return
	}
	if changed {
		log.Printf("sourcelab: team_audit action=change_visibility_defaults teamNamespace=%s actor=%s", team, actor)
	}
	w.Header().Set("Cache-Control", "private, no-store")
	writeJSON(w, http.StatusOK, view)
}
