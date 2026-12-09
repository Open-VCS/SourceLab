// Package repometadata defines a read capability limited to one repository's
// basic web metadata. Its bearer is not a web session or a Lore credential.
package repometadata

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"strings"

	"github.com/google/uuid"
)

const Prefix = "sl_repo_metadata_"
const Scope = "repository:metadata:read"

type Credential struct {
	ID           string `gorm:"type:varchar(36);primaryKey"`
	RepositoryID string `gorm:"type:varchar(36);not null;index:idx_repo_metadata_token_repo"`
	ActorID      string `gorm:"type:varchar(36);not null"`
	Name         string `gorm:"type:varchar(100);not null"`
	Digest       string `gorm:"type:varchar(64);not null" json:"-"`
	CreatedAt    int64  `gorm:"not null;autoCreateTime:false"`
	ExpiresAt    int64  `gorm:"not null"`
	RevokedAt    int64  `gorm:"not null;default:0"`
}

func (Credential) TableName() string { return "repository_metadata_tokens" }

type Metadata struct {
	ID               string `json:"id"`
	Owner            string `json:"owner"`
	Slug             string `json:"slug"`
	Description      string `json:"description"`
	Visibility       string `json:"visibility"`
	LoreRepositoryID string `json:"lore_repository_id,omitempty"`
	LoreRemoteURL    string `json:"lore_remote_url,omitempty"`
	CreatedAt        string `json:"created_at"`
}

func Path(id string) string { return "/api/v1/repos/" + id + "/metadata" }

func IsID(id string) bool {
	u, err := uuid.Parse(id)
	return err == nil && u != uuid.Nil && u.String() == id
}

func Issue() (id, secret, digest string, err error) {
	id = uuid.NewString()
	var entropy [32]byte
	if _, err = rand.Read(entropy[:]); err != nil {
		return "", "", "", err
	}
	secret = Prefix + id + "." + base64.RawURLEncoding.EncodeToString(entropy[:])
	sum := sha256.Sum256([]byte(secret))
	return id, secret, hex.EncodeToString(sum[:]), nil
}

func Parse(raw string) (id string, ok bool) {
	if len(raw) != len(Prefix)+36+1+43 || !strings.HasPrefix(raw, Prefix) {
		return "", false
	}
	id, encoded, found := strings.Cut(raw[len(Prefix):], ".")
	entropy, err := base64.RawURLEncoding.Strict().DecodeString(encoded)
	return id, found && IsID(id) && err == nil && len(entropy) == 32
}

func Matches(secret, digest string) bool {
	want := sha256.Sum256([]byte(secret))
	got, err := hex.DecodeString(digest)
	return err == nil && subtle.ConstantTimeCompare(got, want[:]) == 1
}
