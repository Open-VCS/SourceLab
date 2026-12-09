package projectapi

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"unicode"

	"gorm.io/gorm"
)

func (s *server) listMemberships(w http.ResponseWriter, r *http.Request) {
	callerID, ok := s.caller(w, r)
	if !ok {
		return
	}
	orgID := r.PathValue("org_id")
	if !validUUID(orgID) {
		writeError(w, errInvalidOperation("invalid organisation ID"))
		return
	}
	m, ok := s.callerMembership(w, r, orgID, callerID)
	if !ok {
		return
	}
	if !m.Role.allows(permissionViewRepository) {
		writeError(w, errPermissionDenied("insufficient permissions"))
		return
	}
	members, err := s.store.ListMembershipsForOrganisation(r.Context(), orgID)
	if err != nil {
		writeInternal(w, err)
		return
	}
	out := make([]membershipResponse, 0, len(members))
	for _, member := range members {
		out = append(out, member.response())
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *server) addMembership(w http.ResponseWriter, r *http.Request) {
	callerID, ok := s.caller(w, r)
	if !ok {
		return
	}
	orgID := r.PathValue("org_id")
	var body addMembershipRequest
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	if !validUUID(orgID) {
		writeError(w, errInvalidOperation("invalid organisation ID"))
		return
	}
	username := strings.TrimSpace(body.Username)
	if (body.UserID == "") == (username == "") {
		writeError(w, errInvalidOperation("supply exactly one username or user ID"))
		return
	}
	if (body.UserID != "" && !validUUID(body.UserID)) || (username != "" && (!validName(username) || strings.ContainsFunc(username, unicode.IsControl))) {
		writeError(w, errInvalidOperation("invalid user ID or username"))
		return
	}
	newRole := body.Role
	if newRole == roleOwner || newRole == "" {
		writeError(w, errInvalidOperation("choose a non-owner role"))
		return
	}

	ctx := r.Context()
	var created membership
	err := s.organisationWrite(ctx, orgID, callerID, permissionManageMemberships, "insufficient permissions to manage memberships", func(tx dataStore, _ *membership) error {
		userID, username, err := tx.FindActiveAccount(ctx, body.UserID, username)
		if errors.Is(err, errStoreNotFound) {
			return errNotFound("active account")
		}
		if err != nil {
			return err
		}
		if _, err := tx.FindMembershipByOrgAndUser(ctx, orgID, userID); err == nil {
			return errInvalidOperation("user is already a member of this organisation")
		} else if !errors.Is(err, errStoreNotFound) {
			return err
		}
		created = membership{ID: newUUID(), OrganisationID: orgID, UserID: userID, Username: username, Role: newRole, CreatedAt: nowUTC()}
		err = tx.CreateMembership(ctx, created)
		if errors.Is(err, gorm.ErrDuplicatedKey) {
			return errConflict("user is already a member of this organisation")
		}
		return err
	})
	if writeOrganisationError(w, err) {
		return
	}
	writeJSON(w, http.StatusCreated, created.response())
}

func (s *server) updateMembershipRole(w http.ResponseWriter, r *http.Request) {
	callerID, ok := s.caller(w, r)
	if !ok {
		return
	}
	orgID, membershipID := r.PathValue("org_id"), r.PathValue("membership_id")
	var body updateMembershipRequest
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	if !validUUID(orgID) || !validUUID(membershipID) {
		writeError(w, errInvalidOperation("invalid membership ID"))
		return
	}
	newRole := body.Role
	if newRole == roleOwner || newRole == "" {
		writeError(w, errInvalidOperation("choose a non-owner role"))
		return
	}

	ctx := r.Context()
	var updated *membership
	err := s.organisationWrite(ctx, orgID, callerID, permissionManageMemberships, "insufficient permissions to manage memberships", func(tx dataStore, _ *membership) error {
		if err := editableMembership(ctx, tx, orgID, membershipID, "demote"); err != nil {
			return err
		}
		var err error
		updated, err = tx.UpdateMembershipRole(ctx, membershipID, newRole)
		return err
	})
	if writeOrganisationError(w, err) {
		return
	}
	writeJSON(w, http.StatusOK, updated.response())
}

func (s *server) removeMembership(w http.ResponseWriter, r *http.Request) {
	callerID, ok := s.caller(w, r)
	if !ok {
		return
	}
	orgID, membershipID := r.PathValue("org_id"), r.PathValue("membership_id")
	if !validUUID(orgID) || !validUUID(membershipID) {
		writeError(w, errInvalidOperation("invalid membership ID"))
		return
	}
	ctx := r.Context()
	err := s.organisationWrite(ctx, orgID, callerID, permissionManageMemberships, "insufficient permissions to manage memberships", func(tx dataStore, _ *membership) error {
		if err := editableMembership(ctx, tx, orgID, membershipID, "remove"); err != nil {
			return err
		}
		return tx.DeleteMembership(ctx, membershipID)
	})
	if writeOrganisationError(w, err) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func editableMembership(ctx context.Context, tx dataStore, orgID, membershipID, operation string) error {
	target, err := tx.FindMembershipByID(ctx, membershipID)
	if errors.Is(err, errStoreNotFound) || err == nil && target.OrganisationID != orgID {
		return errNotFound("membership")
	}
	if err != nil || target.Role != roleOwner {
		return err
	}
	members, err := tx.ListMembershipsForOrganisation(ctx, orgID)
	if err != nil {
		return err
	}
	for _, member := range members {
		if member.Role == roleOwner && member.ID != target.ID {
			if _, _, err := tx.FindActiveAccount(ctx, member.UserID, ""); err == nil {
				return nil
			} else if !errors.Is(err, errStoreNotFound) {
				return err
			}
		}
	}
	return errInvalidOperation("cannot " + operation + " the last active owner of an organisation")
}
