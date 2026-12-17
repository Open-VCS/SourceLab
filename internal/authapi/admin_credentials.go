package authapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/Open-VCS/SourceLab/internal/accountnamespace"
	"github.com/Open-VCS/SourceLab/internal/clientip"
	"github.com/Open-VCS/SourceLab/internal/ociregistry"
	"github.com/Open-VCS/SourceLab/internal/personalapi"
	"github.com/Open-VCS/SourceLab/internal/store"
	"github.com/google/uuid"
)

type adminCredentialChange struct {
	CurrentPassword string  `json:"current_password"`
	Code            string  `json:"code"`
	Email           *string `json:"email,omitempty"`
	Username        *string `json:"username,omitempty"`
	NewPassword     *string `json:"new_password,omitempty"`
	DisableTOTP     bool    `json:"disable_totp,omitempty"`
}

type adminCredentialState struct {
	TargetIsActor          bool `json:"target_is_actor"`
	ActorCanReauthenticate bool `json:"actor_can_reauthenticate"`
	ActorRequiresFactor    bool `json:"actor_requires_factor"`
	TargetHasLocalPassword bool `json:"target_has_local_password"`
	TargetHasWebFactor     bool `json:"target_has_web_factor"`
	TargetLinkedProvider   bool `json:"target_linked_provider"`
}

func (s *server) registerAdminCredentials(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/admin/users/{user_id}/credentials", s.adminCredentialStatus)
	mux.HandleFunc("PATCH /api/v1/admin/users/{user_id}/credentials", s.updateAdminCredentials)
}

func (s *server) adminCredentialActors(r *http.Request) (sessionRecord, userRecord, userRecord, error) {
	ctx := r.Context()
	session, err := s.authenticatedSession(r)
	if err != nil {
		return sessionRecord{}, userRecord{}, userRecord{}, err
	}
	actor, err := s.findUserByID(ctx, session.userID)
	if err != nil {
		return sessionRecord{}, userRecord{}, userRecord{}, err
	}
	if !actor.isAdmin || actor.suspended {
		return sessionRecord{}, userRecord{}, userRecord{}, newError(http.StatusForbidden, "Administrator access required.")
	}
	id, err := uuid.Parse(r.PathValue("user_id"))
	if err != nil {
		return sessionRecord{}, userRecord{}, userRecord{}, errInvalidOperation("invalid account")
	}
	target, err := s.findUserByID(ctx, id.String())
	if err != nil {
		return sessionRecord{}, userRecord{}, userRecord{}, newError(http.StatusNotFound, "Account not found.")
	}
	return session, actor, target, nil
}

func (s *server) providerLinked(ctx context.Context, id string) (bool, error) {
	var n int64
	err := s.orm.WithContext(ctx).Model(&store.WebOIDCIdentity{}).Where("user_id=?", id).Count(&n).Error
	return n > 0, err
}

func (s *server) adminCredentialStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	ctx := r.Context()
	private := *s
	private.orm = s.sessionStore(ctx)
	_, actor, target, err := private.adminCredentialActors(r)
	if err != nil {
		writeTOTPError(w, err)
		return
	}
	actorFactor, err := private.state(ctx, actor.id)
	if err != nil {
		writeTOTPError(w, err)
		return
	}
	targetFactor, err := private.state(ctx, target.id)
	if err != nil {
		writeTOTPError(w, err)
		return
	}
	linked, err := private.providerLinked(ctx, target.id)
	if err != nil {
		writeTOTPError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, adminCredentialState{
		TargetIsActor: actor.id == target.id, ActorCanReauthenticate: hasLocalPassword(actor), ActorRequiresFactor: actorFactor != nil && actorFactor.Active,
		TargetHasLocalPassword: hasLocalPassword(target), TargetHasWebFactor: targetFactor != nil && targetFactor.Active, TargetLinkedProvider: linked,
	})
}

