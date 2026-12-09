package projectapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"sort"
	"strings"
	"unicode"

	"github.com/Open-VCS/SourceLab/internal/store"
	"gorm.io/gorm"
)

const teamsRoute = "/api/v1/organisations/{org_id}/teams"

type teamRepo struct {
	ID         string `json:"id" gorm:"column:id"`
	Slug       string `json:"slug" gorm:"column:slug"`
	Project    string `json:"project" gorm:"column:project"`
	Generation int64  `json:"generation" gorm:"column:generation"`
}

type teamRepoSelection struct {
	ID         string `json:"id"`
	Generation int64  `json:"generation"`
}

type teamResponse struct {
	store.OrganisationTeam
	MembershipIDs []string `json:"membership_ids" gorm:"-"`
	RepositoryIDs []string `json:"repository_ids" gorm:"-"`
}

type teamIndex struct {
	Teams        []teamResponse `json:"teams"`
	Repositories []teamRepo     `json:"repositories"`
}

type teamInput struct {
	Name          string              `json:"name"`
	Revision      string              `json:"revision"`
	MembershipIDs []string            `json:"membership_ids"`
	Repositories  []teamRepoSelection `json:"repositories"`
}

type teamAPI struct {
	server *server
	db     *gorm.DB
}

func (a teamAPI) register(mux *http.ServeMux) {
	mux.HandleFunc("GET "+teamsRoute, a.list)
	mux.HandleFunc("POST "+teamsRoute, a.save)
	mux.HandleFunc("PUT "+teamsRoute+"/{team_id}", a.save)
	mux.HandleFunc("DELETE "+teamsRoute+"/{team_id}", a.remove)
}

func (a teamAPI) authorize(w http.ResponseWriter, r *http.Request) (string, string, bool) {
	actor, ok := a.server.caller(w, r)
	org := r.PathValue("org_id")
	if !ok {
		return "", "", false
	}
	if !validUUID(org) || (r.PathValue("team_id") != "" && !validUUID(r.PathValue("team_id"))) {
		writeError(w, errInvalidOperation("invalid organisation or team ID"))
		return "", "", false
	}
	return actor, org, true
}

func teamOwner(db *gorm.DB, actor, org string) error {
	var count int64
	err := db.Table("memberships m").
		Joins("JOIN organisations o ON o.id=m.organisation_id").
		Joins("JOIN users u ON u.id=m.user_id AND u.suspended=FALSE").
		Where("m.user_id=? AND m.organisation_id=? AND m.role='owner'", actor, org).
		Count(&count).Error
	if err == nil && count == 0 {
		return errPermissionDenied("only organisation owners can manage teams")
	}
	return err
}

func teamRepositories(db *gorm.DB, org string) *gorm.DB {
	return db.Table("repositories r").Joins("JOIN projects p ON p.id=r.project_id").
		Where("p.organisation_id=? AND r.archived=FALSE AND r.provisioning_state='active'", org)
}

