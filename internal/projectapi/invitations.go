package projectapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode"

	"github.com/Open-VCS/SourceLab/internal/store"
	"gorm.io/gorm"
)

const (
	orgInvitations      = "/api/v1/teams/{team_id}/invitations"
	receivedInvitations = "/api/v1/user/team-invitations"
	invitationLifetime  = 7 * 24 * time.Hour
	invitationCap       = 100
)

type invitationAPI struct {
	server *server
	store  *sqlStore
}

type invitationInput struct {
	Username            string `json:"username"`
	Role                role   `json:"role"`
	AccessGroupID       string `json:"access_group_id"`
	AccessGroupRevision string `json:"access_group_revision"`
}

type invitationResponse struct {
	ID              string `json:"id"`
	TeamID          string `json:"team_id"`
	TeamName        string `json:"team_name"`
	Recipient       string `json:"recipient"`
	Inviter         string `json:"inviter"`
	Role            string `json:"role"`
	AccessGroupName string `json:"access_group_name"`
	AccessGroupID   string `json:"access_group_id"`
	ExpiresAt       int64  `json:"expires_at"`
}

func (a invitationAPI) register(mux *http.ServeMux) {
	mux.HandleFunc("GET "+orgInvitations, a.listOutgoing)
	mux.HandleFunc("POST "+orgInvitations, a.create)
	mux.HandleFunc("DELETE "+orgInvitations+"/{invitation_id}", a.revoke)
	mux.HandleFunc("GET "+receivedInvitations, a.listIncoming)
	mux.HandleFunc("POST "+receivedInvitations+"/{invitation_id}/accept", a.accept)
	mux.HandleFunc("DELETE "+receivedInvitations+"/{invitation_id}", a.decline)
}

func (a invitationAPI) list(db *gorm.DB, onlyIncoming bool, id string, now int64) ([]invitationResponse, error) {
	q := db.Table("team_invitations i").
		Select("i.id, i.team_id, o.name AS team_name, recipient.username AS recipient, inviter.username AS inviter, i.role, i.access_group_id, COALESCE(t.name, '') AS access_group_name, i.expires_at").
		Joins("JOIN teams o ON o.id=i.team_id").
		Joins("JOIN users recipient ON recipient.id=i.recipient_id").
		Joins("JOIN memberships sender ON sender.id=i.inviter_membership_id AND sender.team_id=i.team_id").
		Joins("JOIN users inviter ON inviter.id=sender.user_id").
		Joins("LEFT JOIN access_groups t ON t.id=i.access_group_id AND t.team_id=i.team_id").
		Where("i.expires_at>?", now)
	if onlyIncoming {
		q = q.Where("i.recipient_id=? AND recipient.suspended=FALSE AND inviter.suspended=FALSE AND sender.role='owner'", id)
	} else {
		q = q.Where("i.team_id=?", id)
	}
	out := make([]invitationResponse, 0)
	err := q.Order("i.expires_at DESC, i.id ASC").Limit(invitationCap).Find(&out).Error
	return out, err
}

func (a invitationAPI) listIncoming(w http.ResponseWriter, r *http.Request) {
	actor, ok := a.server.caller(w, r)
	if !ok {
		return
	}
	items, err := a.list(a.store.orm.WithContext(r.Context()), true, actor, nowUTC().Unix())
	if !writeTeamNamespaceError(w, err) {
		writeJSON(w, http.StatusOK, items)
	}
}

func (a invitationAPI) listOutgoing(w http.ResponseWriter, r *http.Request) {
	actor, org, ok := (teamAPI{server: a.server, db: a.store.orm}).authorize(w, r)
	if !ok {
		return
	}
	db := a.store.orm.WithContext(r.Context())
	var items []invitationResponse
	err := db.Transaction(func(tx *gorm.DB) error {
		if err := teamOwner(tx, actor, org); err != nil {
			return err
		}
		var err error
		items, err = a.list(tx, false, org, nowUTC().Unix())
		return err
	})
	if !writeTeamNamespaceError(w, err) {
		writeJSON(w, http.StatusOK, items)
	}
}

