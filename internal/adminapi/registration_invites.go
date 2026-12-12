package adminapi

import (
	"encoding/json"
	"errors"
	"github.com/Open-VCS/VersionLab/internal/accountnamespace"
	"github.com/Open-VCS/VersionLab/internal/instance"
	"github.com/Open-VCS/VersionLab/internal/store"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"io"
	"net/http"
	"strings"
)

const registrationInvitePageSize = 30

type registrationInviteResponse struct {
	ID          string `json:"id"`
	Email       string `json:"email"`
	Status      string `json:"status"`
	CreatedUnix int64  `json:"created_unix"`
	ExpiresUnix int64  `json:"expires_unix"`
}

func registrationInviteSummary(row store.RegistrationInvite, now int64) registrationInviteResponse {
	status := "active"
	switch {
	case row.UsedUnix != 0:
		status = "used"
	case row.RevokedUnix != 0:
		status = "revoked"
	case row.ExpiresUnix <= now:
		status = "expired"
	}
	return registrationInviteResponse{row.ID, row.Email, status, row.CreatedUnix, row.ExpiresUnix}
}
func (s *server) listRegistrationInvites(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	db := s.orm.WithContext(r.Context()).Session(&gorm.Session{Logger: logger.Discard})
	settings, err := instance.Policy(r.Context(), db, s.opts.Configuration)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "could not read instance registration policy")
		return
	}
	q := db.Model(&store.RegistrationInvite{})
	if cursor := r.URL.Query().Get("before"); cursor != "" {
		if !isUUID(cursor) {
			writeError(w, 400, "invalid invitation cursor")
			return
		}
		var anchor store.RegistrationInvite
		err := db.Select("created_unix").Where("id = ?", cursor).Take(&anchor).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeError(w, 400, "invalid invitation cursor")
			return
		}
		if err != nil {
			writeError(w, 500, "could not load registration invitations")
			return
		}
		q = q.Where("(created_unix < ? OR (created_unix = ? AND id < ?))", anchor.CreatedUnix, anchor.CreatedUnix, cursor)
	}
	var records []store.RegistrationInvite
	if err := q.Select("id, email, created_unix, expires_unix, used_unix, revoked_unix").Order("created_unix DESC, id DESC").Limit(registrationInvitePageSize + 1).Find(&records).Error; err != nil {
		writeError(w, 500, "could not load registration invitations")
		return
	}
	var next *string
	if len(records) > registrationInvitePageSize {
		records = records[:registrationInvitePageSize]
		next = &records[len(records)-1].ID
	}
	rows := make([]registrationInviteResponse, 0, len(records))
	now := s.now().Unix()
	for _, row := range records {
		rows = append(rows, registrationInviteSummary(row, now))
	}
	writeJSON(w, 200, struct {
		Items              []registrationInviteResponse `json:"items"`
		NextBefore         *string                      `json:"next_before"`
		PublicRegistration bool                         `json:"public_registration"`
		InvitationsEnabled bool                         `json:"invitations_enabled"`
	}{rows, next, settings.AllowPublicRegistration, settings.AllowInvitationRegistration})
}

var errInviteAdminUnavailable = errors.New("instance administrator unavailable")
var errInvitePolicyDisabled = errors.New("registration invitations are disabled")
var errInviteNotActive = errors.New("registration invitation is no longer active")

func (s *server) withInviteAuthority(r *http.Request, actor string, mutate func(*gorm.DB) error) error {
	return s.orm.WithContext(r.Context()).Session(&gorm.Session{Logger: logger.Discard}).Transaction(func(tx *gorm.DB) error {
		if err := store.LockInstanceAdminLifecycle(tx); err != nil {
			return err
		}
		var row adminUserRow
		if err := tx.Select("id, is_admin, suspended").Where("id = ?", actor).Take(&row).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return errInviteAdminUnavailable
			}
			return err
		}
		if !row.IsAdmin || row.Suspended {
			return errInviteAdminUnavailable
		}
		return mutate(tx)
	})
}
func (s *server) createRegistrationInvite(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	actor, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	var in struct {
		Email string `json:"email"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10))
	dec.DisallowUnknownFields()
	if dec.Decode(&in) != nil || !errors.Is(dec.Decode(new(json.RawMessage)), io.EOF) {
		writeError(w, 400, "invalid invitation request")
		return
	}
	email := strings.ToLower(strings.TrimSpace(in.Email))
	if !accountnamespace.ValidLoginEmail(email) {
		writeError(w, 422, "enter a valid sign-in email address")
		return
	}
	code, err := store.NewRegistrationInviteCode()
	if err != nil {
		writeInviteError(w, err)
		return
	}
	now := s.now()
	row := store.RegistrationInvite{ID: uuid.NewString(), Digest: store.RegistrationInviteDigest(code), Email: email, IssuedBy: actor, CreatedUnix: now.Unix()}
	err = s.withInviteAuthority(r, actor, func(tx *gorm.DB) error {
		policy, err := instance.Policy(r.Context(), tx, s.opts.Configuration)
		if err != nil {
			return err
		}
		if !policy.AllowInvitationRegistration {
			return errInvitePolicyDisabled
		}
		row.ExpiresUnix = now.Add(s.opts.Configuration.RegistrationInvitationLifetime()).Unix()
		return tx.Create(&row).Error
	})
	if err != nil {
		writeInviteError(w, err)
		return
	}
	// This response is the only place the raw invitation is returned.
	writeJSON(w, 201, struct {
		registrationInviteResponse
		Code string `json:"code"`
	}{registrationInviteSummary(row, now.Unix()), code})
}
func (s *server) revokeRegistrationInvite(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	actor, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	id := r.PathValue("invite_id")
	if !isUUID(id) {
		writeError(w, 400, "invalid invitation ID")
		return
	}
	err := s.withInviteAuthority(r, actor, func(tx *gorm.DB) error {
		now := s.now().Unix()
		result := tx.Model(&store.RegistrationInvite{}).Where("id = ? AND used_unix = 0 AND revoked_unix = 0 AND expires_unix > ?", id, now).Update("revoked_unix", now)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return errInviteNotActive
		}
		return nil
	})
	if err != nil {
		writeInviteError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
func writeInviteError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errInviteAdminUnavailable):
		writeError(w, 403, "active instance administrator required")
	case errors.Is(err, errInvitePolicyDisabled):
		writeError(w, 409, "enable Registration invitations in Server settings to create an invitation")
	case errors.Is(err, errInviteNotActive):
		writeError(w, 409, "the invitation is not active; reload the list")
	default:
		writeError(w, 500, "could not change the registration invitation")
	}
}