func (a teamAPI) list(w http.ResponseWriter, r *http.Request) {
	actor, org, ok := a.authorize(w, r)
	if !ok {
		return
	}
	out := teamIndex{Teams: []teamResponse{}, Repositories: []teamRepo{}}
	err := a.db.WithContext(r.Context()).Transaction(func(tx *gorm.DB) error {
		if err := teamOwner(tx, actor, org); err != nil {
			return err
		}
		if err := teamRepositories(tx, org).Select("r.id, r.slug, p.slug AS project, r.team_grant_generation AS generation").
			Order("p.slug, r.slug, r.id").Find(&out.Repositories).Error; err != nil {
			return err
		}
		if err := tx.Model(&store.OrganisationTeam{}).Where("organisation_id=?", org).Order("name_key, id").Find(&out.Teams).Error; err != nil {
			return err
		}
		generation := make(map[string]int64, len(out.Repositories))
		for _, repo := range out.Repositories {
			generation[repo.ID] = repo.Generation
		}
		type memberLink struct{ TeamID, MembershipID string }
		var members []memberLink
		if err := tx.Table("organisation_team_members tm").Select("tm.team_id, tm.membership_id").
			Joins("JOIN organisation_teams t ON t.id=tm.team_id").
			Joins("JOIN memberships m ON m.id=tm.membership_id AND m.organisation_id=t.organisation_id").
			Joins("JOIN users u ON u.id=m.user_id").
			Where("t.organisation_id=?", org).Order("tm.membership_id").Find(&members).Error; err != nil {
			return err
		}
		var repositories []store.OrganisationTeamRepository
		if err := tx.Table("organisation_team_repositories tr").Select("tr.*").
			Joins("JOIN organisation_teams t ON t.id=tr.team_id").
			Where("t.organisation_id=?", org).Order("tr.repository_id").Find(&repositories).Error; err != nil {
			return err
		}
		byID := make(map[string]*teamResponse, len(out.Teams))
		for i := range out.Teams {
			team := &out.Teams[i]
			team.MembershipIDs, team.RepositoryIDs = []string{}, []string{}
			byID[team.ID] = team
		}
		for _, member := range members {
			if team := byID[member.TeamID]; team != nil {
				team.MembershipIDs = append(team.MembershipIDs, member.MembershipID)
			}
		}
		for _, repo := range repositories {
			gen, current := generation[repo.RepositoryID]
			if team := byID[repo.TeamID]; team != nil && current && gen == repo.Generation {
				team.RepositoryIDs = append(team.RepositoryIDs, repo.RepositoryID)
			}
		}
		return nil
	})
	if err != nil {
		teamError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func decodeTeam(w http.ResponseWriter, r *http.Request, body *teamInput) error {
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 128<<10))
	d.DisallowUnknownFields()
	if d.Decode(body) != nil || d.Decode(new(any)) != io.EOF {
		return errBadRequest("invalid team request")
	}
	body.Name = strings.TrimSpace(body.Name)
	if len(body.Name) == 0 || len(body.Name) > 80 || len(strings.ToLower(body.Name)) > 80 || strings.ContainsFunc(body.Name, unicode.IsControl) {
		return errInvalidOperation("team name must be 1 to 80 bytes and contain no control characters")
	}
	if len(body.MembershipIDs) > 500 || len(body.Repositories) > 500 {
		return errInvalidOperation("choose at most 500 members and 500 repositories per team")
	}
	seen := map[string]bool{}
	for _, id := range body.MembershipIDs {
		if !validUUID(id) || seen[id] {
			return errInvalidOperation("choose distinct valid organisation memberships")
		}
		seen[id] = true
	}
	clear(seen)
	for _, repo := range body.Repositories {
		if !validUUID(repo.ID) || repo.Generation < 0 || seen[repo.ID] {
			return errInvalidOperation("choose distinct valid repositories")
		}
		seen[repo.ID] = true
	}
	return nil
}

// An organisation-row write serializes team mutations and organisation deletion.
// Rechecking the owner in this transaction keeps the guard with the mutation.
func (a teamAPI) mutate(ctx context.Context, actor, org string, run func(*gorm.DB) error) error {
	return a.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("UPDATE organisations SET id=id WHERE id=?", org).Error; err != nil {
			return err
		}
		if err := teamOwner(tx, actor, org); err != nil {
			return err
		}
		return run(tx)
	})
}

