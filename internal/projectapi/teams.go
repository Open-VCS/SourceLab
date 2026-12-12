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

const teamsRoute = "/api/v1/teams/{team_id}/access-groups"

// teamRepo is a persistence projection used by team queries. It must not be
// serialized directly; teamRepositoryView carries the wire representation.
type teamRepo struct {
	ID         string `gorm:"column:id"`
	Slug       string `gorm:"column:slug"`
	Project    string `gorm:"column:project"`
	Generation int64  `gorm:"column:generation"`
}

type teamRepositoryView struct {
	ID         string `json:"id"`
	Slug       string `json:"slug"`
	Project    string `json:"project"`
	Generation int64  `json:"generation"`
}

type teamRepoSelection struct {
	ID         string `json:"id"`
	Generation int64  `json:"generation"`
}

// teamResponse is the HTTP representation of an access group. It is
// deliberately separate from store.AccessGroup so that persistence changes
// cannot alter the wire contract.
type teamResponse struct {
	ID                      string   `json:"id"`
	Name                    string   `json:"name"`
	OwnerMembershipID       *string  `json:"owner_membership_id"`
	CreatorUserID           *string  `json:"creator_user_id"`
	Revision                string   `json:"revision"`
	MembershipIDs           []string `json:"membership_ids"`
	RepositoryIDs           []string `json:"repository_ids"`
	GovernedRepositoryCount *int64   `json:"governed_repository_count,omitempty"`
}

func teamResponseFrom(group store.AccessGroup) teamResponse {
	return teamResponse{
		ID: group.ID, Name: group.Name, OwnerMembershipID: group.OwnerMembershipID,
		CreatorUserID: group.CreatorUserID, Revision: group.Revision,
		MembershipIDs: []string{}, RepositoryIDs: []string{},
	}
}

type teamIndex struct {
	Teams        []teamResponse       `json:"access_groups"`
	Repositories []teamRepositoryView `json:"repositories"`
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
	mux.HandleFunc("PUT "+teamsRoute+"/{access_group_id}", a.save)
	mux.HandleFunc("PATCH "+teamsRoute+"/{access_group_id}/name", a.renameOwned)
	mux.HandleFunc("DELETE "+teamsRoute+"/{access_group_id}", a.remove)
}

func (a teamAPI) authorize(w http.ResponseWriter, r *http.Request) (string, string, bool) {
	actor, ok := a.server.caller(w, r)
	org := r.PathValue("team_id")
	if !ok {
		return "", "", false
	}
	if !validUUID(org) || (r.PathValue("access_group_id") != "" && !validUUID(r.PathValue("access_group_id"))) {
		writeError(w, errInvalidOperation("invalid team or access group ID"))
		return "", "", false
	}
	return actor, org, true
}

func teamOwner(db *gorm.DB, actor, org string) error {
	var count int64
	err := db.Table("memberships m").
		Joins("JOIN teams o ON o.id=m.team_id").
		Joins("JOIN users u ON u.id=m.user_id AND u.suspended=FALSE").
		Where("m.user_id=? AND m.team_id=? AND m.role='owner'", actor, org).
		Count(&count).Error
	if err == nil && count == 0 {
		return errPermissionDenied("only team owners can manage access groups")
	}
	return err
}

func ownedTeams(tx *gorm.DB, org, actor string) *gorm.DB {
	return tx.Model(&store.AccessGroup{}).Where("team_id=?", org).
		Where("owner_membership_id IN (SELECT m.id FROM memberships m JOIN users u ON u.id=m.user_id AND u.suspended=FALSE WHERE m.team_id=? AND m.user_id=?)", org, actor)
}

func teamRepositories(db *gorm.DB, org string) *gorm.DB {
	return db.Table("repositories r").Joins("JOIN projects p ON p.id=r.project_id").
		Where("p.team_id=? AND r.archived=FALSE AND r.provisioning_state='active'", org)
}

