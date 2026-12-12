package projectapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/Open-VCS/VersionLab/internal/teamcreation"
	"gorm.io/gorm"
)

type projectTeamPolicyAPI struct {
	server *server
	db     *gorm.DB
}

const projectTeamPolicyRoute = "/api/v1/teams/{team_id}/projects/{project_id}/repository-creation-policy"

func (a projectTeamPolicyAPI) register(mux *http.ServeMux) {
	mux.HandleFunc("GET "+projectTeamPolicyRoute, a.read)
	mux.HandleFunc("PUT "+projectTeamPolicyRoute, a.update)
}

type policyTeam struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}
type policyMember struct {
	ID       string `json:"id"`
	Username string `json:"username"`
}
type teamPolicyView struct {
	AccessGroupID string         `json:"access_group_id"`
	Revision      string         `json:"revision"`
	CanChooseTeam bool           `json:"can_choose_access_group"`
	Teams         []policyTeam   `json:"access_groups"`
	Eligible      []policyMember `json:"eligible_members"`
	Allowed       []string       `json:"allowed_membership_ids"`
}

func (a projectTeamPolicyAPI) who(w http.ResponseWriter, r *http.Request) (string, string, string, bool) {
	w.Header().Set("Cache-Control", "private, no-store")
	actor, ok := a.server.caller(w, r)
	org, project := r.PathValue("team_id"), r.PathValue("project_id")
	if !ok {
		return "", "", "", false
	}
	if !validUUID(org) || !validUUID(project) {
		writeError(w, errNotFound("project not found"))
		return "", "", "", false
	}
	return actor, org, project, true
}

func (a projectTeamPolicyAPI) read(w http.ResponseWriter, r *http.Request) {
	actor, org, project, ok := a.who(w, r)
	if !ok {
		return
	}
	db := a.db.WithContext(r.Context())
	view := teamPolicyView{Teams: []policyTeam{}, Eligible: []policyMember{}, Allowed: []string{}}
	err := db.Transaction(func(tx *gorm.DB) error {
		var valid bool
		if err := tx.Raw("SELECT EXISTS(SELECT 1 FROM projects WHERE id=? AND team_id=?)", project, org).Row().Scan(&valid); err != nil {
			return err
		}
		if !valid {
			return teamcreation.ErrProjectNotFound
		}
		var policy teamcreation.Policy
		err := tx.Where("project_id=? AND team_id=?", project, org).Take(&policy).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		owner, delegate, err := teamcreation.ManagementAuthority(tx, org, actor, policy.AccessGroupID)
		if err != nil {
			return err
		}
		if !owner && !delegate {
			return teamcreation.ErrPermissions
		}
		view.AccessGroupID, view.Revision, view.CanChooseTeam = policy.AccessGroupID, policy.Revision, owner
		teams := tx.Table("access_groups").Select("id,name").Where("team_id=?", org)
		if !owner {
			teams = teams.Where("id=?", policy.AccessGroupID)
		}
		if err := teams.Order("name_key,id").Find(&view.Teams).Error; err != nil {
			return err
		}
		selected := policy.AccessGroupID
		if q := r.URL.Query().Get("access_group_id"); q != "" {
			if !validUUID(q) || (!owner && q != selected) {
				return teamcreation.ErrPermissions
			}
			selected = q
		}
		if selected != "" {
			err = tx.Table("access_group_members tm").Select("m.id,u.username").
				Joins("JOIN access_groups t ON t.id=tm.access_group_id AND t.team_id=?", org).
				Joins("JOIN memberships m ON m.id=tm.membership_id AND m.team_id=t.team_id").
				Joins("JOIN users u ON u.id=m.user_id AND u.suspended=FALSE").
				Where("t.id=? AND m.role IN ('developer','maintainer','owner')", selected).Order("u.username,m.id").Limit(500).Scan(&view.Eligible).Error
			if err != nil {
				return err
			}
		}
		if selected != "" && selected == view.AccessGroupID {
			return tx.Model(&teamcreation.AllowedCreator{}).Where("project_id=?", project).Order("membership_id").Pluck("membership_id", &view.Allowed).Error
		}
		return nil
	})
	if err != nil {
		teamError(w, teamPolicyError(err))
		return
	}
	writeJSON(w, 200, view)
}

func (a projectTeamPolicyAPI) update(w http.ResponseWriter, r *http.Request) {
	actor, org, project, ok := a.who(w, r)
	if !ok {
		return
	}
	var input struct {
		AccessGroupID string   `json:"access_group_id"`
		Revision      string   `json:"revision"`
		Allowed       []string `json:"allowed_membership_ids"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 24000))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&input) != nil || decoder.Decode(new(any)) != io.EOF || (input.AccessGroupID != "" && !validUUID(input.AccessGroupID)) || (input.Revision != "" && !validUUID(input.Revision)) || input.Allowed == nil {
		writeError(w, errInvalidOperation("invalid repository creation policy"))
		return
	}
	_, err := teamcreation.SavePolicy(a.db.WithContext(r.Context()), org, project, actor, teamcreation.Change{AccessGroupID: input.AccessGroupID, ExpectedRevision: input.Revision, Allow: input.Allowed}, time.Now())
	if err != nil {
		teamError(w, teamPolicyError(err))
		return
	}
	w.WriteHeader(204)
}

func teamPolicyError(err error) error {
	switch {
	case errors.Is(err, teamcreation.ErrProjectNotFound):
		return errNotFound("project")
	case errors.Is(err, teamcreation.ErrPermissions):
		return errPermissionDenied(err.Error())
	case errors.Is(err, teamcreation.ErrRevision):
		return errConflict(err.Error())
	case errors.Is(err, teamcreation.ErrAssignment) || errors.Is(err, teamcreation.ErrTeam):
		return errInvalidOperation(err.Error())
	default:
		return err
	}
}

func teamDeletionError(err error) error {
	if errors.Is(err, teamcreation.ErrManagedRepos) || errors.Is(err, teamcreation.ErrGovernsProject) || errors.Is(err, teamcreation.ErrCreationInProgress) {
		return errConflict(err.Error())
	}
	return err
}
