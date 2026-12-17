package authapi

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/instancemail"
	"github.com/Open-VCS/SourceLab/internal/store"
	"gorm.io/gorm"
)

const (
	emailVerificationPath = "/api/v1/auth/email-verification"
	verificationLife      = 15 * time.Minute
	verificationUserWait  = 60
	verificationSiteWait  = 5
	verificationAttempts  = 6
)

type emailVerificationView struct {
	Available bool   `json:"available"`
	Verified  bool   `json:"verified"`
	Pending   bool   `json:"pending"`
	Reason    string `json:"reason,omitempty"`
}

type verificationCooldown int64

func (verificationCooldown) Error() string {
	return "Wait before requesting another verification code."
}

var errVerificationInvalid = newError(http.StatusUnprocessableEntity, "That verification code is incorrect, expired or no longer valid. Request a new code if needed.")

func (s *server) registerEmailVerification(mux *http.ServeMux) {
	mux.HandleFunc("GET "+emailVerificationPath, s.emailVerificationStatus)
	mux.HandleFunc("POST "+emailVerificationPath+"/request", s.requestEmailVerification)
	mux.HandleFunc("POST "+emailVerificationPath+"/confirm", s.confirmEmailVerification)
}

func (s *server) emailVerificationSettings() (instancemail.Settings, string) {
	cfg := s.instanceManager
	if cfg.ReadOnlyMode() {
		return instancemail.Settings{}, "This instance is read-only."
	}
	if cfg == nil || cfg.Value(instanceconfig.EmailVerificationEnabledKey) != true {
		return instancemail.Settings{}, "This instance has not enabled email verification."
	}
	settings := cfg.SMTPSettings()
	if settings.Address == "" {
		return instancemail.Settings{}, "An administrator must configure the SMTP relay first."
	}
	return settings, ""
}

func readVerificationState(db *gorm.DB, userID string) (store.AccountEmailVerification, error) {
	row := store.AccountEmailVerification{UserID: userID}
	err := db.Where("user_id = ?", userID).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		err = nil
	}
	return row, err
}

func verificationAddressDigest(email string) string {
	sum := sha256.Sum256([]byte("sourcelab:email-address:v1\x00" + normalizedIdentity(email)))
	return hex.EncodeToString(sum[:])
}

func verificationCodeDigest(row store.AccountEmailVerification, code string) string {
	hash := sha256.New()
	_, _ = fmt.Fprintf(hash, "sourcelab:email-verification:v1\x00%s\x00%d\x00%s\x00%s",
		row.UserID, row.Generation, row.AddressDigest, code)
	return hex.EncodeToString(hash.Sum(nil))
}

func (s *server) emailVerificationView(account userRecord, row store.AccountEmailVerification) emailVerificationView {
	_, reason := s.emailVerificationSettings()
	if reason == "" && instancemail.ValidateMailbox(account.email) != nil {
		reason = "Set a valid login email before requesting verification."
	}
	matchesAddress := row.AddressDigest == verificationAddressDigest(account.email)
	return emailVerificationView{
		Available: reason == "", Reason: reason,
		Verified: matchesAddress && row.VerifiedUnix > 0,
		Pending:  matchesAddress && row.CodeDigest != "" && row.ExpiresUnix > time.Now().Unix() && row.FailedAttempts < verificationAttempts,
	}
}

func (s *server) emailVerificationStatus(w http.ResponseWriter, r *http.Request) {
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
	row, err := readVerificationState(private.orm, account.id)
	if err != nil {
		writeTOTPError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, private.emailVerificationView(account, row))
}

// runEmailVerification authorizes the unsafe action, then rechecks the session
// and current account after acquiring the account write lock shared with both
// email change paths. Only issuance takes the global identifier lock, to serialize
// the durable instance cooldown across processes. These locks never cover SMTP.
func (s *server) runEmailVerification(r *http.Request, issuing bool, parse func() error, fn func(*server, userRecord) error) error {
	ctx := r.Context()
	private := *s
	private.orm = s.sessionStore(ctx)
	actor, err := private.authenticatedSession(r)
	if err != nil {
		return err
	}
	public, err := url.Parse(private.cfg.publicURL)
	if err != nil || public.Host == "" {
		return newError(http.StatusServiceUnavailable, "The instance public URL is unavailable.")
	}
	if err := validateOrigin(r, []string{public.Scheme + "://" + public.Host}); err != nil {
		return err
	}
	if r.Header.Get("X-CSRF-Token") == "" {
		return errCSRF()
	}
	if err := validateCSRF(r, actor.csrfDigest); err != nil {
		return err
	}
	if _, reason := private.emailVerificationSettings(); reason != "" {
		return newError(http.StatusForbidden, reason)
	}
	if err := parse(); err != nil {
		return err
	}
	account, err := private.findUserByID(ctx, actor.userID)
	if err != nil {
		return err
	}
	return private.mfaTransactionWithLoginNamespace(ctx, account, issuing, func(tx *server) error {
		current, err := tx.authenticatedSession(r)
		if err != nil || current.id != actor.id || current.userID != account.id {
			return errAuthenticationRequired()
		}
		if _, reason := tx.emailVerificationSettings(); reason != "" {
			return newError(http.StatusForbidden, reason)
		}
		if instancemail.ValidateMailbox(account.email) != nil {
			return newError(http.StatusUnprocessableEntity, "Set a valid login email before requesting verification.")
		}
		return fn(tx, account)
	})
}

