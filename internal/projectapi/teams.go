package projectapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/Open-VCS/SourceLab/internal/instance"
	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/store"
	"github.com/Open-VCS/SourceLab/internal/teamcreation"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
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
	MembershipIDs           []string `json:"membership_ids" gorm:"-"`
	RepositoryIDs           []string `json:"repository_ids" gorm:"-"`
	GovernedRepositoryCount *int64   `json:"governed_repository_count,omitempty" gorm:"-"`
}

type teamIndex struct {
	Teams        []teamResponse `json:"teams"`
	Repositories []teamRepo     `json:"repositories"`
}

type teamInput struct {
	Name              string              `json:"name"`
	Revision          string              `json:"revision"`
	OwnerMembershipID *string             `json:"owner_membership_id"`
	MembershipIDs     []string            `json:"membership_ids"`
	Repositories      []teamRepoSelection `json:"repositories"`
}

type teamAPI struct {
	server        *server
	db            *gorm.DB
	configuration *instanceconfig.Manager
}

func (a teamAPI) register(mux *http.ServeMux) {
	mux.HandleFunc("GET "+teamsRoute, a.list)
	mux.HandleFunc("POST "+teamsRoute, a.save)
	mux.HandleFunc("PUT "+teamsRoute+"/{team_id}", a.save)
	mux.HandleFunc("PATCH "+teamsRoute+"/{team_id}/name", a.renameOwned)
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

func ownedTeams(tx *gorm.DB, org, actor string) *gorm.DB {
	return tx.Model(&store.OrganisationTeam{}).Where("organisation_id=?", org).
		Where("owner_membership_id IN (SELECT m.id FROM memberships m JOIN users u ON u.id=m.user_id AND u.suspended=FALSE WHERE m.organisation_id=? AND m.user_id=?)", org, actor)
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
		index := tx.Model(&store.OrganisationTeam{}).Where("organisation_id=?", org)
		ownedOnly := r.URL.Query().Get("ownership") == "owned"
		if ownedOnly {
			index = ownedTeams(tx, org, actor)
		} else {
			if err := teamOwner(tx, actor, org); err != nil {
				return err
			}
			if err := teamRepositories(tx, org).Select("r.id, r.slug, p.slug AS project, r.team_grant_generation AS generation").
				Order("p.slug, r.slug, r.id").Find(&out.Repositories).Error; err != nil {
				return err
			}
		}
		if err := index.Order("name_key, id").Find(&out.Teams).Error; err != nil {
			return err
		}
		if ownedOnly {
			// The owner-only view doesn't disclose other organisation teams,
			// the member roster, or the repository grant inventory.
			for i := range out.Teams {
				out.Teams[i].MembershipIDs, out.Teams[i].RepositoryIDs = []string{}, []string{}
			}
			return nil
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
		var counts []struct {
			TeamID string
			Count  int64
		}
		if err := tx.Model(&teamcreation.Lineage{}).Where("organisation_id=?", org).Select("team_id,COUNT(*) AS count").Group("team_id").Scan(&counts).Error; err != nil {
			return err
		}
		for i := range out.Teams {
			count := int64(0)
			out.Teams[i].GovernedRepositoryCount = &count
		}
		for _, row := range counts {
			if team := byID[row.TeamID]; team != nil {
				*team.GovernedRepositoryCount = row.Count
			}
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
	if err := validateTeamName(body.Name); err != nil {
		return err
	}
	if body.OwnerMembershipID != nil && !validUUID(*body.OwnerMembershipID) {
		return errInvalidOperation("choose a current organisation membership as team owner")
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

func validateTeamName(name string) error {
	if len(name) == 0 || len(name) > 80 || len(strings.ToLower(name)) > 80 || strings.ContainsFunc(name, unicode.IsControl) {
		return errInvalidOperation("team name must be 1 to 80 bytes and contain no control characters")
	}
	return nil
}

func validateChangedTeamName(name, current string) error {
	if name != current && strings.ContainsFunc(name, unicode.IsSpace) {
		return errInvalidOperation("team names must not contain whitespace")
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
		var current store.OrganisationTeam
		if create {
			allowed, err := instance.CanCreate(r.Context(), tx, a.configuration, instanceconfig.AllowUserTeamCreationKey, actor)
			if err != nil {
				return err
			}
			if !allowed {
				return errPermissionDenied("only instance administrators can create teams on this instance")
			}
			if input.OwnerMembershipID != nil {
				return errInvalidOperation("the creating member becomes the team owner")
			}
			var member membershipRow
			if err := tx.Select("id").Where("organisation_id=? AND user_id=?", org, actor).Take(&member).Error; err != nil {
				return err
			}
			out.OwnerMembershipID, out.CreatorUserID = &member.ID, &actor
			if !slices.Contains(input.MembershipIDs, member.ID) {
				input.MembershipIDs = append(input.MembershipIDs, member.ID)
			}
		} else {
			err := tx.Where("id=? AND organisation_id=? AND revision=?", id, org, input.Revision).Take(&current).Error
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return errConflict("team changed or was removed; reload before saving")
			}
			if err != nil {
				return err
			}
			out.OwnerMembershipID, out.CreatorUserID = current.OwnerMembershipID, current.CreatorUserID
			if input.OwnerMembershipID != nil {
				out.OwnerMembershipID = input.OwnerMembershipID
			}
		}
		if err := validateChangedTeamName(input.Name, current.Name); err != nil {
			return err
		}
		if len(input.MembershipIDs) == 0 || len(input.MembershipIDs) > 500 {
			return errInvalidOperation("teams must have between 1 and 500 members")
		}
		if out.OwnerMembershipID != nil {
			if !slices.Contains(input.MembershipIDs, *out.OwnerMembershipID) {
				return errConflict("keep the team owner as a member or transfer ownership first")
			}
			ownerAccount := tx.Table("users u").Select("u.id").
				Joins("JOIN memberships m ON m.user_id=u.id").
				Where("m.id=? AND m.organisation_id=? AND u.suspended=FALSE", *out.OwnerMembershipID, org)
			if tx.Dialector.Name() != "sqlite" {
				ownerAccount = ownerAccount.Clauses(clause.Locking{Strength: "UPDATE"})
			}
			var activeOwner struct{ ID string }
			if err := ownerAccount.Take(&activeOwner).Error; errors.Is(err, gorm.ErrRecordNotFound) {
				return errConflict("the team owner must be an active member of this organisation")
			} else if err != nil {
				return err
			}
		}
		if create {
			if err := tx.Create(&out.OrganisationTeam).Error; err != nil {
				return err
			}
		} else {
			result := tx.Model(&store.OrganisationTeam{}).Where("id=? AND organisation_id=? AND revision=?", id, org, input.Revision).
				Updates(map[string]any{"name": out.Name, "name_key": out.NameKey, "revision": out.Revision, "owner_membership_id": out.OwnerMembershipID})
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
		if err := teamcreation.PruneOnTeamChange(tx, id); err != nil {
			return err
		}
		var count int64
		if err := tx.Model(&teamcreation.Lineage{}).Where("organisation_id=? AND team_id=?", org, id).Count(&count).Error; err != nil {
			return err
		}
		out.GovernedRepositoryCount = &count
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

// Team ownership on its own permits only renaming that team. Access
// grants and runner administration still require organisation ownership.
func (a teamAPI) renameOwned(w http.ResponseWriter, r *http.Request) {
	actor, org, ok := a.authorize(w, r)
	if !ok {
		return
	}
	var input struct {
		Name     string `json:"name"`
		Revision string `json:"revision"`
	}
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	d.DisallowUnknownFields()
	if d.Decode(&input) != nil || d.Decode(new(any)) != io.EOF {
		teamError(w, errBadRequest("invalid team rename request"))
		return
	}
	if err := validateTeamName(input.Name); err != nil {
		teamError(w, err)
		return
	}
	if !validUUID(input.Revision) {
		teamError(w, errInvalidOperation("a current team revision is required when editing"))
		return
	}
	var out teamResponse
	id := r.PathValue("team_id")
	err := a.db.WithContext(r.Context()).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("UPDATE organisations SET id=id WHERE id=?", org).Error; err != nil {
			return err
		}
		err := ownedTeams(tx, org, actor).Where("id=?", id).Take(&out.OrganisationTeam).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return errPermissionDenied("only this team's owner can rename it")
		}
		if err != nil {
			return err
		}
		if out.Revision != input.Revision {
			return errConflict("team changed or was removed; reload before saving")
		}
		if err := validateChangedTeamName(input.Name, out.Name); err != nil {
			return err
		}
		out.Name, out.NameKey, out.Revision = input.Name, strings.ToLower(input.Name), newUUID()
		return tx.Model(&store.OrganisationTeam{}).Where("id=?", id).
			Updates(map[string]any{"name": out.Name, "name_key": out.NameKey, "revision": out.Revision}).Error
	})
	if err != nil {
		teamError(w, err)
		return
	}
	out.MembershipIDs, out.RepositoryIDs = []string{}, []string{}
	writeJSON(w, http.StatusOK, out)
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
		if err := teamcreation.BlockDeletion(tx, teamcreation.Scope{OrganisationID: org, TeamID: id}, time.Now()); err != nil {
			return teamDeletionError(err)
		}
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
