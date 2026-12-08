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
	// Restricted identifies self-service destinations. Legacy destinations
	// were all registered by a trusted instance administrator; retain them.
	Restricted bool `gorm:"not null;default:false"`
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
	// Browser Git destinations can leave the branch to their mappings.
	// Operator-managed manifests still require a pinned branch.
	if validation.Kind == "git" && validation.Branch == "" {
		validation.Branch = "main"
	}
	if secret != "" {
		validation.SecretFile = "/nonexistent-managed-credential"
	}
	if invalid := validation.invalidField(); invalid != "" {
		return errors.New("invalid mirror " + invalid)
	}
	return nil
}

const (
	TrustedLoreOriginsKey = "mirroring.trusted_lore_origins"
	TrustedGitOriginsKey  = "mirroring.trusted_private_git_origins"
)

// Trusted mirror origins are exact, with no path or credentials. A Lore
// origin must include a port and implies trust of native service discovery.
func ValidateTrustedLoreOrigins(values []string) error {
	return validateTrustedOrigins(values, "lores")
}

func ValidateTrustedGitOrigins(values []string) error {
	return validateTrustedOrigins(values, "https")
}

func validateTrustedOrigins(values []string, scheme string) error {
	if len(values) > 64 {
		return errors.New("at most 64 trusted origins are supported")
	}
	for _, raw := range values {
		u := parseEndpoint(raw, scheme)
		if u == nil || u.Path != "" && u.Path != "/" {
			return errors.New("each trusted origin must use " + scheme + "://host:port with no repository path, query or credentials")
		}
	}
	return nil
}

func IsTrustedLoreOrigin(raw string, candidates []string) bool {
	return isTrustedOrigin(raw, candidates, "lores")
}

func IsTrustedGitOrigin(raw string, candidates []string) bool {
	return isTrustedOrigin(raw, candidates, "https")
}

func isTrustedOrigin(raw string, candidates []string, scheme string) bool {
	target := parseEndpoint(raw, scheme)
	if target == nil || target.Path != "" && target.Path != "/" {
		return false
	}
	for _, value := range candidates {
		u := parseEndpoint(value, scheme)
		if u != nil && (u.Path == "" || u.Path == "/") && endpointOrigin(target) == endpointOrigin(u) {
			return true
		}
	}
	return false
}