func (a teamAPI) save(w http.ResponseWriter, r *http.Request) {
	actor, org, ok := a.authorize(w, r)
	if !ok {
		return
	}
	var input teamInput
	if err := decodeTeam(w, r, &input); err != nil {
		teamError(w, err)
		return
	}
	id := r.PathValue("team_id")
	create := id == ""
	if create {
		id = newUUID()
	}
	if (!create && !validUUID(input.Revision)) || (create && input.Revision != "") {
		teamError(w, errInvalidOperation("a current team revision is required when editing"))
		return
	}
	out := teamResponse{OrganisationTeam: store.OrganisationTeam{
		ID: id, OrganisationID: org, Name: input.Name, NameKey: strings.ToLower(input.Name), Revision: newUUID(),
	}, MembershipIDs: []string{}, RepositoryIDs: []string{}}
	err := a.mutate(r.Context(), actor, org, func(tx *gorm.DB) error {
		if create {
			if err := tx.Create(&out.OrganisationTeam).Error; err != nil {
				return err
			}
		} else {
			result := tx.Model(&store.OrganisationTeam{}).Where("id=? AND organisation_id=? AND revision=?", id, org, input.Revision).
				Updates(map[string]any{"name": out.Name, "name_key": out.NameKey, "revision": out.Revision})
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return errConflict("team changed or was removed; reload before saving")
			}
		}
		// The organisation write lock and team revision check above serialize
		// reassignments. Carry epochs forward only for links still selected
		// at the same repository lifecycle generation. An unlink commits
		// without a row to carry forward on a subsequent relink.
		prior := make(map[string]store.OrganisationTeamRepository)
		if !create {
			var links []store.OrganisationTeamRepository
			if err := tx.Where("team_id=?", id).Find(&links).Error; err != nil {
				return err
			}
			for _, link := range links {
				prior[link.RepositoryID] = link
			}
			if err := deleteTeamLinks(tx, id); err != nil {
				return err
			}
		}
		sort.Strings(input.MembershipIDs)
		sort.Slice(input.Repositories, func(i, j int) bool { return input.Repositories[i].ID < input.Repositories[j].ID })
		for _, member := range input.MembershipIDs {
			// An insert guarded by current organisation membership cannot grant
			// write to a user solely by submitting a known account identifier.
			result := tx.Exec(`INSERT INTO organisation_team_members (team_id,membership_id)
				SELECT ?, m.id FROM memberships m JOIN users u ON u.id=m.user_id AND u.suspended=FALSE
				WHERE m.id=? AND m.organisation_id=?`, id, member, org)
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return errConflict("a selected member is no longer active in this organisation; reload and try again")
			}
			out.MembershipIDs = append(out.MembershipIDs, member)
		}
		for _, repo := range input.Repositories {
			epoch := ""
			if link, retained := prior[repo.ID]; retained && link.Generation == repo.Generation {
				epoch = link.AssignmentEpoch
			} else {
				epoch = newUUID()
			}
			result := tx.Exec(`INSERT INTO organisation_team_repositories (team_id,repository_id,generation,assignment_epoch)
				SELECT ?,r.id,r.team_grant_generation,? FROM repositories r JOIN projects p ON p.id=r.project_id
				WHERE r.id=? AND p.organisation_id=? AND r.archived=FALSE AND r.provisioning_state='active'
				AND r.team_grant_generation=?`, id, epoch, repo.ID, org, repo.Generation)
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return errConflict("a selected repository changed or is not active in this organisation; reload and try again")
			}
			out.RepositoryIDs = append(out.RepositoryIDs, repo.ID)
		}
		return nil
	})
	if err != nil {
		teamError(w, err)
		return
	}
	status := http.StatusOK
	if create {
		status = http.StatusCreated
	}
	writeJSON(w, status, out)
}

func deleteTeamLinks(tx *gorm.DB, id string) error {
	if err := tx.Where("team_id=?", id).Delete(&store.OrganisationTeamMember{}).Error; err != nil {
		return err
	}
	return tx.Where("team_id=?", id).Delete(&store.OrganisationTeamRepository{}).Error
}

func (a teamAPI) remove(w http.ResponseWriter, r *http.Request) {
	actor, org, ok := a.authorize(w, r)
	if !ok {
		return
	}
	id, revision := r.PathValue("team_id"), r.URL.Query().Get("revision")
	if !validUUID(revision) {
		teamError(w, errInvalidOperation("a current team revision is required"))
		return
	}
	err := a.mutate(r.Context(), actor, org, func(tx *gorm.DB) error {
		result := tx.Where("id=? AND organisation_id=? AND revision=?", id, org, revision).Delete(&store.OrganisationTeam{})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return errConflict("team changed or was removed; reload before deleting")
		}
		return deleteTeamLinks(tx, id)
	})
	if err != nil {
		teamError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func teamError(w http.ResponseWriter, err error) {
	var api *apiError
	switch {
	case errors.As(err, &api):
		writeError(w, api)
	case errors.Is(err, gorm.ErrDuplicatedKey):
		writeError(w, errConflict("this team name is already in use"))
	default:
		log.Printf("sourcelab: organisation teams storage operation: %v", err)
		writeError(w, errInternal("could not update or load teams"))
	}
}