func readVerificationRequest(w http.ResponseWriter, r *http.Request, out any) error {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256))
	dec.DisallowUnknownFields()
	if err := dec.Decode(out); err != nil || !errors.Is(dec.Decode(new(any)), io.EOF) {
		return newError(http.StatusBadRequest, "Invalid email verification request.")
	}
	return nil
}

func (s *server) requestEmailVerification(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	var account userRecord
	var row store.AccountEmailVerification
	var code string
	err := s.runEmailVerification(r, true, func() error {
		var input *struct{}
		if err := readVerificationRequest(w, r, &input); err != nil {
			return err
		}
		if input == nil {
			return newError(http.StatusBadRequest, "Invalid email verification request.")
		}
		return nil
	}, func(tx *server, live userRecord) error {
		account = live
		var err error
		code, err = newURLSafeToken()
		if err != nil {
			return err
		}
		row, err = tx.issueVerificationCode(account, code, time.Now().Unix())
		return err
	})
	var cooldown verificationCooldown
	if errors.As(err, &cooldown) {
		w.Header().Set("Retry-After", strconv.FormatInt(int64(cooldown), 10))
		writeTOTPError(w, newError(http.StatusTooManyRequests, cooldown.Error()))
		return
	}
	if err != nil {
		writeTOTPError(w, err)
		return
	}
	// Do not send after the account, its address generation or instance policy
	// changes while preparing. Once SMTP is admitted, a send cannot be recalled;
	// an intervening email change still invalidates the challenge.
	db := s.sessionStore(r.Context())
	var current int64
	err = db.Table("account_email_verifications v").Joins("JOIN users u ON u.id=v.user_id").
		Where("u.id=? AND u.email=? AND u.suspended=FALSE AND v.generation=? AND v.code_digest=? AND v.expires_unix>?",
			account.id, account.email, row.Generation, row.CodeDigest, time.Now().Unix()).Count(&current).Error
	if err != nil {
		writeTOTPError(w, err)
		return
	}
	settings, reason := s.emailVerificationSettings()
	if reason != "" || current != 1 {
		writeTOTPError(w, newError(http.StatusConflict, "Account or verification settings changed. Reload before trying again."))
		return
	}
	if err := instancemail.SendEmailVerification(r.Context(), settings, account.email, code); err != nil {
		// The code stays usable until expiry if a relay accepted it without
		// acknowledging. An HTTP failure never triggers an automatic resend.
		WriteError(w, newError(http.StatusBadGateway, "Could not confirm email acceptance by the relay. Check your inbox before requesting another code."))
		return
	}
	writeJSON(w, http.StatusAccepted, s.emailVerificationView(account, row))
}

func (s *server) issueVerificationCode(account userRecord, code string, now int64) (store.AccountEmailVerification, error) {
	row, err := readVerificationState(s.orm, account.id)
	if err != nil {
		return row, err
	}
	address := verificationAddressDigest(account.email)
	if row.AddressDigest == address && row.VerifiedUnix > 0 {
		return row, newError(http.StatusConflict, "This email is already verified.")
	}
	var latest int64
	if err := s.orm.Model(&store.AccountEmailVerification{}).Select("COALESCE(MAX(requested_unix), 0)").Scan(&latest).Error; err != nil {
		return row, err
	}
	if wait := max(row.RequestedUnix+verificationUserWait, latest+verificationSiteWait) - now; wait > 0 {
		return row, verificationCooldown(wait)
	}
	row.AddressDigest, row.RequestedUnix = address, now
	row.CodeDigest, row.ExpiresUnix = verificationCodeDigest(row, code), now+int64(verificationLife/time.Second)
	row.VerifiedUnix, row.FailedAttempts = 0, 0
	return row, s.orm.Save(&row).Error
}

func (s *server) confirmEmailVerification(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	var verified bool
	var code string
	err := s.runEmailVerification(r, false, func() error {
		var input *struct {
			Code string `json:"code"`
		}
		if err := readVerificationRequest(w, r, &input); err != nil {
			return err
		}
		if input == nil {
			return newError(http.StatusBadRequest, "Invalid email verification request.")
		}
		code = strings.TrimSpace(input.Code)
		return nil
	}, func(tx *server, account userRecord) error {
		var err error
		verified, err = tx.acceptVerificationCode(account, code, time.Now().Unix())
		return err
	})
	if err != nil {
		writeTOTPError(w, err)
		return
	}
	if !verified {
		writeTOTPError(w, errVerificationInvalid)
		return
	}
	writeJSON(w, http.StatusOK, emailVerificationView{Available: true, Verified: true})
}

func (s *server) acceptVerificationCode(account userRecord, code string, now int64) (bool, error) {
	row, err := readVerificationState(s.orm, account.id)
	if err != nil {
		return false, err
	}
	if row.CodeDigest == "" || row.ExpiresUnix <= now || row.FailedAttempts >= verificationAttempts ||
		row.AddressDigest != verificationAddressDigest(account.email) {
		return false, nil
	}
	live := s.orm.Model(&store.AccountEmailVerification{}).
		Where("user_id=? AND generation=? AND code_digest=?", row.UserID, row.Generation, row.CodeDigest)
	if !instancemail.ValidVerificationCode(code) ||
		subtle.ConstantTimeCompare([]byte(row.CodeDigest), []byte(verificationCodeDigest(row, code))) != 1 {
		// Return nil so the failed-attempt counter commits even though the
		// HTTP response will reject the code.
		return false, live.Update("failed_attempts", gorm.Expr("failed_attempts + 1")).Error
	}
	result := live.Updates(map[string]any{"verified_unix": now, "code_digest": "", "expires_unix": 0})
	return result.RowsAffected == 1, result.Error
}