func (a invitationAPI) create(w http.ResponseWriter, r *http.Request) {
	actor, org, ok := (teamAPI{server: a.server, db: a.store.orm}).authorize(w, r)
	if !ok {
		return
	}
	var input invitationInput
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&input) != nil || decoder.Decode(new(any)) != io.EOF {
		writeError(w, errBadRequest("invalid team invitation"))
		return
	}
	input.Username = strings.TrimSpace(input.Username)
	if !validName(input.Username) || strings.ContainsFunc(input.Username, unicode.IsControl) ||
		input.Role == roleOwner || input.Role == "" ||
		(input.AccessGroupID == "") != (input.AccessGroupRevision == "") ||
		(input.AccessGroupID != "" && (!validUUID(input.AccessGroupID) || !validUUID(input.AccessGroupRevision))) {
		writeError(w, errInvalidOperation("choose an active username, a non-owner role, and a current team when inviting to a team"))
		return
	}
	ctx := r.Context()
	err := a.server.teamNamespaceWrite(ctx, org, actor, permissionManageMemberships, "only a team owner can invite members",
		func(raw dataStore, current *membership) error {
			tx := raw.(*sqlStore)
			now := nowUTC()
			recipient, _, err := tx.FindActiveAccount(ctx, "", input.Username)
			if errors.Is(err, errStoreNotFound) {
				return errNotFound("active account")
			}
			if err != nil {
				return err
			}
			if recipient == actor {
				return errInvalidOperation("you cannot invite yourself")
			}
			invite := store.TeamInvitation{ID: newUUID(), TeamID: org, RecipientID: recipient, InviterMembershipID: current.ID,
				Role: string(input.Role), AccessGroupID: input.AccessGroupID, ExpiresAt: now.Add(invitationLifetime).Unix()}
			already, err := tx.FindMembershipByOrgAndUser(ctx, org, recipient)
			if err == nil {
				if input.AccessGroupID == "" {
					return errConflict("this account is already in the team; choose an access group to invite them to")
				}
				invite.ExistingMembershipID = already.ID
				invite.Role = ""
			} else if !errors.Is(err, errStoreNotFound) {
				return err
			}
			if input.AccessGroupID != "" {
				team, scope, err := invitationTeam(tx.orm, org, input.AccessGroupID)
				if err != nil {
					return err
				}
				if team.Revision != input.AccessGroupRevision {
					return errConflict("the selected team changed; refresh before inviting")
				}
				invite.AccessGroupScope = scope
				if err := ensureCanJoinTeam(tx.orm, input.AccessGroupID, invite.ExistingMembershipID); err != nil {
					return err
				}
			}
			if err := tx.orm.Where("team_id=? AND expires_at<=?", org, now.Unix()).Delete(&store.TeamInvitation{}).Error; err != nil {
				return err
			}
			var count int64
			if err := tx.orm.Model(&store.TeamInvitation{}).Where("team_id=?", org).Count(&count).Error; err != nil {
				return err
			}
			if count >= invitationCap {
				return errConflict("this team already has 100 pending invitations")
			}
			err = tx.orm.Create(&invite).Error
			if errors.Is(err, gorm.ErrDuplicatedKey) {
				return errConflict("this account already has a pending invitation")
			}
			return err
		})
	if !writeTeamNamespaceError(w, err) {
		w.WriteHeader(http.StatusNoContent)
	}
}

// The pin covers the live team repository grants, not other roster changes.
// This lets several invitees join the same unchanged repository scope.
func invitationTeam(db *gorm.DB, org, id string) (store.AccessGroup, string, error) {
	var team store.AccessGroup
	if err := db.Where("id=? AND team_id=?", id, org).Take(&team).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return team, "", errConflict("the selected team is no longer available")
		}
		return team, "", err
	}
	var rows []teamRepo
	if err := teamRepositories(db, org).
		Joins("JOIN access_group_repositories g ON g.repository_id=r.id AND g.generation=r.access_group_grant_generation").
		Where("g.access_group_id=?", id).Select("r.id, g.generation").Order("r.id ASC").Limit(501).Find(&rows).Error; err != nil {
		return team, "", err
	}
	if len(rows) > 500 {
		return team, "", errConflict("the selected team has too many repository grants")
	}
	h := sha256.New()
	for _, row := range rows {
		_, _ = fmt.Fprintf(h, "%s:%d\n", row.ID, row.Generation)
	}
	return team, hex.EncodeToString(h.Sum(nil)), nil
}

func ensureCanJoinTeam(tx *gorm.DB, team, member string) error {
	if member == "" {
		return nil
	}
	var n int64
	if err := tx.Model(&store.AccessGroupMember{}).Where("access_group_id=? AND membership_id=?", team, member).Count(&n).Error; err != nil {
		return err
	}
	if n != 0 {
		return errConflict("this account is already on the selected team")
	}
	return nil
}

func (a invitationAPI) revoke(w http.ResponseWriter, r *http.Request) {
	actor, org, ok := (teamAPI{server: a.server, db: a.store.orm}).authorize(w, r)
	if !ok {
		return
	}
	id := r.PathValue("invitation_id")
	if !validUUID(id) {
		writeError(w, errNotFound("invitation"))
		return
	}
	err := a.server.teamNamespaceWrite(r.Context(), org, actor, permissionManageMemberships, "only a team owner can revoke invitations",
		func(raw dataStore, _ *membership) error {
			return deleteInvitation(raw.(*sqlStore).orm, id, "team_id", org)
		})
	if !writeTeamNamespaceError(w, err) {
		w.WriteHeader(http.StatusNoContent)
	}
}

