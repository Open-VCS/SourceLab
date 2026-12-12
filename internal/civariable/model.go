// Package civariable owns repository variable validation and secure delivery.
// Persistent records and runner payloads intentionally use different types.
package civariable

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"github.com/Open-VCS/VersionLab/internal/brandmigration"
	"regexp"
	"strings"
	"unicode/utf8"
)

const (
	KindVariable = "variable"
	KindFile     = "file"

	Visible = "visible"
	Masked  = "masked"
	Hidden  = "masked_and_hidden"

	MaxVariables = 64
	MaxValue     = 8 << 10
	MaxPayload   = 32 << 10
)

var ErrUnavailable = errors.New("CI/CD variable encryption is unavailable")
var ErrInvalid = errors.New("invalid CI/CD variable")
var validName = regexp.MustCompile(`^[A-Z_][A-Z0-9_]{0,127}$`)

// Record contains no clear-text field. Repository identity and all execution
// authority are authenticated as associated data, not only as database columns.
type Record struct {
	RepositoryID string `gorm:"type:varchar(36);primaryKey" json:"-"`
	Name         string `gorm:"column:variable_name;type:varchar(128);primaryKey" json:"-"`
	Kind         string `gorm:"type:varchar(16);not null" json:"-"`
	Visibility   string `gorm:"type:varchar(24);not null" json:"-"`
	Protected    bool   `gorm:"not null" json:"-"`
	Expand       bool   `gorm:"not null" json:"-"`
	Description  string `gorm:"type:varchar(512);not null;default:''" json:"-"`
	Ciphertext   string `gorm:"type:text;not null" json:"-"`
}

func (Record) TableName() string { return "ci_repository_variables" }

type Definition struct {
	Key         string `json:"key"`
	Kind        string `json:"kind"`
	Visibility  string `json:"visibility"`
	Protected   bool   `json:"protected"`
	Expand      bool   `json:"expand"`
	Description string `json:"description,omitempty"`
	Value       string `json:"value"`
}

type View struct {
	Key         string  `json:"key"`
	Kind        string  `json:"kind"`
	Visibility  string  `json:"visibility"`
	Protected   bool    `json:"protected"`
	Expand      bool    `json:"expand"`
	Description string  `json:"description,omitempty"`
	Value       *string `json:"value,omitempty"`
}

func AdminView(d Definition) View {
	v := View{Key: d.Key, Kind: d.Kind, Visibility: d.Visibility, Protected: d.Protected, Expand: d.Expand, Description: d.Description}
	if d.Visibility != Hidden {
		v.Value = &d.Value
	}
	return v
}

type Payload struct {
	Key   string `json:"key"`
	Value string `json:"value"`
	Kind  string `json:"kind"`
	Mask  bool   `json:"mask"`
}

func ValidateKey(key string) error {
	if !validName.MatchString(key) || strings.HasPrefix(key, "VERSIONLAB_") || strings.HasPrefix(key, brandmigration.EnvPrefix) ||
		strings.HasPrefix(key, "CI_") || strings.HasPrefix(key, "LORE_") ||
		strings.HasPrefix(key, "LD_") || strings.HasPrefix(key, "BASH_FUNC_") || reservedBootstrapKey(key) {
		return fmt.Errorf("%w: use 1–128 uppercase letters, digits or underscores, starting with a letter or underscore; runtime and bootstrap keys are reserved", ErrInvalid)
	}
	return nil
}

func reservedBootstrapKey(key string) bool {
	switch key {
	case "PATH", "HOME", "IFS", "ENV", "BASH_ENV", "CDPATH", "SHELLOPTS", "BASHOPTS", "PS4", "TMPDIR", "PWD", "OLDPWD":
		return true
	default:
		return false
	}
}

func (d Definition) Validate() error {
	if err := ValidateKey(d.Key); err != nil {
		return err
	}
	if d.Kind != KindVariable && d.Kind != KindFile {
		return fmt.Errorf("%w: choose Variable or File", ErrInvalid)
	}
	if d.Visibility != Visible && d.Visibility != Masked && d.Visibility != Hidden {
		return fmt.Errorf("%w: choose Visible, Masked or Masked and hidden", ErrInvalid)
	}
	if !utf8.ValidString(d.Description) || len(d.Description) > 512 || strings.ContainsRune(d.Description, 0) {
		return fmt.Errorf("%w: enter a description of at most 512 UTF-8 bytes without NUL characters", ErrInvalid)
	}
	if !utf8.ValidString(d.Value) || len(d.Value) > MaxValue || strings.ContainsRune(d.Value, 0) {
		return fmt.Errorf("%w: enter at most 8 KiB of UTF-8 text without NUL characters", ErrInvalid)
	}
	if d.Visibility != Visible && !d.Expand {
		return validateMaskedValue(d.Value)
	}
	return nil
}

func validateMaskedValue(value string) error {
	// File variables can carry multiline text. Require enough literal bytes
	// for redaction to be useful; this is not a defense against a malicious job.
	if len(value) < 8 {
		return fmt.Errorf("%w: masked values must contain at least eight bytes", ErrInvalid)
	}
	return nil
}

type Vault struct{ aead cipher.AEAD }

func NewVault(key []byte) *Vault {
	if len(key) == 0 {
		return nil
	}
	hash := sha256.New()
	hash.Write([]byte(brandmigration.CIVariableEncryptionContext))
	hash.Write(key)
	block, err := aes.NewCipher(hash.Sum(nil))
	if err != nil {
		return nil
	}
	aead, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return nil
	}
	return &Vault{aead: aead}
}

func (v *Vault) Available() bool { return v != nil && v.aead != nil }

func (v *Vault) Seal(repository string, d Definition) (Record, error) {
	if !v.Available() || repository == "" {
		return Record{}, ErrUnavailable
	}
	if err := d.Validate(); err != nil {
		return Record{}, err
	}
	row := Record{RepositoryID: repository, Name: d.Key, Kind: d.Kind, Visibility: d.Visibility, Protected: d.Protected, Expand: d.Expand, Description: d.Description}
	row.Ciphertext = base64.RawStdEncoding.EncodeToString(v.aead.Seal(nil, nil, []byte(d.Value), row.aad()))
	return row, nil
}

func (v *Vault) Open(row Record) (Definition, error) {
	if !v.Available() || row.RepositoryID == "" {
		return Definition{}, ErrUnavailable
	}
	payload, err := base64.RawStdEncoding.DecodeString(row.Ciphertext)
	if err != nil {
		return Definition{}, ErrUnavailable
	}
	raw, err := v.aead.Open(nil, nil, payload, row.aad())
	if err != nil {
		return Definition{}, ErrUnavailable
	}
	d := Definition{Key: row.Name, Kind: row.Kind, Visibility: row.Visibility, Protected: row.Protected, Expand: row.Expand, Description: row.Description, Value: string(raw)}
	if err := d.Validate(); err != nil {
		return Definition{}, ErrUnavailable
	}
	return d, nil
}

func (r Record) aad() []byte {
	return []byte(fmt.Sprintf("%s\x00%s\x00%s\x00%s\x00%t\x00%t\x00%s",
		r.RepositoryID, r.Name, r.Kind, r.Visibility, r.Protected, r.Expand, r.Description))
}
