package authapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/mail"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Open-VCS/SourceLab/internal/clientip"
	"github.com/Open-VCS/SourceLab/internal/store"
)

type accountCredentialStatus struct {
	HasLocalPassword bool `json:"has_local_password"`
	RequiresFactor   bool `json:"requires_factor"`
}

type accountCredentialChange struct {
	CurrentPassword string  `json:"current_password"`
	Factor          string  `json:"code"`
	Email           *string `json:"email,omitempty"`
	Password        *string `json:"new_password,omitempty"`
}

// SourceLab's login is case-insensitive. Accept an address only (not display
// names, comments, quoted local parts or internationalized mailbox syntax).
// Keep this equivalent to the browser account schema's email grammar.
var loginAddress = regexp.MustCompile(`^[a-z0-9_'+-]+(?:[.][a-z0-9_'+-]+)*@(?:[a-z0-9](?:[a-z0-9-]*[a-z0-9])?[.])+[a-z]{2,63}$`)

func validLoginAddress(value string) bool {
	local, domain, found := strings.Cut(value, "@")
	if !found || strings.HasSuffix(local, "'") || len(local) > 64 || len(value) > 254 || !loginAddress.MatchString(value) {
		return false
	}
	for _, label := range strings.Split(domain, ".") {
		if len(label) > 63 {
			return false
		}
	}
	address, err := mail.ParseAddress(value)
	return err == nil && address.Address == value && address.Name == ""
}

func hasLocalPassword(account userRecord) bool {
	return strings.HasPrefix(account.passwordHash, "$argon2id$")
}

func (s *server) registerAccountCredentials(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/auth/credentials", s.accountCredentialsStatus)
	mux.HandleFunc("PATCH /api/v1/auth/credentials", s.updateAccountCredentials)
}

func (s *server) accountCredentialsStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	ctx := r.Context()
	private := *s
	private.orm = s.sessionStore(ctx)
	actor, err := private.authenticatedSession(r)
	if err != nil {
		writeTOTPError(w, err)
		return
	}
	account, err := private.findUserByID(ctx, actor.userID)
	if err != nil {
		writeTOTPError(w, err)
		return
	}
	factor, err := private.state(ctx, account.id)
	if err != nil {
		writeTOTPError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, accountCredentialStatus{HasLocalPassword: hasLocalPassword(account), RequiresFactor: factor != nil && factor.Active})
}

func (s *server) updateAccountCredentials(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	if err := s.changeAccountCredentials(w, r); err != nil {
		writeTOTPError(w, err)
	}
}

