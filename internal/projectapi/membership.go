package projectapi

import (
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

	m, ok := s.callerMembership(w, r, orgID, callerID)
	if !ok {
		return
	}
	if !m.Role.allows(permissionManageMemberships) {
		writeError(w, errPermissionDenied("insufficient permissions to manage memberships"))
		return
	}

	userID, username, err := s.store.FindActiveAccount(r.Context(), body.UserID, username)
	if err != nil {
		if errors.Is(err, errStoreNotFound) {
			writeError(w, errNotFound("active account"))
		} else {
			writeInternal(w, err)
		}
		return
	}

	if _, err := s.store.FindMembershipByOrgAndUser(r.Context(), orgID, userID); err == nil {
		writeError(w, errInvalidOperation("user is already a member of this organisation"))
		return
	} else if !errors.Is(err, errStoreNotFound) {
		writeInternal(w, err)
		return
	}

	created := membership{
		ID:             newUUID(),
		OrganisationID: orgID,
		UserID:         userID,
		Username:       username,
		Role:           newRole,
		CreatedAt:      nowUTC(),
	}
	if err := s.store.CreateMembership(r.Context(), created); err != nil {
		if errors.Is(err, gorm.ErrDuplicatedKey) {
			writeError(w, errConflict("user is already a member of this organisation"))
		} else {
			writeInternal(w, err)
		}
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

	callerMembership, ok := s.callerMembership(w, r, orgID, callerID)
	if !ok {
		return
	}
	if !callerMembership.Role.allows(permissionManageMemberships) {
		writeError(w, errPermissionDenied("insufficient permissions to manage memberships"))
		return
	}

	target, err := s.store.FindMembershipByID(r.Context(), membershipID)
	if err != nil {
		if errors.Is(err, errStoreNotFound) {
			writeError(w, errNotFound("membership "+membershipID))
		} else {
			writeInternal(w, err)
		}
		return
	}

	if target.OrganisationID != orgID {
		writeError(w, errNotFound("membership"))
		return
	}
	if target.Role == roleOwner {
		owners, err := s.ownerCount(r, target.OrganisationID)
		if err != nil {
			writeInternal(w, err)
			return
		}
		if owners <= 1 {
			writeError(w, errInvalidOperation("cannot demote the last owner of an organisation"))
			return
		}
	}

	updated, err := s.store.UpdateMembershipRole(r.Context(), membershipID, newRole)
	if err != nil {
		if errors.Is(err, errStoreNotFound) {
			writeError(w, errNotFound("membership "+membershipID))
		} else {
			writeInternal(w, err)
		}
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
	callerMembership, ok := s.callerMembership(w, r, orgID, callerID)
	if !ok {
		return
	}
	if !callerMembership.Role.allows(permissionManageMemberships) {
		writeError(w, errPermissionDenied("insufficient permissions to manage memberships"))
		return
	}

	target, err := s.store.FindMembershipByID(r.Context(), membershipID)
	if err != nil {
		if errors.Is(err, errStoreNotFound) {
			writeError(w, errNotFound("membership "+membershipID))
		} else {
			writeInternal(w, err)
		}
		return
	}
	if target.OrganisationID != orgID {
		writeError(w, errNotFound("membership"))
		return
	}
	if target.Role == roleOwner {
		owners, err := s.ownerCount(r, target.OrganisationID)
		if err != nil {
			writeInternal(w, err)
			return
		}
		if owners <= 1 {
			writeError(w, errInvalidOperation("cannot remove the last owner of an organisation"))
			return
		}
	}
	if err := s.store.DeleteMembership(r.Context(), membershipID); err != nil {
		if errors.Is(err, errStoreNotFound) {
			writeError(w, errNotFound("membership "+membershipID))
		} else {
			writeInternal(w, err)
		}
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) ownerCount(r *http.Request, orgID string) (int, error) {
	members, err := s.store.ListMembershipsForOrganisation(r.Context(), orgID)
	if err != nil {
		return 0, err
	}
	count := 0
	for _, member := range members {
		if member.Role == roleOwner {
			count++
		}
	}
	return count, nil
}
