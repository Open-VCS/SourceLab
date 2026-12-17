package store

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"

	"gorm.io/gorm"
)

// EmailVerificationAddressDigest matches the login namespace's case-insensitive
// address normalization. Both verification and delivery must use the same proof.
func EmailVerificationAddressDigest(email string) string {
	sum := sha256.Sum256([]byte("sourcelab:email-address:v1\x00" + strings.ToLower(strings.TrimSpace(email))))
	return hex.EncodeToString(sum[:])
}

// AccountEmailVerification binds a proof to one account and address generation.
// It never duplicates the address or stores a raw challenge code.
type AccountEmailVerification struct {
	UserID         string `gorm:"primaryKey;size:36"`
	Generation     uint64 `gorm:"not null;default:0"`
	AddressDigest  string `gorm:"not null;size:64;default:''"`
	CodeDigest     string `gorm:"not null;size:64;default:''"`
	RequestedUnix  int64  `gorm:"not null;default:0;index"`
	ExpiresUnix    int64  `gorm:"not null;default:0"`
	VerifiedUnix   int64  `gorm:"not null;default:0"`
	FailedAttempts int    `gorm:"not null;default:0"`
}

func (AccountEmailVerification) TableName() string { return "account_email_verifications" }

// InvalidateAccountEmailVerification is part of the transaction changing the
// login identifier. An older proof cannot become valid when an address is
// removed and later set again. Keep the send cooldown across address changes.
func InvalidateAccountEmailVerification(tx *gorm.DB, userID string) error {
	return tx.Model(&AccountEmailVerification{}).Where("user_id = ?", userID).Updates(map[string]any{
		"generation": gorm.Expr("generation + 1"), "address_digest": "", "code_digest": "",
		"expires_unix": 0, "verified_unix": 0, "failed_attempts": 0,
	}).Error
}
