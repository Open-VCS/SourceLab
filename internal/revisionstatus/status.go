// Package revisionstatus defines persisted revision report records and their
// dedicated credentials. These credentials are not SourceLab or Lore sessions.
package revisionstatus

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/google/uuid"
)

type Credential struct {
	ID                string `gorm:"type:varchar(36);primaryKey"`
	RepositoryID      string `gorm:"type:varchar(36);not null;index:idx_status_credentials_repository"`
	ActorID           string `gorm:"type:varchar(36);not null"`
	ServiceIdentityID string `gorm:"type:varchar(36);not null;default:''"`
	Context           string `gorm:"column:status_context;type:varchar(80);not null"`
	Digest            string `gorm:"type:varchar(64);not null" json:"-"`
	CreatedAt         int64  `gorm:"not null;autoCreateTime:false"`
	ExpiresAt         int64  `gorm:"not null"`
	RevokedAt         int64  `gorm:"not null;default:0"`
	LastAttempt       int64  `gorm:"not null;default:0"`
}

func (Credential) TableName() string { return "revision_status_credentials" }

type Report struct {
	RepositoryID        string `gorm:"type:varchar(36);primaryKey"`
	Revision            string `gorm:"type:varchar(64);primaryKey"`
	Context             string `gorm:"column:status_context;type:varchar(80);primaryKey"`
	State               string `gorm:"type:varchar(16);not null"`
	Description         string `gorm:"type:varchar(512);not null"`
	TargetURL           string `gorm:"type:varchar(1024);not null"`
	CredentialID        string `gorm:"type:varchar(36);not null"`
	ServiceIdentityName string `gorm:"type:varchar(48);not null;default:''"`
	UpdatedAt           int64  `gorm:"not null;autoUpdateTime:false"`
}

func (Report) TableName() string { return "revision_status_reports" }

var contextRule = regexp.MustCompile(`^[a-z0-9][a-z0-9._/-]{0,79}$`)

func ValidContext(context string) bool {
	return contextRule.MatchString(context) && !strings.Contains(context, "//") && !strings.HasSuffix(context, "/")
}

func Issue() (id, secret, digest string, err error) {
	id = uuid.NewString()
	var entropy [32]byte
	if _, err = rand.Read(entropy[:]); err != nil {
		return "", "", "", err
	}
	secret = "sl_status_" + id + "." + base64.RawURLEncoding.EncodeToString(entropy[:])
	hash := sha256.Sum256([]byte(secret))
	return id, secret, hex.EncodeToString(hash[:]), nil
}

func ParseBearer(header string) (id, secret string, ok bool) {
	const prefix = "sl_status_"
	scheme, raw, found := strings.Cut(header, " ")
	if !found || !strings.EqualFold(scheme, "Bearer") || len(raw) != len(prefix)+36+1+43 || !strings.HasPrefix(raw, prefix) {
		return "", "", false
	}
	id, encoded, found := strings.Cut(raw[len(prefix):], ".")
	key, err := uuid.Parse(id)
	entropy, decodeErr := base64.RawURLEncoding.Strict().DecodeString(encoded)
	if !found || err != nil || key.String() != id || decodeErr != nil || len(entropy) != 32 {
		return "", "", false
	}
	return id, raw, true
}

func Matches(secret, digest string) bool {
	want := sha256.Sum256([]byte(secret))
	got, err := hex.DecodeString(digest)
	return err == nil && subtle.ConstantTimeCompare(got, want[:]) == 1
}

// RequiredCheck is a repository policy, independent of credential lifecycle.
type RequiredCheck struct {
	RepositoryID string `gorm:"type:varchar(36);primaryKey"`
	Context      string `gorm:"column:status_context;type:varchar(80);primaryKey"`
}

func (RequiredCheck) TableName() string { return "required_revision_checks" }

// TeamRequiredCheck is a Team requirement that follows its repositories.
type TeamRequiredCheck struct {
	TeamID  string `gorm:"column:team_id;type:varchar(36);primaryKey"`
	Context string `gorm:"column:status_context;type:varchar(80);primaryKey"`
}

func (TeamRequiredCheck) TableName() string { return "team_required_revision_checks" }

const MaxRequiredContexts = 20

// ValidateRequiredContexts is shared by the instance, Team and repository policies.
func ValidateRequiredContexts(contexts []string) error {
	if len(contexts) > MaxRequiredContexts {
		return errors.New("at most 20 check contexts can be required per scope")
	}
	seen := make(map[string]bool, len(contexts))
	for _, name := range contexts {
		if !ValidContext(name) || seen[name] {
			return errors.New("check contexts must be unique valid lowercase revision status names")
		}
		seen[name] = true
	}
	return nil
}

// UnionRequiredContexts returns a deterministic, deduplicated list of enforced checks.
func UnionRequiredContexts(scopes ...[]string) []string {
	unique := make(map[string]struct{})
	for _, scope := range scopes {
		for _, name := range scope {
			unique[name] = struct{}{}
		}
	}
	return append([]string{}, slices.Sorted(maps.Keys(unique))...)
}
