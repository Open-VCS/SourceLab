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
	RequirePrivate      bool   `json:"require_private,omitempty"`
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
		Default        *string `json:"default"`
		RequirePrivate *bool   `json:"require_private"`
	}
	if r.Method == http.MethodPut {
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256))
		dec.DisallowUnknownFields()
		if dec.Decode(&input) != nil || !errors.Is(dec.Decode(new(any)), io.EOF) ||
			(input.Default == nil && input.RequirePrivate == nil) ||
			(input.Default != nil && *input.Default != "inherit" && *input.Default != "public" && *input.Default != "private") {
			writeError(w, errInvalidOperation("choose a valid repository visibility default or privacy restriction"))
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
		var stored teamcreation.RepositoryVisibility
		q := tx.Table("teams t").Select("t.default_repository_visibility", "t.require_private_repositories").
			Joins("JOIN memberships m ON m.team_id=t.id AND m.user_id=? AND m.role='owner'", actor).
			Joins("JOIN users u ON u.id=m.user_id AND u.suspended=FALSE").Where("t.id=?", team)
		if err := q.Take(&stored).Error; err != nil {
			return err
		}
		updates := make(map[string]any, 2)
		if input.Default != nil {
			var wanted *string
			if *input.Default != "inherit" {
				wanted = input.Default
			}
			current := stored.DefaultRepositoryVisibility
			if (current == nil) != (wanted == nil) || (current != nil && wanted != nil && *current != *wanted) {
				updates["default_repository_visibility"] = wanted
			}
			stored.DefaultRepositoryVisibility = wanted
		}
		if input.RequirePrivate != nil && stored.RequirePrivateRepositories != *input.RequirePrivate {
			stored.RequirePrivateRepositories = *input.RequirePrivate
			updates["require_private_repositories"] = stored.RequirePrivateRepositories
		}
		changed = len(updates) > 0
		if changed {
			if err := tx.Table("teams").Where("id=?", team).Updates(updates).Error; err != nil {
				return err
			}
		}
		view.RequirePrivate = stored.RequirePrivateRepositories
		view.EffectiveVisibility = stored.EffectiveDefault(view.InstanceVisibility)
		if stored.DefaultRepositoryVisibility != nil {
			view.Default = *stored.DefaultRepositoryVisibility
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