func (a invitationAPI) decline(w http.ResponseWriter, r *http.Request) {
	actor, ok := a.server.caller(w, r)
	if !ok {
		return
	}
	id := r.PathValue("invitation_id")
	if !validUUID(id) {
		writeError(w, errNotFound("invitation"))
		return
	}
	// Acceptance reads then claims the same pending row inside its
	// teamNamespace transaction. A decline cannot succeed after that claim.
	err := deleteInvitation(a.store.orm.WithContext(r.Context()), id, "recipient_id", actor)
	if !writeTeamNamespaceError(w, err) {
		w.WriteHeader(http.StatusNoContent)
	}
}

func deleteInvitation(tx *gorm.DB, id, column, owner string) error {
	result := tx.Where("id=? AND "+column+"=?", id, owner).Delete(&store.TeamInvitation{})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return errNotFound("invitation")
	}
	return nil
}

func (a invitationAPI) accept(w http.ResponseWriter, r *http.Request) {
	actor, ok := a.server.caller(w, r)
	if !ok {
		return
	}
	id := r.PathValue("invitation_id")
	if !validUUID(id) {
		writeError(w, errNotFound("invitation"))
		return
	}
	ctx := r.Context()
	var invite store.TeamInvitation
	err := a.store.orm.WithContext(ctx).Select("team_id").Where("id=? AND recipient_id=?", id, actor).Take(&invite).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		err = errNotFound("invitation")
	}
	if err == nil {
		err = a.store.TeamNamespaceTransaction(ctx, invite.TeamID, func(raw dataStore) error {
			return acceptInvitation(ctx, raw.(*sqlStore), id, actor)
		})
	}
	if !writeTeamNamespaceError(w, err) {
		w.WriteHeader(http.StatusNoContent)
	}
}

func acceptInvitation(ctx context.Context, tx *sqlStore, id, actor string) error {
	var invite store.TeamInvitation
	if err := tx.orm.Where("id=? AND recipient_id=?", id, actor).Take(&invite).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return errNotFound("invitation")
		}
		return err
	}
	if invite.ExpiresAt <= nowUTC().Unix() {
		return errConflict("this invitation has expired")
	}
	sender, err := tx.FindMembershipByID(ctx, invite.InviterMembershipID)
	if errors.Is(err, errStoreNotFound) || err == nil && (sender.TeamID != invite.TeamID || sender.Role != roleOwner) {
		return errConflict("the invitation is no longer authorised")
	}
	if err != nil {
		return err
	}
	if _, err := tx.GetTeamNamespace(ctx, invite.TeamID); err != nil {
		if errors.Is(err, errStoreNotFound) {
			return errConflict("the team no longer exists")
		}
		return err
	}
	if _, _, err := tx.FindActiveAccount(ctx, sender.UserID, ""); err != nil {
		if errors.Is(err, errStoreNotFound) {
			return errConflict("the invitation is no longer authorised")
		}
		return err
	}
	if _, _, err := tx.FindActiveAccount(ctx, actor, ""); err != nil {
		if errors.Is(err, errStoreNotFound) {
			return errPermissionDenied("only the active recipient can accept")
		}
		return err
	}

	member, err := tx.FindMembershipByOrgAndUser(ctx, invite.TeamID, actor)
	if err != nil && !errors.Is(err, errStoreNotFound) {
		return err
	}
	if (member == nil) != (invite.ExistingMembershipID == "") || (member != nil && member.ID != invite.ExistingMembershipID) {
		return errConflict("your team membership changed; ask for a new invitation")
	}
	if invite.AccessGroupID != "" {
		_, scope, err := invitationTeam(tx.orm, invite.TeamID, invite.AccessGroupID)
		if err != nil {
			return err
		}
		if scope != invite.AccessGroupScope {
			return errConflict("the team’s repository access changed; ask for a new invitation")
		}
		if err := ensureCanJoinTeam(tx.orm, invite.AccessGroupID, invite.ExistingMembershipID); err != nil {
			return err
		}
	}
	// Claim/remove the invite before creating grants, in the same transaction.
	// A concurrent decline wins only if this row is still pending.
	if err := deleteInvitation(tx.orm, id, "recipient_id", actor); err != nil {
		return err
	}
	if member == nil {
		newRole, ok := parseRole(invite.Role)
		if !ok || newRole == roleOwner {
			return errConflict("the proposed role is no longer available")
		}
		member = &membership{ID: newUUID(), TeamID: invite.TeamID, UserID: actor, Role: newRole, CreatedAt: nowUTC()}
		if err := tx.CreateMembership(ctx, *member); err != nil {
			return err
		}
	}
	if invite.AccessGroupID != "" {
		if err := tx.orm.Create(&store.AccessGroupMember{AccessGroupID: invite.AccessGroupID, MembershipID: member.ID}).Error; err != nil {
			return err
		}
		updated := tx.orm.Model(&store.AccessGroup{}).Where("id=?", invite.AccessGroupID).UpdateColumn("revision", newUUID())
		if updated.Error != nil {
			return updated.Error
		}
		if updated.RowsAffected != 1 {
			return errConflict("the selected team was removed")
		}
	}
	return nil
}
