package authapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/Open-VCS/VersionLab/internal/clientip"
	"github.com/Open-VCS/VersionLab/internal/mfa"
	"github.com/Open-VCS/VersionLab/internal/store"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

var errTOTPRequired = errors.New("second factor required")
var errTOTPInvalid = errors.New("second factor invalid")

func (s *server) registerTOTP(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/auth/totp", s.totpStatus)
	mux.HandleFunc("POST /api/v1/auth/totp/setup", func(w http.ResponseWriter, r *http.Request) { s.manageTOTP(w, r, "setup") })
	mux.HandleFunc("POST /api/v1/auth/totp/confirm", func(w http.ResponseWriter, r *http.Request) { s.manageTOTP(w, r, "confirm") })
	mux.HandleFunc("POST /api/v1/auth/totp/disable", func(w http.ResponseWriter, r *http.Request) { s.manageTOTP(w, r, "disable") })
}
func (s *server) factorNow() time.Time {
	if s.totpClock != nil {
		return s.totpClock().UTC()
	}
	return time.Now().UTC()
}
func writeTOTPError(w http.ResponseWriter, err error) {
	w.Header().Set("Cache-Control", "no-store")
	var safe *Error
	switch {
	case errors.Is(err, errTOTPRequired):
		writeJSON(w, 401, map[string]string{"error": "Enter your authenticator or recovery code.", "code": "mfa_required"})
	case errors.Is(err, errTOTPInvalid):
		writeJSON(w, 401, map[string]string{"error": "That code is invalid or has already been used.", "code": "mfa_invalid"})
	case errors.As(err, &safe) && safe.Status < 500:
		WriteError(w, safe)
	default:
		WriteError(w, newError(500, "Could not complete the authentication request."))
	}
}
func (s *server) state(ctx context.Context, id string) (*store.WebTOTP, error) {
	var row store.WebTOTP
	e := s.orm.WithContext(ctx).Session(&gorm.Session{Logger: logger.Discard}).Where("user_id = ?", id).Take(&row).Error
	if errors.Is(e, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &row, e
}

// All password sign-ins and factor changes take the same account write lock
// before reading MFA state. SQLite takes its writer lock; PostgreSQL and
// InnoDB lock the user row. Verification of the expensive password hash
// happens outside this transaction; recheck its exact value inside.
func (s *server) mfaTransaction(ctx context.Context, user userRecord, fn func(*server) error) error {
	return s.mfaTransactionWithLoginNamespace(ctx, user, false, fn)
}

func (s *server) mfaTransactionWithLoginNamespace(ctx context.Context, user userRecord, lockIdentifiers bool, fn func(*server) error) error {
	return s.mfaTransactionWithAccountLocks(ctx, user, "", lockIdentifiers, fn)
}

// mfaTransactionWithAccountLocks takes the optional admin lifecycle lock,
// then the identifier lock, then both account rows before any ordinary read.
// Holding both rows before the first consistent read matters on InnoDB:
// linking an external identity or changing an authenticator may not use the
// identifier lock, but it always takes its own account row lock.
func (s *server) mfaTransactionWithAccountLocks(ctx context.Context, user userRecord, adminTarget string, lockIdentifiers bool, fn func(*server) error) error {
	return s.orm.WithContext(ctx).Session(&gorm.Session{Logger: logger.Discard}).Transaction(func(db *gorm.DB) error {
		if adminTarget != "" {
			if err := store.LockInstanceAdminLifecycle(db); err != nil {
				return err
			}
		}
		if lockIdentifiers || adminTarget != "" {
			if err := store.LockAccountIdentifiers(db); err != nil {
				return err
			}
		}
		if e := db.Exec("UPDATE users SET id = id WHERE id = ?", user.id).Error; e != nil {
			return e
		}
		if adminTarget != "" && adminTarget != user.id {
			if err := db.Exec("UPDATE users SET id=id WHERE id=?", adminTarget).Error; err != nil {
				return err
			}
		}
		tx := *s
		tx.orm = db
		live, e := tx.findUserByID(ctx, user.id)
		if e != nil {
			return e
		}
		if live.suspended {
			return errAccountSuspended()
		}
		if live.passwordHash != user.passwordHash || live.email != user.email || live.username != user.username {
			return errInvalidCredentials()
		}
		return fn(&tx)
	})
}
func (s *server) completePasswordLogin(ctx context.Context, user userRecord, proof string) (session startedSession, csrf string, err error) {
	// A configuration audit can hold the configuration lock while writing
	// to the database. Capture this before taking database locks.
	lifetime := s.webSessionLifetime()
	err = s.mfaTransaction(ctx, user, func(tx *server) error {
		row, e := tx.state(ctx, user.id)
		if e != nil {
			return e
		}
		if row != nil && row.Active {
			if proof == "" {
				return errTOTPRequired
			}
			if e := tx.useMFA(ctx, row, proof); e != nil {
				return e
			}
		}
		session, csrf, e = tx.startSessionFor(ctx, user.id, lifetime)
		return e
	})
	return
}
func (s *server) useMFA(ctx context.Context, row *store.WebTOTP, proof string) error {
	where := s.orm.WithContext(ctx).Model(&store.WebTOTP{}).Where("user_id = ?", row.UserID)
	if len(proof) == 6 {
		secret, ok := mfa.Unseal(s.totpCipher, row.UserID, row.EncryptedSecret)
		if !ok {
			return errTOTPInvalid
		}
		step, ok := mfa.VerifyStep(proof, secret, s.factorNow(), row.LastStep)
		if !ok {
			return errTOTPInvalid
		}
		return where.Update("last_step", step).Error
	}
	var hashes []string
	if len(row.RecoveryDigests) > 1024 || json.Unmarshal([]byte(row.RecoveryDigests), &hashes) != nil {
		return errTOTPInvalid
	}
	i := mfa.RecoveryIndex(proof, hashes)
	if i < 0 {
		return errTOTPInvalid
	}
	b, e := json.Marshal(append(hashes[:i], hashes[i+1:]...))
	if e != nil {
		return e
	}
	return where.Update("recovery_digests", string(b)).Error
}
func (s *server) totpStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	session, e := s.authenticatedSession(r)
	if e != nil {
		writeTOTPError(w, e)
		return
	}
	row, e := s.state(r.Context(), session.userID)
	if e != nil {
		writeTOTPError(w, e)
		return
	}
	writeJSON(w, 200, map[string]bool{"enabled": row != nil && row.Active, "enrollment_available": s.totpCipher != nil})
}