func (s *server) updateAdminCredentials(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	if err := s.changeAdminCredentials(w, r); err != nil {
		writeTOTPError(w, err)
	}
}

func (s *server) changeAdminCredentials(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	private := *s
	private.orm = s.sessionStore(ctx)
	session, actor, target, err := private.adminCredentialActors(r)
	if err != nil {
		return err
	}
	if err := validateOrigin(r, private.cfg.allowedOrigins); err != nil {
		return err
	}
	if err := validateCSRF(r, session.csrfDigest); err != nil {
		return err
	}
	if wait := s.loginGuard.takeClient(clientip.LoginKey(r, s.loginProxies)); wait > 0 {
		s.loginGuard.deny(w, wait)
		return nil
	}
	var in *adminCredentialChange
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, loginMaxBody))
	d.DisallowUnknownFields()
	if err := d.Decode(&in); err != nil || in == nil || !errors.Is(d.Decode(new(any)), io.EOF) {
		return newError(http.StatusBadRequest, "Invalid account security request.")
	}
	switch {
	case !hasLocalPassword(actor):
		return newError(http.StatusConflict, "An administrator with a local password must perform this action.")
	case in.CurrentPassword == "":
		return errInvalidOperation("enter your current administrator password")
	}
	actions := 0
	action, email, nextUsername := "", "", ""
	if in.Email != nil {
		actions++
		action = "change_login_email"
		email = normalizedIdentity(*in.Email)
		if !accountnamespace.ValidLoginEmail(email) || email == normalizedIdentity(target.email) {
			return errInvalidOperation("enter a different valid login email")
		}
	}
	if in.Username != nil {
		actions++
		action = "change_username"
		nextUsername = strings.ToLower(strings.TrimSpace(*in.Username))
		if !validNewUsername(nextUsername) || nextUsername == accountnamespace.AliasKey(target.username) {
			return errInvalidOperation("enter a different username: 2–39 lowercase letters, numbers, or single separating hyphens")
		}
		if reservedUsername(nextUsername) {
			return newError(http.StatusConflict, "That username is reserved for this site.")
		}
	}
	var passwordLength int
	if in.NewPassword != nil {
		actions++
		action = "replace_password"
		var policyErr error
		passwordLength, policyErr = ValidateNewPassword(*in.NewPassword, s.instanceManager.MinimumPasswordLength())
		if policyErr != nil {
			return errInvalidOperation(policyErr.Error())
		}
	}
	if in.DisableTOTP {
		actions++
		action = "reset_web_authenticator"
	}
	if target.id == actor.id && nextUsername == "" {
		return newError(http.StatusConflict, "Use your own account security settings instead.")
	}
	if actions != 1 {
		return errInvalidOperation("choose exactly one account security action")
	}

	select {
	case s.loginGuard.slots <- struct{}{}:
	default:
		s.loginGuard.deny(w, time.Second)
		return nil
	}
	budget := s.loginGuard.hash("account:" + actor.id)
	if wait := s.loginGuard.takeAccount(budget); wait > 0 {
		<-s.loginGuard.slots
		s.loginGuard.deny(w, wait)
		return nil
	}
	var newHash string
	proved, err := func() (bool, error) {
		defer func() { <-s.loginGuard.slots }()
		ok, err := verifyPassword(in.CurrentPassword, actor.passwordHash)
		in.CurrentPassword = ""
		if !ok || err != nil || in.NewPassword == nil {
			return ok, err
		}
		if hasLocalPassword(target) {
			same, err := verifyPassword(*in.NewPassword, target.passwordHash)
			if err != nil {
				return false, err
			}
			if same {
				return true, errInvalidOperation("enter a different replacement password")
			}
		}
		newHash, err = hashPassword(*in.NewPassword)
		in.NewPassword = nil
		return true, err
	}()
	if err != nil {
		return err
	}
	if !proved {
		return errInvalidCredentials()
	}
	err = private.mfaTransactionWithAccountLocks(ctx, actor, target.id, true, func(tx *server) error {
		if err := tx.currentOIDCActor(r, session); err != nil {
			return err
		}
		currentActor, err := tx.findUserByID(ctx, actor.id)
		if err != nil {
			return err
		}
		if !currentActor.isAdmin || currentActor.suspended {
			return newError(http.StatusForbidden, "Administrator access required.")
		}
		factor, err := tx.state(ctx, actor.id)
		if err != nil {
			return err
		}
		if factor != nil && factor.Active {
			if in.Code == "" {
				return errTOTPRequired
			}
			if err := tx.useMFA(ctx, factor, in.Code); err != nil {
				return err
			}
		}
		live, err := tx.findUserByID(ctx, target.id)
		if err != nil {
			return err
		}
		if live.passwordHash != target.passwordHash || live.email != target.email || live.username != target.username {
			return newError(http.StatusConflict, "The target's sign-in details changed. Refresh and try again.")
		}
		if nextUsername != "" {
			// This is an identity label change, not a credential reset.
			// The immutable account ID, linked providers and Lore authorizations
			// remain intact, and old native clone URLs continue to work.
			return renameAdminUsername(tx.orm, target.id, live.username, nextUsername)
		}
		if !in.DisableTOTP {
			linked, err := tx.providerLinked(ctx, target.id)
			if err != nil {
				return err
			}
			if linked || !hasLocalPassword(live) {
				return newError(http.StatusConflict, "This account uses an external provider. Its local login details cannot be changed here.")
			}
		}
		switch {
		case in.DisableTOTP:
			row, err := tx.state(ctx, target.id)
			if err != nil {
				return err
			}
			if row == nil || !row.Active {
				return newError(http.StatusConflict, "The account has no enabled SourceLab authenticator.")
			}
			if err := tx.orm.Where("user_id=?", target.id).Delete(&store.WebTOTP{}).Error; err != nil {
				return err
			}
		case email != "":
			if err := store.CheckAccountIdentifierWrite(tx.orm, target.id, email, ""); err != nil {
				if errors.Is(err, store.ErrAccountIdentifierTaken) {
					return errLoginEmailUnavailable()
				}
				return err
			}
			if err := tx.orm.Model(&userRow{}).Where("id=?", target.id).Update("email", email).Error; err != nil {
				return err
			}
			if err := store.InvalidateAccountEmailVerification(tx.orm, target.id); err != nil {
				return err
			}
		default:
			if err := ValidatePasswordLength(passwordLength, s.instanceManager.MinimumPasswordLength()); err != nil {
				return errInvalidOperation(err.Error())
			}
			if err := tx.orm.Model(&userRow{}).Where("id=?", target.id).Update("password_hash", newHash).Error; err != nil {
				return err
			}
		}
		if err := tx.deleteSessionsForUser(ctx, target.id); err != nil {
			return err
		}
		instant := time.Now().UTC()
		now := instant.Format(time.RFC3339Nano)
		if err := store.RevokeTeamReadTokensForUser(tx.orm, target.id, instant); err != nil {
			return err
		}
		if err := personalapi.RevokeAccountCredentials(ctx, tx.orm, target.id, instant); err != nil {
			return err
		}
		if err := ociregistry.RevokeAccountCredentials(ctx, tx.orm, target.id, instant); err != nil {
			return err
		}
		for _, query := range []string{
			"UPDATE lore_tokens SET revoked_at=? WHERE user_id=? AND revoked_at IS NULL",
			"UPDATE repository_lore_tokens SET revoked_at=? WHERE user_id=? AND revoked_at IS NULL",
		} {
			if err := tx.orm.Exec(query, now, target.id).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	s.loginGuard.refundAccount(budget)
	log.Printf("sourcelab: instance_admin_audit actor=%s action=%s target=%s", actor.id, action, target.id)
	w.WriteHeader(http.StatusNoContent)
	return nil
}
