package adminapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"unicode"

	"github.com/Open-VCS/SourceLab/internal/store"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

type adminTeam struct {
	ID                string  `json:"id"`
	Name              string  `json:"name"`
	Revision          string  `json:"revision"`
	TeamID            string  `json:"team_id"`
	TeamNamespace     string  `json:"team"`
	TeamSlug          string  `json:"team_slug"`
	OwnerMembershipID *string `json:"owner_membership_id"`
	OwnerUsername     *string `json:"owner_username"`
	OwnerActive       bool    `json:"owner_active"`
	MemberCount       int     `json:"member_count"`
	ActiveMemberCount int     `json:"active_member_count"`
	RepositoryCount   int     `json:"repository_count"`
}

type adminTeamMember struct {
	MembershipID string `json:"membership_id"`
	Username     string `json:"username"`
}

// adminTeamRow mirrors the instance team index projection. It is a persistence
// type and never crosses the HTTP boundary directly.
type adminTeamRow struct {
	ID                string  `gorm:"column:id"`
	Name              string  `gorm:"column:name"`
	Revision          string  `gorm:"column:revision"`
	TeamID            string  `gorm:"column:team_id"`
	TeamNamespace     string  `gorm:"column:team_namespace"`
	TeamSlug          string  `gorm:"column:team_slug"`
	OwnerMembershipID *string `gorm:"column:owner_membership_id"`
	OwnerUsername     *string `gorm:"column:owner_username"`
	OwnerActive       bool    `gorm:"column:owner_active"`
	MemberCount       int     `gorm:"column:member_count"`
	ActiveMemberCount int     `gorm:"column:active_member_count"`
	RepositoryCount   int     `gorm:"column:repository_count"`
}

func adminTeamFromRow(row adminTeamRow) adminTeam {
	return adminTeam{
		ID:                row.ID,
		Name:              row.Name,
		Revision:          row.Revision,
		TeamID:            row.TeamID,
		TeamNamespace:     row.TeamNamespace,
		TeamSlug:          row.TeamSlug,
		OwnerMembershipID: row.OwnerMembershipID,
		OwnerUsername:     row.OwnerUsername,
		OwnerActive:       row.OwnerActive,
		MemberCount:       row.MemberCount,
		ActiveMemberCount: row.ActiveMemberCount,
		RepositoryCount:   row.RepositoryCount,
	}
}

// adminTeamMemberRow mirrors the active owner projection. It is a persistence
// type and never crosses the HTTP boundary directly.
type adminTeamMemberRow struct {
	MembershipID string `gorm:"column:membership_id"`
	Username     string `gorm:"column:username"`
}

const adminTeamPage = 25
const adminTeamsPath = "/api/v1/admin/access-groups"

func (s *server) registerInstanceTeams(mux *http.ServeMux) {
	mux.HandleFunc("GET "+adminTeamsPath, s.listInstanceTeams)
	mux.HandleFunc("GET "+adminTeamsPath+"/{access_group_id}/history", s.instanceAccessGroupHistory)
	mux.HandleFunc("GET "+adminTeamsPath+"/{access_group_id}/owners", s.instanceTeamOwnerOptions)
	mux.HandleFunc("PATCH "+adminTeamsPath+"/{access_group_id}", s.updateInstanceTeam)
}

func instanceTeamIndex(db *gorm.DB) *gorm.DB {
	return db.Table("access_groups t").
		Joins("JOIN teams o ON o.id=t.team_id").
		Joins("LEFT JOIN access_group_members om ON om.access_group_id=t.id AND om.membership_id=t.owner_membership_id").
		Joins("LEFT JOIN memberships m ON m.id=om.membership_id AND m.team_id=o.id").
		Joins("LEFT JOIN users u ON u.id=m.user_id").
		Select(`t.id,t.name,t.revision,o.id AS team_id,o.name AS team_namespace,o.slug AS team_slug,
 t.owner_membership_id,u.username AS owner_username,CASE WHEN u.id IS NOT NULL AND u.suspended=FALSE THEN TRUE ELSE FALSE END AS owner_active,
 (SELECT COUNT(*) FROM access_group_members tm JOIN memberships mm ON mm.id=tm.membership_id AND mm.team_id=o.id WHERE tm.access_group_id=t.id) AS member_count,
 (SELECT COUNT(*) FROM access_group_members tm JOIN memberships mm ON mm.id=tm.membership_id AND mm.team_id=o.id JOIN users uu ON uu.id=mm.user_id AND uu.suspended=FALSE WHERE tm.access_group_id=t.id) AS active_member_count,
 (SELECT COUNT(*) FROM access_group_repositories tr JOIN repositories rr ON rr.id=tr.repository_id AND rr.archived=FALSE AND rr.provisioning_state='active' AND rr.access_group_grant_generation=tr.generation JOIN projects p ON p.id=rr.project_id AND p.team_id=o.id WHERE tr.access_group_id=t.id) AS repository_count`)
}

