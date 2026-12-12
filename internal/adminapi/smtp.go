package adminapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/Open-VCS/VersionLab/internal/instancemail"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

const smtpTestInterval = time.Minute
const smtpTestTimestamp = "2006-01-02T15:04:05.000000000Z"

var errSMTPTestThrottled = errors.New("smtp test is on cooldown")
var errSMTPTestAccount = errors.New("administrator account unavailable")
var errSMTPTestRecipient = errors.New("smtp test recipient mismatch")

func (s *server) testSMTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	actor, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	var input struct {
		ConfirmEmail string `json:"confirm_email"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&input) != nil || !errors.Is(decoder.Decode(new(json.RawMessage)), io.EOF) {
		writeError(w, http.StatusBadRequest, "invalid SMTP test request")
		return
	}
	if instancemail.ValidateMailbox(input.ConfirmEmail) != nil {
		writeError(w, http.StatusUnprocessableEntity, "confirm a valid email address on your own administrator account")
		return
	}
	if s.opts.Configuration == nil {
		writeError(w, http.StatusServiceUnavailable, "instance configuration is unavailable")
		return
	}
	settings := s.opts.Configuration.SMTPSettings()
	if settings.Address == "" {
		writeError(w, http.StatusConflict, "configure the SMTP relay in versionlab.toml or your deployment environment first")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	if err := s.reserveSMTPTest(ctx, actor, input.ConfirmEmail); err != nil {
		switch {
		case errors.Is(err, errSMTPTestRecipient):
			writeError(w, http.StatusConflict, "your account email has changed; reload and confirm its current address")
		case errors.Is(err, errSMTPTestThrottled):
			w.Header().Set("Retry-After", "60")
			writeError(w, http.StatusTooManyRequests, "wait one minute between SMTP test attempts")
		case errors.Is(err, errSMTPTestAccount):
			writeError(w, http.StatusForbidden, "active administrator access required")
		default:
			writeError(w, http.StatusServiceUnavailable, "could not reserve the SMTP test; check the instance database")
		}
		return
	}
	if err := instancemail.SendTest(ctx, settings, input.ConfirmEmail); err != nil {
		// The transport returns only fixed diagnostic categories; it never
		// includes SMTP replies, credentials, addresses, message bodies or paths.
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// A durable singleton timestamp caps manual test traffic across administrators
// and replicas, including failed attempts. Never hold a transaction open while
// waiting for a relay, and never record recipients in the cooldown row.
func (s *server) reserveSMTPTest(ctx context.Context, actor, confirmation string) error {
	const key = "instance.smtp_test_cooldown"
	now := s.now().UTC()
	return s.orm.WithContext(ctx).Session(&gorm.Session{Logger: logger.Discard}).Transaction(func(tx *gorm.DB) error {
		if err := tx.Table("app_metadata").Clauses(clause.OnConflict{
			Columns: []clause.Column{{Name: "key"}}, DoNothing: true,
		}).Create(map[string]any{
			"key": key, "value": "", "updated_at": time.Unix(0, 0).UTC().Format(smtpTestTimestamp),
		}).Error; err != nil {
			return err
		}
		limited := tx.Table("app_metadata").
			Where(clause.Eq{Column: clause.Column{Name: "key"}, Value: key}).
			Where("updated_at <= ?", now.Add(-smtpTestInterval).Format(smtpTestTimestamp)).
			Update("updated_at", now.Format(smtpTestTimestamp))
		if limited.Error != nil {
			return limited.Error
		}
		var account struct{ Email string }
		err := tx.Table("users").Clauses(clause.Locking{Strength: "UPDATE"}).Select("email").
			Where("id = ? AND is_admin = ? AND suspended = ?", actor, true, false).Take(&account).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return errSMTPTestAccount
		}
		if err != nil {
			return err
		}
		if account.Email != confirmation {
			return errSMTPTestRecipient
		}
		if limited.RowsAffected != 1 {
			return errSMTPTestThrottled
		}
		return nil
	})
}
