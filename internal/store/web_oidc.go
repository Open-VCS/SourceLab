package store

// WebOIDCIdentity ties a stable external issuer/client/subject to exactly one
// existing local account. Digests avoid persisting provider account details
// and preserve case-sensitive identity on case-insensitive SQL engines.
type WebOIDCIdentity struct {
	ID      string `gorm:"type:varchar(36);primaryKey"`
	UserID  string `gorm:"type:varchar(36);not null;uniqueIndex"`
	Realm   string `gorm:"type:char(64);not null"`
	Subject string `gorm:"type:char(64);not null;uniqueIndex"`
}

func (WebOIDCIdentity) TableName() string { return "web_oidc_identities" }

// WebOIDCFlow is short-lived. Only browser-held random tokens can claim a
// flow. Neither remote tokens, credentials nor provider profiles are stored.
type WebOIDCFlow struct {
	ID          string `gorm:"type:char(64);primaryKey"`
	Binding     string `gorm:"type:char(64);not null"`
	Realm       string `gorm:"type:char(64);not null"`
	Action      string `gorm:"type:varchar(12);not null"`
	UserID      string `gorm:"type:varchar(36);not null"`
	SessionID   string `gorm:"type:varchar(36);not null"`
	IdentityID  string `gorm:"type:varchar(36);not null"`
	Nonce       string `gorm:"type:varchar(64);not null"`
	Verifier    string `gorm:"type:varchar(128);not null"`
	LocalProof  string `gorm:"type:char(64);not null"`
	ExpiresUnix int64  `gorm:"not null;index"`
	TokenExpiry int64  `gorm:"not null"`
	Pending     bool   `gorm:"not null;default:false"`
	Subject     string `gorm:"type:char(64);not null"`
}

func (WebOIDCFlow) TableName() string { return "web_oidc_flows" }
