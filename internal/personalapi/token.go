// Package personalapi implements explicitly scoped human API credentials. It
// cannot authenticate a browser session, native Lore, or another bearer type.
package personalapi

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const Prefix = "sl_personal_api_"

type Scope uint8

const (
	RepositoryRead Scope = 1 << iota
	IssuesRead
	PullRequestsRead
)

var scopes = [...]struct {
	bit  Scope
	name string
}{
	{RepositoryRead, "repository:read"},
	{IssuesRead, "issues:read"},
	{PullRequestsRead, "pull_requests:read"},
}

func parseScopes(names []string) (Scope, error) {
	var out Scope
	for _, name := range names {
		var bit Scope
		for _, s := range scopes {
			if s.name == name {
				bit = s.bit
				break
			}
		}
		if bit == 0 || out&bit != 0 {
			return 0, errors.New("select distinct supported read scopes")
		}
		out |= bit
	}
	if out == 0 {
		return 0, errors.New("select at least one read scope")
	}
	return out, nil
}

func (s Scope) names() []string {
	out := make([]string, 0, len(scopes))
	for _, item := range scopes {
		if s&item.bit != 0 {
			out = append(out, item.name)
		}
	}
	return out
}

func (s Scope) allows(bit Scope) bool {
	const supported = RepositoryRead | IssuesRead | PullRequestsRead
	return s&^supported == 0 && s&bit != 0
}

type Credential struct {
	ID           string `gorm:"type:varchar(36);primaryKey"`
	UserID       string `gorm:"type:varchar(36);not null;index:idx_personal_api_user"`
	RepositoryID string `gorm:"type:varchar(36);not null;index:idx_personal_api_repo"`
	Name         string `gorm:"type:varchar(100);not null"`
	Grants       Scope  `gorm:"not null"`
	Digest       string `gorm:"type:varchar(64);not null" json:"-"`
	CreatedAt    int64  `gorm:"not null;autoCreateTime:false"`
	ExpiresAt    int64  `gorm:"not null"`
	RevokedAt    int64  `gorm:"not null;default:0"`
}

func (Credential) TableName() string { return "personal_api_tokens" }

// RevokeAccountCredentials is executed inside an administrative security
// change's transaction. Reactivating the user never resurrects these tokens.
func RevokeAccountCredentials(ctx context.Context, db *gorm.DB, userID string, now time.Time) error {
	return quiet(db, ctx).Model(&Credential{}).Where("user_id=? AND revoked_at=0", userID).
		Update("revoked_at", now.Unix()).Error
}

func quiet(db *gorm.DB, ctx context.Context) *gorm.DB {
	// The query logger must never interpolate persisted credential digests.
	return db.WithContext(ctx).Session(&gorm.Session{Logger: logger.Default.LogMode(logger.Silent)})
}