func (s *server) listInstanceTeams(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	after := r.URL.Query().Get("after")
	search := strings.TrimSpace(r.URL.Query().Get("q"))
	if (after != "" && !isUUID(after)) || len(search) > 128 {
		writeError(w, 400, "invalid team search or page cursor")
		return
	}
	query := instanceTeamIndex(s.orm.WithContext(r.Context())).Order("t.id").Limit(adminTeamPage + 1)
	if after != "" {
		query = query.Where("t.id>?", after)
	}
	if search != "" {
		value := "%" + strings.NewReplacer("!", "!!", "%", "!%", "_", "!_").Replace(strings.ToLower(search)) + "%"
		query = query.Where("(LOWER(t.name) LIKE ? ESCAPE '!' OR LOWER(o.name) LIKE ? ESCAPE '!' OR LOWER(o.slug) LIKE ? ESCAPE '!' OR LOWER(u.username) LIKE ? ESCAPE '!')", value, value, value, value)
	}
	rows := []adminTeamRow{}
	if err := query.Scan(&rows).Error; err != nil {
		writeInternal(w, err)
		return
	}
	var next *string
	if len(rows) > adminTeamPage {
		rows = rows[:adminTeamPage]
		next = &rows[adminTeamPage-1].ID
	}
	items := make([]adminTeam, 0, len(rows))
	for _, row := range rows {
		items = append(items, adminTeamFromRow(row))
	}
	writeJSON(w, 200, map[string]any{"items": items, "next_after": next})
}

func activeTeamOwners(db *gorm.DB, id, org string) *gorm.DB {
	return db.Table("access_group_members tm").Joins("JOIN memberships m ON m.id=tm.membership_id").
		Joins("JOIN users u ON u.id=m.user_id AND u.suspended=FALSE").
		Where("tm.access_group_id=? AND m.team_id=?", id, org).Select("m.id AS membership_id,u.username")
}

func (s *server) instanceTeamOwnerOptions(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	id := r.PathValue("access_group_id")
	if !isUUID(id) {
		writeError(w, 404, "team not found")
		return
	}
	db := s.orm.WithContext(r.Context())
	var team store.AccessGroup
	err := db.Where("id=?", id).Take(&team).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		writeError(w, 404, "team not found")
		return
	}
	if err != nil {
		writeInternal(w, err)
		return
	}
	rows := []adminTeamMemberRow{}
	if err = activeTeamOwners(db, id, team.TeamID).Order("u.username,m.id").Limit(500).Scan(&rows).Error; err != nil {
		writeInternal(w, err)
		return
	}
	members := make([]adminTeamMember, 0, len(rows))
	for _, row := range rows {
		members = append(members, adminTeamMember{MembershipID: row.MembershipID, Username: row.Username})
	}
	writeJSON(w, 200, map[string]any{"items": members, "revision": team.Revision})
}

var (
	errAdminTeamMissing   = errors.New("team not found")
	errAdminTeamStale     = errors.New("team changed; reload before saving")
	errAdminTeamOwner     = errors.New("select an active existing member of this team")
	errAdminTeamAuthority = errors.New("administrator access required")
)

