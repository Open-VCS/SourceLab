package store

// WebPasskey stores the WebAuthn credential record, including its counter
// and backup flags. The credential lookup digest keeps the index bounded on
// all supported databases without truncating authenticator-supplied IDs.
type WebPasskey struct {
	ID         string `gorm:"type:varchar(64);primaryKey"`
	UserID     string `gorm:"type:varchar(36);not null;index"`
	RPID       string `gorm:"type:varchar(253);not null"`
	Name       string `gorm:"type:varchar(64);not null"`
	Credential string `gorm:"type:text;not null"`
	EnrolledAt int64  `gorm:"not null"`
	LastUsedAt int64  `gorm:"not null;default:0"`
}

func (WebPasskey) TableName() string { return "web_passkeys" }

// WebPasskeyChallenge is bound to an HttpOnly browser nonce and, for
// enrollment, the exact authenticated session that supplied fresh proof.
type WebPasskeyChallenge struct {
	ID         string `gorm:"type:varchar(64);primaryKey"`
	Purpose    string `gorm:"type:varchar(12);not null"`
	Binding    string `gorm:"type:varchar(64);not null"`
	Options    string `gorm:"type:text;not null"`
	Name       string `gorm:"type:varchar(64);not null"`
	ValidUntil int64  `gorm:"not null;index"`
}

func (WebPasskeyChallenge) TableName() string { return "web_passkey_challenges" }
