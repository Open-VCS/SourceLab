// Package repometadata defines a read capability limited to one repository's
// basic web metadata. Its bearer is not a web session or a Lore credential.
package repometadata

import "github.com/Open-VCS/SourceLab/internal/opaquebearer"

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

func IsID(id string) bool { return opaquebearer.ValidID(id) }

func Issue() (id, secret, digest string, err error) { return opaquebearer.Issue(Prefix) }

func Parse(raw string) (id string, ok bool) { return opaquebearer.Parse(Prefix, raw) }

func Matches(secret, digest string) bool { return opaquebearer.Matches(secret, digest) }
