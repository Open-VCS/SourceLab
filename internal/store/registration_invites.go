package store

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"github.com/Open-VCS/SourceLab/internal/websession"
	"gorm.io/gorm"
	"strings"
	"time"
)

const RegistrationInviteLifetime = 24 * time.Hour

var ErrRegistrationInviteInvalid = errors.New("registration invitation unavailable")

type RegistrationInvite struct {
	ID          string `gorm:"size:36;primaryKey"`
	Digest      string `gorm:"size:64;not null;uniqueIndex"`
	Email       string `gorm:"size:254;not null"`
	IssuedBy    string `gorm:"size:36;not null"`
	CreatedUnix int64  `gorm:"not null;index:idx_registration_invites_created"`
	ExpiresUnix int64  `gorm:"not null"`
	UsedUnix    int64  `gorm:"not null"`
	RevokedUnix int64  `gorm:"not null"`
}

func (RegistrationInvite) TableName() string { return "instance_registration_invites" }
func NewRegistrationInviteCode() (string, error) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw[:]), nil
}
func RegistrationInviteDigest(code string) string {
	sum := sha256.Sum256([]byte("instance-registration-invite\x00" + code))
	return hex.EncodeToString(sum[:])
}
func activeRegistrationInvite(db *gorm.DB, code, email string, now time.Time) (*gorm.DB, error) {
	code = strings.TrimSpace(code)
	if !websession.ValidRaw(code) {
		return nil, ErrRegistrationInviteInvalid
	}
	return db.Model(&RegistrationInvite{}).Where("digest = ? AND email = ? AND expires_unix > ? AND used_unix = 0 AND revoked_unix = 0", RegistrationInviteDigest(code), email, now.Unix()), nil
}

// CheckRegistrationInvite avoids password hashing for invalid codes. The account
// write must still consume the invitation atomically.
func CheckRegistrationInvite(db *gorm.DB, code, email string, now time.Time) error {
	q, err := activeRegistrationInvite(db, code, email, now)
	if err != nil {
		return err
	}
	var row RegistrationInvite
	err = q.Select("id").Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrRegistrationInviteInvalid
	}
	return err
}
func ConsumeRegistrationInvite(tx *gorm.DB, code, email string, now time.Time) error {
	q, err := activeRegistrationInvite(tx, code, email, now)
	if err != nil {
		return err
	}
	result := q.Update("used_unix", now.Unix())
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrRegistrationInviteInvalid
	}
	return nil
}
