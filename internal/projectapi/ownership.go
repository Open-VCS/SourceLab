package projectapi

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
)

type ownershipTransferRequest struct {
	MembershipID    string `json:"membership_id"`
	ConfirmUsername string `json:"confirm_username"`
}

type ownershipTransferResponse struct {
	PreviousOwner membershipResponse `json:"previous_owner"`
	NewOwner      membershipResponse `json:"new_owner"`
}

func (s *server) transferOwnership(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.caller(w, r)
	if !ok {
		return
	}
	orgID := r.PathValue("org_id")
	var input ownershipTransferRequest
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&input) != nil || decoder.Decode(new(any)) != io.EOF {
		writeError(w, errBadRequest("invalid organisation ownership transfer request"))
		return
	}
	if !validUUID(orgID) || !validUUID(input.MembershipID) || !validName(input.ConfirmUsername) {
		writeError(w, errInvalidOperation("choose an organisation member and confirm their exact username"))
		return
	}
	ctx := r.Context()
	var out ownershipTransferResponse
	err := s.organisationWrite(ctx, orgID, actor, permissionManageOrganisation, "only an organisation owner can transfer ownership",
		func(tx dataStore, current *membership) error {
			next, err := tx.FindMembershipByID(ctx, input.MembershipID)
			if errors.Is(err, errStoreNotFound) || err == nil && next.OrganisationID != orgID {
				return errNotFound("membership")
			}
			if err != nil {
				return err
			}
			if next.UserID == actor || next.Role == roleOwner {
				return errInvalidOperation("select a member who is not already an owner")
			}
			_, username, err := tx.FindActiveAccount(ctx, next.UserID, "")
			if errors.Is(err, errStoreNotFound) {
				return errConflict("the selected member is no longer an active account")
			}
			if err != nil {
				return err
			}
			if username != input.ConfirmUsername {
				return errConflict("the confirmation must match the member’s current username exactly")
			}
			promoted, err := tx.UpdateMembershipRole(ctx, next.ID, roleOwner)
			if err != nil {
				return err
			}
			demoted, err := tx.UpdateMembershipRole(ctx, current.ID, roleGuest)
			if err != nil {
				return err
			}
			promoted.Username = username
			demoted.Username = current.Username
			out = ownershipTransferResponse{PreviousOwner: demoted.response(), NewOwner: promoted.response()}
			return nil
		})
	if writeOrganisationError(w, err) {
		return
	}
	log.Printf("sourcelab: organisation_audit action=transfer_ownership organisation=%s actor=%s successor=%s", orgID, actor, out.NewOwner.UserID)
	writeJSON(w, http.StatusOK, out)
}
