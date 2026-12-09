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
	orgInvitations      = "/api/v1/organisations/{org_id}/invitations"
	receivedInvitations = "/api/v1/user/organisation-invitations"
	invitationLifetime  = 7 * 24 * time.Hour
	invitationCap       = 100
)

type invitationAPI struct {
	server *server
	store  *sqlStore
}

type invitationInput struct {
	Username     string `json:"username"`
	Role         role   `json:"role"`
	TeamID       string `json:"team_id"`
	TeamRevision string `json:"team_revision"`
}

type invitationResponse struct {
	ID               string `json:"id"`
	OrganisationID   string `json:"organisation_id"`
	OrganisationName string `json:"organisation_name"`
	Recipient        string `json:"recipient"`
	Inviter          string `json:"inviter"`
	Role             string `json:"role"`
	TeamName         string `json:"team_name"`
	TeamID           string `json:"team_id"`
	ExpiresAt        int64  `json:"expires_at"`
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
	q := db.Table("organisation_invitations i").
		Select("i.id, i.organisation_id, o.name AS organisation_name, recipient.username AS recipient, inviter.username AS inviter, i.role, i.team_id, COALESCE(t.name, '') AS team_name, i.expires_at").
		Joins("JOIN organisations o ON o.id=i.organisation_id").
		Joins("JOIN users recipient ON recipient.id=i.recipient_id").
		Joins("JOIN memberships sender ON sender.id=i.inviter_membership_id AND sender.organisation_id=i.organisation_id").
		Joins("JOIN users inviter ON inviter.id=sender.user_id").
		Joins("LEFT JOIN organisation_teams t ON t.id=i.team_id AND t.organisation_id=i.organisation_id").
		Where("i.expires_at>?", now)
	if onlyIncoming {
		q = q.Where("i.recipient_id=? AND recipient.suspended=FALSE AND inviter.suspended=FALSE AND sender.role='owner'", id)
	} else {
		q = q.Where("i.organisation_id=?", id)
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
	if !writeOrganisationError(w, err) {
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
	if !writeOrganisationError(w, err) {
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
		writeError(w, errBadRequest("invalid organisation invitation"))
		return
	}
	input.Username = strings.TrimSpace(input.Username)
	if !validName(input.Username) || strings.ContainsFunc(input.Username, unicode.IsControl) ||
		input.Role == roleOwner || input.Role == "" ||
		(input.TeamID == "") != (input.TeamRevision == "") ||
		(input.TeamID != "" && (!validUUID(input.TeamID) || !validUUID(input.TeamRevision))) {
		writeError(w, errInvalidOperation("choose an active username, a non-owner role, and a current team when inviting to a team"))
		return
	}
	ctx := r.Context()
	err := a.server.organisationWrite(ctx, org, actor, permissionManageMemberships, "only an organisation owner can invite members",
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
			invite := store.OrganisationInvitation{ID: newUUID(), OrganisationID: org, RecipientID: recipient, InviterMembershipID: current.ID,
				Role: string(input.Role), TeamID: input.TeamID, ExpiresAt: now.Add(invitationLifetime).Unix()}
			already, err := tx.FindMembershipByOrgAndUser(ctx, org, recipient)
			if err == nil {
				if input.TeamID == "" {
					return errConflict("this account is already in the organisation; choose a team to invite them to")
				}
				invite.ExistingMembershipID = already.ID
				invite.Role = ""
			} else if !errors.Is(err, errStoreNotFound) {
				return err
			}
			if input.TeamID != "" {
				team, scope, err := invitationTeam(tx.orm, org, input.TeamID)
				if err != nil {
					return err
				}
				if team.Revision != input.TeamRevision {
					return errConflict("the selected team changed; refresh before inviting")
				}
				invite.TeamScope = scope
				if err := ensureCanJoinTeam(tx.orm, input.TeamID, invite.ExistingMembershipID); err != nil {
					return err
				}
			}
			if err := tx.orm.Where("organisation_id=? AND expires_at<=?", org, now.Unix()).Delete(&store.OrganisationInvitation{}).Error; err != nil {
				return err
			}
			var count int64
			if err := tx.orm.Model(&store.OrganisationInvitation{}).Where("organisation_id=?", org).Count(&count).Error; err != nil {
				return err
			}
			if count >= invitationCap {
				return errConflict("this organisation already has 100 pending invitations")
			}
			err = tx.orm.Create(&invite).Error
			if errors.Is(err, gorm.ErrDuplicatedKey) {
				return errConflict("this account already has a pending invitation")
			}
			return err
		})
	if !writeOrganisationError(w, err) {
		w.WriteHeader(http.StatusNoContent)
	}
}

// The pin covers the live team repository grants, not other roster changes.
// This lets several invitees join the same unchanged repository scope.
func invitationTeam(db *gorm.DB, org, id string) (store.OrganisationTeam, string, error) {
	var team store.OrganisationTeam
	if err := db.Where("id=? AND organisation_id=?", id, org).Take(&team).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return team, "", errConflict("the selected team is no longer available")
		}
		return team, "", err
	}
	var rows []teamRepo
	if err := teamRepositories(db, org).
		Joins("JOIN organisation_team_repositories g ON g.repository_id=r.id AND g.generation=r.team_grant_generation").
		Where("g.team_id=?", id).Select("r.id, g.generation").Order("r.id ASC").Limit(501).Find(&rows).Error; err != nil {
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
	if err := tx.Model(&store.OrganisationTeamMember{}).Where("team_id=? AND membership_id=?", team, member).Count(&n).Error; err != nil {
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
	err := a.server.organisationWrite(r.Context(), org, actor, permissionManageMemberships, "only an organisation owner can revoke invitations",
		func(raw dataStore, _ *membership) error {
			return deleteInvitation(raw.(*sqlStore).orm, id, "organisation_id", org)
		})
	if !writeOrganisationError(w, err) {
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
	// organisation transaction. A decline cannot succeed after that claim.
	err := deleteInvitation(a.store.orm.WithContext(r.Context()), id, "recipient_id", actor)
	if !writeOrganisationError(w, err) {
		w.WriteHeader(http.StatusNoContent)
	}
}

func deleteInvitation(tx *gorm.DB, id, column, owner string) error {
	result := tx.Where("id=? AND "+column+"=?", id, owner).Delete(&store.OrganisationInvitation{})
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
	var invite store.OrganisationInvitation
	err := a.store.orm.WithContext(ctx).Select("organisation_id").Where("id=? AND recipient_id=?", id, actor).Take(&invite).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		err = errNotFound("invitation")
	}
	if err == nil {
		err = a.store.OrganisationTransaction(ctx, invite.OrganisationID, func(raw dataStore) error {
			return acceptInvitation(ctx, raw.(*sqlStore), id, actor)
		})
	}
	if !writeOrganisationError(w, err) {
		w.WriteHeader(http.StatusNoContent)
	}
}

func acceptInvitation(ctx context.Context, tx *sqlStore, id, actor string) error {
	var invite store.OrganisationInvitation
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
	if errors.Is(err, errStoreNotFound) || err == nil && (sender.OrganisationID != invite.OrganisationID || sender.Role != roleOwner) {
		return errConflict("the invitation is no longer authorised")
	}
	if err != nil {
		return err
	}
	if _, err := tx.GetOrganisation(ctx, invite.OrganisationID); err != nil {
		if errors.Is(err, errStoreNotFound) {
			return errConflict("the organisation no longer exists")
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

	member, err := tx.FindMembershipByOrgAndUser(ctx, invite.OrganisationID, actor)
	if err != nil && !errors.Is(err, errStoreNotFound) {
		return err
	}
	if (member == nil) != (invite.ExistingMembershipID == "") || (member != nil && member.ID != invite.ExistingMembershipID) {
		return errConflict("your organisation membership changed; ask for a new invitation")
	}
	if invite.TeamID != "" {
		_, scope, err := invitationTeam(tx.orm, invite.OrganisationID, invite.TeamID)
		if err != nil {
			return err
		}
		if scope != invite.TeamScope {
			return errConflict("the team’s repository access changed; ask for a new invitation")
		}
		if err := ensureCanJoinTeam(tx.orm, invite.TeamID, invite.ExistingMembershipID); err != nil {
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
		member = &membership{ID: newUUID(), OrganisationID: invite.OrganisationID, UserID: actor, Role: newRole, CreatedAt: nowUTC()}
		if err := tx.CreateMembership(ctx, *member); err != nil {
			return err
		}
	}
	if invite.TeamID != "" {
		if err := tx.orm.Create(&store.OrganisationTeamMember{TeamID: invite.TeamID, MembershipID: member.ID}).Error; err != nil {
			return err
		}
		updated := tx.orm.Model(&store.OrganisationTeam{}).Where("id=?", invite.TeamID).UpdateColumn("revision", newUUID())
		if updated.Error != nil {
			return updated.Error
		}
		if updated.RowsAffected != 1 {
			return errConflict("the selected team was removed")
		}
	}
	return nil
}
