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

type teamIssueIntakeAPI struct {
	server *server
	db     *gorm.DB
}

type teamIssueIntakeView struct {
	Default         string `json:"policy"`
	InstanceIntake  string `json:"instance_intake"`
	EffectiveIntake string `json:"effective_intake"`
}

func (a teamIssueIntakeAPI) register(mux *http.ServeMux) {
	const path = "/api/v1/teams/{team_id}/issue-intake"
	mux.HandleFunc("GET "+path, a.handle)
	mux.HandleFunc("PUT "+path, a.handle)
}

func (a teamIssueIntakeAPI) handle(w http.ResponseWriter, r *http.Request) {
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
		Default string `json:"policy"`
	}
	if r.Method == http.MethodPut {
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256))
		dec.DisallowUnknownFields()
		if dec.Decode(&input) != nil || !errors.Is(dec.Decode(new(any)), io.EOF) || (input.Default != "inherit" && input.Default != "paused") {
			writeError(w, errInvalidOperation("choose inherit or paused"))
			return
		}
	}
	view := teamIssueIntakeView{Default: "inherit", InstanceIntake: "open"}
	if a.server.configuration.NewIssueRestriction() != "" {
		view.InstanceIntake = "paused"
	}
	changed := false
	err := a.db.WithContext(r.Context()).Transaction(func(tx *gorm.DB) error {
		if r.Method == http.MethodPut {
			if err := teamcreation.LockTeamNamespace(tx, team); err != nil {
				return err
			}
		}
		var stored struct{ PauseNewIssues bool }
		q := tx.Table("teams t").Select("t.pause_new_issues").
			Joins("JOIN memberships m ON m.team_id=t.id AND m.user_id=? AND m.role='owner'", actor).
			Joins("JOIN users u ON u.id=m.user_id AND u.suspended=FALSE").Where("t.id=?", team)
		if err := q.Take(&stored).Error; err != nil {
			return err
		}
		current := stored.PauseNewIssues
		if input.Default != "" {
			wanted := input.Default == "paused"
			changed = current != wanted
			if changed {
				if err := tx.Table("teams").Where("id=?", team).UpdateColumn("pause_new_issues", wanted).Error; err != nil {
					return err
				}
			}
			current = wanted
		}
		view.EffectiveIntake = view.InstanceIntake
		if current {
			view.Default = "paused"
			view.EffectiveIntake = "paused"
		}
		return nil
	})
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeError(w, errPermissionDenied("only active team owners can manage issue intake policy"))
		} else {
			writeInternal(w, err)
		}
		return
	}
	if changed {
		log.Printf("sourcelab: team_audit action=change_issue_intake teamNamespace=%s actor=%s", team, actor)
	}
	w.Header().Set("Cache-Control", "private, no-store")
	writeJSON(w, http.StatusOK, view)
}