func (a teamAPI) list(w http.ResponseWriter, r *http.Request) {
	actor, org, ok := a.authorize(w, r)
	if !ok {
		return
	}
	out := teamIndex{Teams: []teamResponse{}, Repositories: []teamRepositoryView{}}
	err := a.db.WithContext(r.Context()).Transaction(func(tx *gorm.DB) error {
		index := tx.Model(&store.AccessGroup{}).Where("team_id=?", org)
		ownedOnly := r.URL.Query().Get("ownership") == "owned"
		if ownedOnly {
			index = ownedTeams(tx, org, actor)
		} else {
			if err := teamOwner(tx, actor, org); err != nil {
				return err
			}
			var repoRows []teamRepo
			if err := teamRepositories(tx, org).Select("r.id, r.slug, p.slug AS project, r.access_group_grant_generation AS generation").
				Order("p.slug, r.slug, r.id").Find(&repoRows).Error; err != nil {
				return err
			}
			out.Repositories = make([]teamRepositoryView, len(repoRows))
			for i, repo := range repoRows {
				out.Repositories[i] = teamRepositoryView(repo)
			}
		}
		var groups []store.AccessGroup
		if err := index.Order("name_key, id").Find(&groups).Error; err != nil {
			return err
		}
		out.Teams = make([]teamResponse, len(groups))
		for i, group := range groups {
			out.Teams[i] = teamResponseFrom(group)
		}
		if ownedOnly {
			// The owner-only view doesn't disclose other teamNamespace teams,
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
		type memberLink struct{ AccessGroupID, MembershipID string }
		var members []memberLink
		if err := tx.Table("access_group_members tm").Select("tm.access_group_id, tm.membership_id").
			Joins("JOIN access_groups t ON t.id=tm.access_group_id").
			Joins("JOIN memberships m ON m.id=tm.membership_id AND m.team_id=t.team_id").
			Joins("JOIN users u ON u.id=m.user_id").
			Where("t.team_id=?", org).Order("tm.membership_id").Find(&members).Error; err != nil {
			return err
		}
		var repositories []store.AccessGroupRepository
		if err := tx.Table("access_group_repositories tr").Select("tr.*").
			Joins("JOIN access_groups t ON t.id=tr.access_group_id").
			Where("t.team_id=?", org).Order("tr.repository_id").Find(&repositories).Error; err != nil {
			return err
		}
		byID := make(map[string]*teamResponse, len(out.Teams))
		for i := range out.Teams {
			team := &out.Teams[i]
			team.MembershipIDs, team.RepositoryIDs = []string{}, []string{}
			byID[team.ID] = team
		}
		var counts []struct {
			AccessGroupID string
			Count         int64
		}
		if err := tx.Model(&teamcreation.Lineage{}).Where("team_id=?", org).Select("access_group_id,COUNT(*) AS count").Group("access_group_id").Scan(&counts).Error; err != nil {
			return err
		}
		for i := range out.Teams {
			count := int64(0)
			out.Teams[i].GovernedRepositoryCount = &count
		}
		for _, row := range counts {
			if team := byID[row.AccessGroupID]; team != nil {
				*team.GovernedRepositoryCount = row.Count
			}
		}
		for _, member := range members {
			if team := byID[member.AccessGroupID]; team != nil {
				team.MembershipIDs = append(team.MembershipIDs, member.MembershipID)
			}
		}
		for _, repo := range repositories {
			gen, current := generation[repo.RepositoryID]
			if team := byID[repo.AccessGroupID]; team != nil && current && gen == repo.Generation {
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
		return errInvalidOperation("choose a current team membership as access group owner")
	}
	if len(body.MembershipIDs) > 500 || len(body.Repositories) > 500 {
		return errInvalidOperation("choose at most 500 members and 500 repositories per team")
	}
	seen := map[string]bool{}
	for _, id := range body.MembershipIDs {
		if !validUUID(id) || seen[id] {
			return errInvalidOperation("choose distinct valid team memberships")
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

// An team-row write serializes team mutations and teamNamespace deletion.
// Rechecking the owner in this transaction keeps the guard with the mutation.
func (a teamAPI) mutate(ctx context.Context, actor, org string, run func(*gorm.DB) error) error {
	return a.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("UPDATE teams SET id=id WHERE id=?", org).Error; err != nil {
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
	id := r.PathValue("access_group_id")
	create := id == ""
	if create {
		id = newUUID()
	}
	if (!create && !validUUID(input.Revision)) || (create && input.Revision != "") {
		teamError(w, errInvalidOperation("a current team revision is required when editing"))
		return
	}
	group := store.AccessGroup{ID: id, TeamID: org, Name: input.Name, NameKey: strings.ToLower(input.Name), Revision: newUUID()}
	out := teamResponseFrom(group)
	err := a.mutate(r.Context(), actor, org, func(tx *gorm.DB) error {
		var current store.AccessGroup
		if create {
			allowed, err := instance.CanCreate(r.Context(), tx, a.configuration, instanceconfig.AllowUserAccessGroupCreationKey, actor)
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
			if err := tx.Select("id").Where("team_id=? AND user_id=?", org, actor).Take(&member).Error; err != nil {
				return err
			}
			out.OwnerMembershipID, out.CreatorUserID = &member.ID, &actor
			group.OwnerMembershipID, group.CreatorUserID = out.OwnerMembershipID, out.CreatorUserID
			if !slices.Contains(input.MembershipIDs, member.ID) {
				input.MembershipIDs = append(input.MembershipIDs, member.ID)
			}
		} else {
			err := tx.Where("id=? AND team_id=? AND revision=?", id, org, input.Revision).Take(&current).Error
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
				Where("m.id=? AND m.team_id=? AND u.suspended=FALSE", *out.OwnerMembershipID, org)
			if tx.Dialector.Name() != "sqlite" {
				ownerAccount = ownerAccount.Clauses(clause.Locking{Strength: "UPDATE"})
			}
			var activeOwner struct{ ID string }
			if err := ownerAccount.Take(&activeOwner).Error; errors.Is(err, gorm.ErrRecordNotFound) {
				return errConflict("the access group owner must be an active member of this team")
			} else if err != nil {
				return err
			}
		}
		if create {
			if err := tx.Create(&group).Error; err != nil {
				return err
			}
		} else {
			result := tx.Model(&store.AccessGroup{}).Where("id=? AND team_id=? AND revision=?", id, org, input.Revision).
				Updates(map[string]any{"name": out.Name, "name_key": strings.ToLower(out.Name), "revision": out.Revision, "owner_membership_id": out.OwnerMembershipID})
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return errConflict("team changed or was removed; reload before saving")
			}
		}
		// The teamNamespace write lock and team revision check above serialize
		// reassignments. Carry epochs forward only for links still selected
		// at the same repository lifecycle generation. An unlink commits
		// without a row to carry forward on a subsequent relink.
		prior := make(map[string]store.AccessGroupRepository)
		if !create {
			var links []store.AccessGroupRepository
			if err := tx.Where("access_group_id=?", id).Find(&links).Error; err != nil {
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
			// An insert guarded by current teamNamespace membership cannot grant
			// write to a user solely by submitting a known account identifier.
			result := tx.Exec(`INSERT INTO access_group_members (access_group_id,membership_id)
				SELECT ?, m.id FROM memberships m JOIN users u ON u.id=m.user_id AND u.suspended=FALSE
				WHERE m.id=? AND m.team_id=?`, id, member, org)
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return errConflict("a selected member is no longer active in this team; reload and try again")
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
			result := tx.Exec(`INSERT INTO access_group_repositories (access_group_id,repository_id,generation,assignment_epoch)
				SELECT ?,r.id,r.access_group_grant_generation,? FROM repositories r JOIN projects p ON p.id=r.project_id
				WHERE r.id=? AND p.team_id=? AND r.archived=FALSE AND r.provisioning_state='active'
				AND r.access_group_grant_generation=?`, id, epoch, repo.ID, org, repo.Generation)
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return errConflict("a selected repository changed or is not active in this team; reload and try again")
			}
			out.RepositoryIDs = append(out.RepositoryIDs, repo.ID)
		}
		if err := teamcreation.PruneOnTeamChange(tx, id); err != nil {
			return err
		}
		var count int64
		if err := tx.Model(&teamcreation.Lineage{}).Where("team_id=? AND access_group_id=?", org, id).Count(&count).Error; err != nil {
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
// grants and runner administration still require teamNamespace ownership.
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
	var group store.AccessGroup
	id := r.PathValue("access_group_id")
	err := a.db.WithContext(r.Context()).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("UPDATE teams SET id=id WHERE id=?", org).Error; err != nil {
			return err
		}
		err := ownedTeams(tx, org, actor).Where("id=?", id).Take(&group).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return errPermissionDenied("only this team's owner can rename it")
		}
		if err != nil {
			return err
		}
		if group.Revision != input.Revision {
			return errConflict("team changed or was removed; reload before saving")
		}
		if err := validateChangedTeamName(input.Name, group.Name); err != nil {
			return err
		}
		group.Name, group.NameKey, group.Revision = input.Name, strings.ToLower(input.Name), newUUID()
		return tx.Model(&store.AccessGroup{}).Where("id=?", id).
			Updates(map[string]any{"name": group.Name, "name_key": group.NameKey, "revision": group.Revision}).Error
	})
	if err != nil {
		teamError(w, err)
		return
	}
	out := teamResponseFrom(group)
	out.MembershipIDs, out.RepositoryIDs = []string{}, []string{}
	writeJSON(w, http.StatusOK, out)
}

func deleteTeamLinks(tx *gorm.DB, id string) error {
	if err := tx.Where("access_group_id=?", id).Delete(&store.AccessGroupMember{}).Error; err != nil {
		return err
	}
	return tx.Where("access_group_id=?", id).Delete(&store.AccessGroupRepository{}).Error
}

func (a teamAPI) remove(w http.ResponseWriter, r *http.Request) {
	actor, org, ok := a.authorize(w, r)
	if !ok {
		return
	}
	id, revision := r.PathValue("access_group_id"), r.URL.Query().Get("revision")
	if !validUUID(revision) {
		teamError(w, errInvalidOperation("a current team revision is required"))
		return
	}
	err := a.mutate(r.Context(), actor, org, func(tx *gorm.DB) error {
		if err := teamcreation.BlockDeletion(tx, teamcreation.Scope{TeamID: org, AccessGroupID: id}, time.Now()); err != nil {
			return teamDeletionError(err)
		}
		result := tx.Where("id=? AND team_id=? AND revision=?", id, org, revision).Delete(&store.AccessGroup{})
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
		log.Printf("sourcelab: access groups storage operation: %v", err)
		writeError(w, errInternal("could not update or load teams"))
	}
}
