package projectapi

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"

	"github.com/Open-VCS/SourceLab/internal/teamcreation"
	"gorm.io/gorm"
)

type teamIssueDefaultsAPI struct {
	server *server
	db     *gorm.DB
}

type teamIssueDefaultsView struct {
	Default          string `json:"default"`
	InstanceEnabled  bool   `json:"instance_enabled"`
	EffectiveEnabled bool   `json:"effective_enabled"`
}

func (a teamIssueDefaultsAPI) register(mux *http.ServeMux) {
	const path = "/api/v1/teams/{team_id}/issue-defaults"
	mux.HandleFunc("GET "+path, a.handle)
	mux.HandleFunc("PUT "+path, a.handle)
}

func (a teamIssueDefaultsAPI) handle(w http.ResponseWriter, r *http.Request) {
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
		if dec.Decode(&input) != nil || !errors.Is(dec.Decode(new(any)), io.EOF) || (input.Default != "inherit" && input.Default != "enabled" && input.Default != "disabled") {
			writeError(w, errInvalidOperation("choose inherit, enabled or disabled"))
			return
		}
	}
	view := teamIssueDefaultsView{Default: "inherit", InstanceEnabled: a.server.configuration.DefaultRepositoryIssuesEnabled()}
	changed := false
	err := a.db.WithContext(r.Context()).Transaction(func(tx *gorm.DB) error {
		if r.Method == http.MethodPut {
			if err := teamcreation.LockTeamNamespace(tx, team); err != nil {
				return err
			}
		}
		var stored struct{ DefaultRepositoryIssuesEnabled *bool }
		q := tx.Table("teams t").Select("t.default_repository_issues_enabled").
			Joins("JOIN memberships m ON m.team_id=t.id AND m.user_id=? AND m.role='owner'", actor).
			Joins("JOIN users u ON u.id=m.user_id AND u.suspended=FALSE").Where("t.id=?", team)
		if err := q.Take(&stored).Error; err != nil {
			return err
		}
		current := stored.DefaultRepositoryIssuesEnabled
		if input.Default != "" {
			var wanted *bool
			if input.Default != "inherit" {
				value := input.Default == "enabled"
				wanted = &value
			}
			changed = (current == nil) != (wanted == nil) || (current != nil && wanted != nil && *current != *wanted)
			if changed {
				if err := tx.Table("teams").Where("id=?", team).UpdateColumn("default_repository_issues_enabled", wanted).Error; err != nil {
					return err
				}
			}
			current = wanted
		}
		view.EffectiveEnabled = view.InstanceEnabled
		if current != nil {
			view.EffectiveEnabled = *current
			if *current {
				view.Default = "enabled"
			} else {
				view.Default = "disabled"
			}
		}
		return nil
	})
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeError(w, errPermissionDenied("only active team owners can manage issue defaults"))
		} else {
			writeInternal(w, err)
		}
		return
	}
	if changed {
		log.Printf("sourcelab: team_audit action=change_issue_defaults teamNamespace=%s actor=%s", team, actor)
	}
	writeJSON(w, http.StatusOK, view)
}
