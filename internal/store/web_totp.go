package store

type WebTOTP struct {
	UserID          string `gorm:"column:user_id;type:varchar(36);primaryKey;not null"`
	Active          bool   `gorm:"column:active;type:boolean;not null;default:false"`
	EncryptedSecret string `gorm:"column:encrypted_secret;type:varchar(256);not null"`
	SetupSessionID  string `gorm:"column:setup_session_id;type:varchar(36);not null;default:''"`
	SetupExpiresAt  int64  `gorm:"column:setup_expires_at;not null;default:0"`
	LastStep        int64  `gorm:"column:last_step;not null;default:0"`
	RecoveryDigests string `gorm:"column:recovery_digests;type:text;not null"`
}

func (WebTOTP) TableName() string { return "web_totp" }