func (s *server) updateInstanceTeam(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	actor, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	id := r.PathValue("access_group_id")
	if !isUUID(id) {
		writeError(w, 404, "team not found")
		return
	}
	var input struct {
		Revision string  `json:"revision"`
		Name     *string `json:"name"`
		Owner    *string `json:"owner_membership_id"`
	}
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048))
	d.DisallowUnknownFields()
	if d.Decode(&input) != nil || d.Decode(new(any)) != io.EOF || !isUUID(input.Revision) || (input.Name == nil) == (input.Owner == nil) {
		writeError(w, 400, "provide the current revision and exactly one team change")
		return
	}
	if input.Name != nil && (len(*input.Name) == 0 || len(*input.Name) > 80 || len(strings.ToLower(*input.Name)) > 80 || strings.ContainsFunc(*input.Name, func(c rune) bool { return unicode.IsControl(c) || unicode.IsSpace(c) })) {
		writeError(w, 422, "team name must contain 1 to 80 bytes with no whitespace or control characters")
		return
	}
	if input.Owner != nil && !isUUID(*input.Owner) {
		writeError(w, 422, errAdminTeamOwner.Error())
		return
	}
	db := s.orm.WithContext(r.Context()).Session(&gorm.Session{Logger: logger.Discard})
	var out adminTeamRow
	err := db.Transaction(func(tx *gorm.DB) error {
		var team store.AccessGroup
		if err := tx.Where("id=?", id).Take(&team).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return errAdminTeamMissing
			}
			return err
		}
		// Shared team-row fence: serializes org owners, membership
		// removal and admin changes on the same team.
		if err := tx.Exec("UPDATE teams SET id=id WHERE id=?", team.TeamID).Error; err != nil {
			return err
		}
		current := tx.Where("id=? AND team_id=?", id, team.TeamID)
		if tx.Dialector.Name() != "sqlite" {
			current = current.Clauses(clause.Locking{Strength: "UPDATE"})
		}
		if err := current.Take(&team).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return errAdminTeamMissing
			}
			return err
		}
		if team.Revision != input.Revision {
			return errAdminTeamStale
		}
		auth := tx.Select("id,is_admin,suspended").Where("id=?", actor)
		if tx.Dialector.Name() != "sqlite" {
			auth = auth.Clauses(clause.Locking{Strength: "UPDATE"})
		}
		var admin adminUserRow
		if err := auth.Take(&admin).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return errAdminTeamAuthority
			}
			return err
		}
		if !admin.IsAdmin || admin.Suspended {
			return errAdminTeamAuthority
		}
		changes := map[string]any{}
		audit := store.AdminTeamAudit{ID: uuid.NewString(), ActorID: actor, AccessGroupID: id, TeamID: team.TeamID, OccurredAt: formatTimestamp(s.now())}
		if input.Name != nil && *input.Name != team.Name {
			audit.Action = "rename"
			changes["name"], changes["name_key"] = *input.Name, strings.ToLower(*input.Name)
		}
		if input.Owner != nil && (team.OwnerMembershipID == nil || *input.Owner != *team.OwnerMembershipID) {
			candidates := activeTeamOwners(tx, id, team.TeamID).Where("m.id=?", *input.Owner)
			if tx.Dialector.Name() != "sqlite" {
				candidates = candidates.Clauses(clause.Locking{Strength: "UPDATE"})
			}
			var candidate adminTeamMemberRow
			if err := candidates.Take(&candidate).Error; err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) {
					return errAdminTeamOwner
				}
				return err
			}
			audit.Action = "transfer_owner"
			if team.OwnerMembershipID != nil {
				audit.PreviousOwner = *team.OwnerMembershipID
			} else {
				audit.Action = "repair_owner"
			}
			audit.NextOwner = *input.Owner
			changes["owner_membership_id"] = *input.Owner
		}
		if len(changes) > 0 {
			changes["revision"] = uuid.NewString()
			res := tx.Model(&store.AccessGroup{}).Where("id=? AND team_id=? AND revision=?", id, team.TeamID, input.Revision).Updates(changes)
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != 1 {
				return errAdminTeamStale
			}
			if err := tx.Create(&audit).Error; err != nil {
				return err
			}
		}
		return instanceTeamIndex(tx).Where("t.id=?", id).Take(&out).Error
	})
	switch {
	case errors.Is(err, errAdminTeamMissing):
		writeError(w, 404, err.Error())
	case errors.Is(err, errAdminTeamAuthority):
		writeError(w, 403, err.Error())
	case errors.Is(err, errAdminTeamStale) || errors.Is(err, errAdminTeamOwner):
		writeError(w, 409, err.Error())
	case err != nil && isUniqueViolation(err):
		writeError(w, 409, "an access group in this team already uses that name")
	case err != nil:
		writeInternal(w, errors.New("instance team transaction failed"))
	default:
		writeJSON(w, 200, adminTeamFromRow(out))
	}
}
