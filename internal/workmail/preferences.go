package workmail

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/Open-VCS/SourceLab/internal/httpjson"
	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/instancemail"
	"github.com/Open-VCS/SourceLab/internal/store"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

const preferencePath = "/api/v1/user/work/email-notification-preferences"

type preferenceState struct {
	Enabled    bool   `json:"issue_opened"`
	Verified   bool   `json:"verified"`
	CanEnable  bool   `json:"can_enable"`
	CanDisable bool   `json:"can_disable"`
	Reason     string `json:"reason,omitempty"`
}

type mailbox struct {
	Email         string
	Generation    uint64
	AddressDigest string
	VerifiedUnix  int64
}

func (m mailbox) verified() bool {
	return m.VerifiedUnix > 0 && m.AddressDigest == store.EmailVerificationAddressDigest(m.Email) &&
		instancemail.ValidateMailbox(m.Email) == nil
}

func readMailbox(tx *gorm.DB, user string) (mailbox, error) {
	var row mailbox
	err := tx.Table("users u").
		Select("u.email, COALESCE(v.generation,0) AS generation, COALESCE(v.address_digest,'') AS address_digest, COALESCE(v.verified_unix,0) AS verified_unix").
		Joins("LEFT JOIN account_email_verifications v ON v.user_id=u.id").
		Where("u.id=? AND u.suspended=FALSE", user).Take(&row).Error
	return row, err
}

func preferenceFor(tx *gorm.DB, user string, config *instanceconfig.Manager) (preferenceState, error) {
	current, err := readMailbox(tx, user)
	if err != nil {
		return preferenceState{}, err
	}
	var n int64
	err = tx.Model(&store.WorkEmailPreference{}).
		Where("user_id=? AND event_kind=? AND email_generation=?", user, IssueOpened, current.Generation).Count(&n).Error
	reason := PauseReason(config)
	verified := current.verified()
	if reason == "" && !verified {
		reason = "Verify your current email in Preferences before enabling email."
	}
	return preferenceState{Enabled: n == 1 && verified, Verified: verified, CanEnable: reason == "", CanDisable: !config.ReadOnlyMode(), Reason: reason}, err
}

var errNotEligible = errors.New("email preference not eligible")

func changePreference(db *gorm.DB, user string, enabled bool, config *instanceconfig.Manager) error {
	return db.Transaction(func(tx *gorm.DB) error {
		// Serialize with both email change paths and concurrent preference
		// changes before reading a repeatable-read snapshot on InnoDB.
		if err := tx.Exec("UPDATE users SET id=id WHERE id=?", user).Error; err != nil {
			return err
		}
		current, err := readMailbox(tx, user)
		if err != nil {
			return err
		}
		if !enabled {
			return tx.Where("user_id=? AND event_kind=?", user, IssueOpened).Delete(&store.WorkEmailPreference{}).Error
		}
		// Same-value saves never invalidate already queued work.
		var existing store.WorkEmailPreference
		old := tx.Where("user_id=? AND event_kind=?", user, IssueOpened).Take(&existing).Error
		if old == nil && current.verified() && existing.EmailGeneration == current.Generation {
			return nil
		}
		if old != nil && !errors.Is(old, gorm.ErrRecordNotFound) {
			return old
		}
		if PauseReason(config) != "" || !current.verified() {
			return errNotEligible
		}
		return tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "user_id"}, {Name: "event_kind"}},
			DoUpdates: clause.AssignmentColumns([]string{"generation", "email_generation"}),
		}).Create(&store.WorkEmailPreference{
			UserID: user, EventKind: IssueOpened, Generation: uuid.NewString(), EmailGeneration: current.Generation,
		}).Error
	})
}

// RegisterPreferences uses the shared session/Origin/CSRF authorizer.
func RegisterPreferences(mux *http.ServeMux, db *gorm.DB, config *instanceconfig.Manager,
	userID func(*http.Request) (string, error), writeAuthError func(http.ResponseWriter, error),
) {
	handle := func(change bool) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "private, no-store")
			user, err := userID(r)
			if err != nil {
				writeAuthError(w, err)
				return
			}
			if user == "" {
				httpjson.WriteError(w, http.StatusUnauthorized, "authentication required")
				return
			}
			q := db.WithContext(r.Context()).Session(&gorm.Session{Logger: logger.Discard})
			if change {
				if config.ReadOnlyMode() {
					httpjson.WriteError(w, http.StatusForbidden, "This instance is read-only.")
					return
				}
				var in struct {
					Enabled *bool `json:"enabled"`
				}
				dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 128))
				dec.DisallowUnknownFields()
				if err := dec.Decode(&in); err != nil || in.Enabled == nil || !errors.Is(dec.Decode(new(any)), io.EOF) {
					httpjson.WriteError(w, http.StatusBadRequest, "Provide an enabled boolean.")
					return
				}
				if err := changePreference(q, user, *in.Enabled, config); err != nil {
					if errors.Is(err, errNotEligible) {
						httpjson.WriteError(w, http.StatusConflict, "Email is paused or the current address is not verified. Reload Preferences.")
					} else {
						httpjson.WriteError(w, http.StatusServiceUnavailable, "Could not save email preferences.")
					}
					return
				}
			}
			view, err := preferenceFor(q, user, config)
			if err != nil {
				httpjson.WriteError(w, http.StatusServiceUnavailable, "Could not load email preferences.")
				return
			}
			httpjson.WriteJSON(w, http.StatusOK, view)
		}
	}
	mux.HandleFunc("GET "+preferencePath, handle(false))
	mux.HandleFunc("PUT "+preferencePath+"/issue-opened", handle(true))
}