func (s *server) changeAccountCredentials(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	private := *s
	private.orm = s.sessionStore(ctx)
	actor, err := private.authenticatedSession(r)
	if err != nil {
		return err
	}
	if err := validateOrigin(r, private.cfg.allowedOrigins); err != nil {
		return err
	}
	if err := validateCSRF(r, actor.csrfDigest); err != nil {
		return err
	}
	if wait := s.loginGuard.takeClient(clientip.LoginKey(r, s.loginProxies)); wait > 0 {
		s.loginGuard.deny(w, wait)
		return nil
	}
	var input *accountCredentialChange
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, loginMaxBody))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil || input == nil || !errors.Is(decoder.Decode(new(any)), io.EOF) {
		return newError(http.StatusBadRequest, "Invalid account credentials request.")
	}
	if (input.Email == nil) == (input.Password == nil) {
		return errInvalidOperation("change either the email or the password, not both")
	}
	if input.CurrentPassword == "" {
		return errInvalidOperation("enter your current password")
	}
	account, err := private.findUserByID(ctx, actor.userID)
	if err != nil {
		return err
	}
	if !hasLocalPassword(account) {
		return newError(http.StatusConflict, "This account does not have a local password. Manage sign-in through your identity provider or contact an administrator.")
	}

	var updatedEmail string
	if input.Email != nil {
		updatedEmail = normalizedIdentity(*input.Email)
		if !validLoginAddress(updatedEmail) {
			return errInvalidOperation("enter a valid email address")
		}
		if updatedEmail == normalizedIdentity(account.email) {
			return errInvalidOperation("enter a different login email")
		}
	}
	if input.Password != nil {
		if len(*input.Password) > 1024 || utf8.RuneCountInString(*input.Password) < 12 || strings.ContainsRune(*input.Password, 0) {
			return errInvalidOperation("use at least 12 characters and at most 1024 UTF-8 bytes for your new password")
		}
		if *input.Password == input.CurrentPassword {
			return errInvalidOperation("enter a different password")
		}
	}

	select {
	case s.loginGuard.slots <- struct{}{}:
	default:
		s.loginGuard.deny(w, time.Second)
		return nil
	}
	budget := s.loginGuard.hash("account:" + account.id)
	if wait := s.loginGuard.takeAccount(budget); wait > 0 {
		<-s.loginGuard.slots
		s.loginGuard.deny(w, wait)
		return nil
	}
	var hash string
	verified, err := func() (bool, error) {
		defer func() { <-s.loginGuard.slots }()
		ok, err := verifyPassword(input.CurrentPassword, account.passwordHash)
		input.CurrentPassword = ""
		if err != nil || !ok || input.Password == nil {
			return ok, err
		}
		hash, err = hashPassword(*input.Password)
		input.Password = nil
		return true, err
	}()
	if err != nil {
		return err
	}
	if !verified {
		return errInvalidCredentials()
	}

	// Rotate rather than retain the current raw credentials. Preserve its
	// expiration and external-provider binding so local proof never weakens
	// the established session's lifetime or provider revocation contract.
	token, err := newSessionToken()
	if err != nil {
		return err
	}
	csrf, err := newCSRFToken()
	if err != nil {
		return err
	}
	err = private.mfaTransactionWithLoginNamespace(ctx, account, updatedEmail != "", func(tx *server) error {
		// Use the same under-lock actor check as security-sensitive OIDC links.
		if err := tx.currentOIDCActor(r, actor); err != nil {
			return err
		}
		factor, err := tx.state(ctx, account.id)
		if err != nil {
			return err
		}
		if factor != nil && factor.Active {
			if input.Factor == "" {
				return errTOTPRequired
			}
			if err := tx.useMFA(ctx, factor, input.Factor); err != nil {
				return err
			}
		}
		fields := map[string]any{"password_hash": hash}
		if updatedEmail != "" {
			if err := store.CheckAccountIdentifierWrite(tx.orm, account.id, updatedEmail, ""); err != nil {
				if errors.Is(err, store.ErrAccountIdentifierTaken) {
					return errLoginEmailUnavailable()
				}
				return err
			}
			fields = map[string]any{"email": updatedEmail}
		}
		result := tx.orm.Model(&userRow{}).Where("id = ?", account.id).Updates(fields)
		if result.Error != nil && isUniqueViolation(result.Error) {
			return errLoginEmailUnavailable()
		}
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return errAuthenticationRequired()
		}
		if err := tx.deleteSessionsForUser(ctx, account.id); err != nil {
			return err
		}
		now := time.Now().UTC()
		if !actor.expiresAt.After(now) {
			return errAuthenticationRequired()
		}
		return tx.createSessionUntil(ctx, account.id, token, csrf, actor.externalIdentityID, now, actor.expiresAt)
	})
	if err != nil {
		return err
	}
	s.loginGuard.refundAccount(budget)
	setAuthCookies(w, s.cfg, token, csrf, actor.expiresAt)
	if updatedEmail != "" {
		account.email = updatedEmail
	}
	writeJSON(w, http.StatusOK, authResponse{User: userResponseFrom(account)})
	return nil
}

func errLoginEmailUnavailable() *Error {
	return newError(http.StatusConflict, "That login email is unavailable.")
}
