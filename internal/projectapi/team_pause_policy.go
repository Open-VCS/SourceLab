package projectapi

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/teamcreation"
	"gorm.io/gorm"
)

type teamPauseAPI struct {
	server *server
	db     *gorm.DB
}

type teamPauseSetting struct {
	path, column, viewSuffix, label, auditAction string
	instancePaused                               func() bool
	sharedOnly                                   bool
}

func (a teamPauseAPI) register(handleFunc func(string, func(http.ResponseWriter, *http.Request))) {
	settings := []teamPauseSetting{
		{"issue-intake", "pause_new_issues", "intake", "issue intake", "change_issue_intake",
			func() bool { return a.server.configuration.NewIssueRestriction() != "" }, false},
		{"mirroring-policy", "pause_managed_mirrors", "mirroring", "mirroring", "change_mirroring_policy",
			func() bool { return instanceconfig.ManagedMirrorsPaused(a.server.configuration) }, false},
		{"deletion-policy", "pause_managed_deletion", "deletion", "repository deletion", "change_deletion_policy",
			func() bool { return !a.server.configuration.AllowManagedRepositoryDeletion() }, true},
	}
	for _, setting := range settings {
		path := "/api/v1/teams/{team_id}/" + setting.path
		handle := func(w http.ResponseWriter, r *http.Request) { a.handle(w, r, setting) }
		handleFunc("GET "+path, handle)
		handleFunc("PUT "+path, handle)
	}
}

func (a teamPauseAPI) handle(w http.ResponseWriter, r *http.Request, setting teamPauseSetting) {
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
	configured, instance, effective := "inherit", "open", "open"
	if setting.instancePaused() {
		instance, effective = "paused", "paused"
	}
	changed := false
	applicable := true
	err := a.db.WithContext(r.Context()).Transaction(func(tx *gorm.DB) error {
		if r.Method == http.MethodPut {
			if err := teamcreation.LockTeamNamespace(tx, team); err != nil {
				return err
			}
		}
		var stored struct{ Paused, Shared bool }
		q := tx.Table("teams").
			Joins("JOIN memberships m ON m.team_id=teams.id AND m.user_id=? AND m.role='owner'", actor).
			Joins("JOIN users u ON u.id=m.user_id AND u.suspended=FALSE").Where("teams.id=?", team)
		columns := "teams." + setting.column + " AS paused"
		if setting.sharedOnly {
			q = q.Select(columns+", CASE WHEN "+teamcreation.SharedNamespacePredicate+" THEN TRUE ELSE FALSE END AS shared", teamcreation.SharedNamespaceArguments()...)
		} else {
			q = q.Select(columns)
		}
		if err := q.Take(&stored).Error; err != nil {
			return err
		}
		if setting.sharedOnly && !stored.Shared {
			applicable = false
			if r.Method == http.MethodPut {
				return errInvalidOperation("repository deletion policy applies only to shared Teams")
			}
			return nil
		}
		current := stored.Paused
		if input.Default != "" {
			wanted := input.Default == "paused"
			changed = current != wanted
			if changed {
				if err := tx.Table("teams").Where("id=?", team).UpdateColumn(setting.column, wanted).Error; err != nil {
					return err
				}
			}
			current = wanted
		}
		if current {
			configured, effective = "paused", "paused"
		}
		return nil
	})
	if err != nil {
		var invalid *apiError
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeError(w, errPermissionDenied("only active team owners can manage "+setting.label+" policy"))
		} else if errors.As(err, &invalid) {
			writeError(w, invalid)
		} else {
			writeInternal(w, err)
		}
		return
	}
	if changed {
		log.Printf("sourcelab: team_audit action=%s teamNamespace=%s actor=%s", setting.auditAction, team, actor)
	}
	w.Header().Set("Cache-Control", "private, no-store")
	view := map[string]any{
		"policy": configured, "instance_" + setting.viewSuffix: instance, "effective_" + setting.viewSuffix: effective,
	}
	if setting.sharedOnly {
		view["applicable"] = applicable
	}
	writeJSON(w, http.StatusOK, view)
}
