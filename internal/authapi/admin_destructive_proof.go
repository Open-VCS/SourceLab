package authapi

import (
	"net/http"
	"time"

	"github.com/Open-VCS/VersionLab/internal/clientip"
	"gorm.io/gorm"
)

// AdminDestructiveProof authenticates the current administrator against the
// same database, rate limits and MFA state used by normal sign-in. The
// protected mutation shares its transaction so a rejected operation cannot
// spend a recovery code, and a replay cannot repeat a successful operation.
type AdminDestructiveProof func(w http.ResponseWriter, r *http.Request, actorID, password, code string, mutate func(*gorm.DB) error) (bool, error)

// WriteAdminProofError writes a redacted reauthentication error, keeping
// typed MFA errors available to clients without disclosing database details.
func WriteAdminProofError(w http.ResponseWriter, err error) { writeTOTPError(w, err) }

func (s *server) destructiveAdminProof(w http.ResponseWriter, r *http.Request, actorID, password, code string, mutate func(*gorm.DB) error) (bool, error) {
	ctx := r.Context()
	private := *s
	private.orm = s.sessionStore(ctx)
	session, actor, target, err := private.adminCredentialActors(r)
	if err != nil {
		return false, err
	}
	if actor.id != actorID {
		return false, newError(http.StatusForbidden, "Administrator access required.")
	}
	if err := validateOrigin(r, private.cfg.allowedOrigins); err != nil {
		return false, err
	}
	if err := validateCSRF(r, session.csrfDigest); err != nil {
		return false, err
	}
	if !hasLocalPassword(actor) {
		return false, newError(http.StatusConflict, "An administrator with a local password must perform this action.")
	}
	if wait := s.loginGuard.takeClient(clientip.LoginKey(r, s.loginProxies)); wait > 0 {
		s.loginGuard.deny(w, wait)
		return false, nil
	}
	select {
	case s.loginGuard.slots <- struct{}{}:
	default:
		s.loginGuard.deny(w, time.Second)
		return false, nil
	}
	budget := s.loginGuard.hash("account:" + actor.id)
	if wait := s.loginGuard.takeAccount(budget); wait > 0 {
		<-s.loginGuard.slots
		s.loginGuard.deny(w, wait)
		return false, nil
	}
	verified, err := func() (bool, error) {
		defer func() { <-s.loginGuard.slots }()
		return verifyPassword(password, actor.passwordHash)
	}()
	if err != nil {
		return false, err
	}
	if !verified {
		return false, errInvalidCredentials()
	}
	err = private.mfaTransactionWithAccountLocks(ctx, actor, target.id, true, func(tx *server) error {
		if err := tx.currentOIDCActor(r, session); err != nil {
			return err
		}
		currentActor, err := tx.findUserByID(ctx, actorID)
		if err != nil {
			return err
		}
		if !currentActor.isAdmin || currentActor.suspended {
			return newError(http.StatusForbidden, "Administrator access required.")
		}
		factor, err := tx.state(ctx, actorID)
		if err != nil {
			return err
		}
		if factor != nil && factor.Active {
			if code == "" {
				return errTOTPRequired
			}
			if err := tx.useMFA(ctx, factor, code); err != nil {
				return err
			}
		}
		return mutate(tx.orm)
	})
	if err != nil {
		return false, err
	}
	s.loginGuard.refundAccount(budget)
	return true, nil
}