type totpInput struct {
	Password string `json:"password"`
	Code     string `json:"code"`
}

func (s *server) manageTOTP(w http.ResponseWriter, r *http.Request, action string) {
	w.Header().Set("Cache-Control", "no-store")
	if e := s.runTOTP(w, r, action); e != nil {
		writeTOTPError(w, e)
	}
}
func (s *server) runTOTP(w http.ResponseWriter, r *http.Request, action string) error {
	ctx := r.Context()
	actor, e := s.authenticatedSession(r)
	if e != nil {
		return e
	}
	if e := validateOrigin(r, s.cfg.allowedOrigins); e != nil {
		return e
	}
	if e := validateCSRF(r, actor.csrfDigest); e != nil {
		return e
	}
	if wait := s.loginGuard.takeClient(clientip.LoginKey(r, s.loginProxies)); wait > 0 {
		s.loginGuard.deny(w, wait)
		return nil
	}
	var input totpInput
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, loginMaxBody))
	if e := d.Decode(&input); e != nil {
		return newError(400, "Invalid authentication request.")
	}
	if _, e := d.Token(); !errors.Is(e, io.EOF) {
		return newError(400, "Invalid authentication request.")
	}
	private := *s
	private.orm = s.orm.Session(&gorm.Session{Logger: logger.Discard})
	user, e := private.findUserByID(ctx, actor.userID)
	if e != nil {
		return e
	}
	select {
	case s.loginGuard.slots <- struct{}{}:
	default:
		s.loginGuard.deny(w, time.Second)
		return nil
	}
	budget := s.loginGuard.hash("account:" + user.id)
	if wait := s.loginGuard.takeAccount(budget); wait > 0 {
		<-s.loginGuard.slots
		s.loginGuard.deny(w, wait)
		return nil
	}
	verified, e := func() (bool, error) {
		defer func() { <-s.loginGuard.slots }()
		return verifyPassword(input.Password, user.passwordHash)
	}()
	input.Password = ""
	if e != nil {
		return e
	}
	if !verified {
		return errInvalidCredentials()
	}
	var session startedSession
	var csrf string
	var proposal map[string]string
	var recovery []string
	e = private.mfaTransaction(ctx, user, func(tx *server) error {
		token, ok := sessionToken(r)
		if !ok {
			return errAuthenticationRequired()
		}
		current, e := tx.findSessionByToken(ctx, token)
		if e != nil {
			return e
		}
		now := tx.factorNow()
		if current.id != actor.id || current.userID != user.id || !current.expiresAt.After(now) {
			return errAuthenticationRequired()
		}
		row, e := tx.state(ctx, user.id)
		if e != nil {
			return e
		}
		scoped := tx.orm.Where("user_id = ?", user.id)
		switch action {
		case "setup":
			if row != nil && row.Active {
				return newError(409, "An authenticator is already enabled.")
			}
			if tx.totpCipher == nil {
				return newError(409, "Authenticator enrollment is not configured on this instance.")
			}
			k, e := mfa.Generate(user.username)
			if e != nil {
				return e
			}
			expires := now.Add(5 * time.Minute)
			if row != nil {
				if e := scoped.Delete(&store.WebTOTP{}).Error; e != nil {
					return e
				}
			}
			value := store.WebTOTP{UserID: user.id, EncryptedSecret: mfa.Seal(tx.totpCipher, user.id, k.Secret()), SetupSessionID: actor.id, SetupExpiresAt: expires.Unix(), RecoveryDigests: "[]"}
			proposal = map[string]string{"secret": k.Secret(), "uri": k.URL(), "expires_at": expires.Format(time.RFC3339)}
			return tx.orm.Create(&value).Error
		case "confirm":
			if row == nil || row.Active || row.SetupSessionID != actor.id || row.SetupExpiresAt <= now.Unix() {
				return newError(409, "Authenticator setup expired or changed. Start setup again.")
			}
			secret, ok := mfa.Unseal(tx.totpCipher, row.UserID, row.EncryptedSecret)
			if !ok {
				return newError(409, "Authenticator setup cannot be opened. Start setup again.")
			}
			step, ok := mfa.VerifyStep(input.Code, secret, now, 0)
			if !ok {
				return errTOTPInvalid
			}
			codes, hashes := mfa.RecoveryCodes()
			b, e := json.Marshal(hashes)
			if e != nil {
				return e
			}
			recovery = codes
			if e := scoped.Model(&store.WebTOTP{}).Updates(map[string]any{"active": true, "setup_session_id": "", "setup_expires_at": 0, "last_step": step, "recovery_digests": string(b)}).Error; e != nil {
				return e
			}
		case "disable":
			if row == nil || !row.Active {
				return newError(409, "No authenticator is currently enabled.")
			}
			if e := tx.useMFA(ctx, row, input.Code); e != nil {
				return e
			}
			if e := scoped.Delete(&store.WebTOTP{}).Error; e != nil {
				return e
			}
		default:
			return errors.New("unknown authentication operation")
		}
		if e := tx.deleteSessionsForUser(ctx, user.id); e != nil {
			return e
		}
		// This replaces credentials for the authorised session; it does not
		// establish a fresh sign-in or remove an external identity binding.
		issued := time.Now().UTC()
		if !current.expiresAt.After(issued) {
			return errAuthenticationRequired()
		}
		session, csrf, e = tx.issueSessionUntil(ctx, user.id, current.externalIdentityID, issued, current.expiresAt)
		return e
	})
	if e != nil {
		return e
	}
	s.loginGuard.refundAccount(budget)
	if proposal != nil {
		writeJSON(w, 200, proposal)
		return nil
	}
	setAuthCookies(w, s.cfg, session.token, csrf, session.expiresAt)
	if action == "disable" {
		w.WriteHeader(204)
	} else {
		writeJSON(w, 200, map[string][]string{"recovery_codes": recovery})
	}
	return nil
}
