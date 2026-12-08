package mirrorconfig

import (
	"errors"
	"net/url"
	"strings"
	"unicode"
)

// ManagedPeer stores browser-configured metadata and an encrypted credential.
// Its database row is never used as a user-facing response.
type ManagedPeer struct {
	ID            string `gorm:"size:64;primaryKey"`
	RepositoryID  string `gorm:"size:36;not null;index"`
	Label         string `gorm:"size:200;not null"`
	Kind          string `gorm:"size:8;not null"`
	URL           string `gorm:"size:2048;not null"`
	AllowedOrigin string `gorm:"size:255;not null"`
	Branch        string `gorm:"size:255;not null"`
	NativeID      string `gorm:"size:32;not null"`
	Username      string `gorm:"size:1024;not null"`
	LFSOrigins    string `gorm:"type:text;not null"`
	Ciphertext    []byte
}

func (ManagedPeer) TableName() string { return "managed_mirror_peers" }

// ValidateManaged reuses the deployment's URL, path and branch rules, but
// credentials come from the encrypted database, not from a caller-chosen file.
func ValidateManaged(p *Peer, secret string) error {
	if p.CAFile != "" || p.SecretFile != "" || p.LFSURL != "" || len(p.LFSAllowedOrigins) > 16 ||
		len(secret) > 8192 || strings.ContainsFunc(secret, unicode.IsControl) {
		return errors.New("invalid mirror credentials or TLS options")
	}
	u, err := url.Parse(p.URL)
	if err != nil || u.Host == "" {
		return errors.New("enter a valid remote URL")
	}
	p.AllowedOrigin = u.Scheme + "://" + u.Host
	validation := *p
	if secret != "" {
		validation.SecretFile = "/nonexistent-managed-credential"
	}
	if invalid := validation.invalidField(); invalid != "" {
		return errors.New("invalid mirror " + invalid)
	}
	return nil
}
