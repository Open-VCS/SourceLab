package revisionstatus

import "regexp"

// ServiceIdentity is a named principal for one repository's status reports.
// It is not a User: it has no login, roles, native tokens, or generic API access.
type ServiceIdentity struct {
	ID           string `gorm:"type:varchar(36);primaryKey" json:"id"`
	RepositoryID string `gorm:"type:varchar(36);not null;uniqueIndex:idx_ci_identity_name,priority:1" json:"-"`
	Name         string `gorm:"type:varchar(48);not null;uniqueIndex:idx_ci_identity_name,priority:2" json:"name"`
	CreatedAt    int64  `gorm:"not null;autoCreateTime:false" json:"created_at"`
	DisabledAt   int64  `gorm:"not null;default:0" json:"disabled_at"`
}

func (ServiceIdentity) TableName() string { return "revision_status_service_identities" }

var identityName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,47}$`)

func ValidIdentityName(name string) bool { return identityName.MatchString(name) }
