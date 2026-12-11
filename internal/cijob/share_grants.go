package cijob

// PoolShareGrant records a repository administrator's explicit opt-in to
// one shared runner scope. Replacing an opt-in generates a new ID, so an
// earlier lease cannot become valid again even if the scope is re-enabled.
type PoolShareGrant struct {
	ID               string `gorm:"type:varchar(36);primaryKey"`
	RepositoryID     string `gorm:"type:varchar(36);not null;uniqueIndex:idx_ci_pool_share,priority:1"`
	Scope            string `gorm:"type:varchar(12);not null;uniqueIndex:idx_ci_pool_share,priority:2"`
	ScopeID          string `gorm:"type:varchar(36);not null;uniqueIndex:idx_ci_pool_share,priority:3"`
	NativeID         string `gorm:"type:varchar(32);not null"`
	Generation       int64  `gorm:"not null"`
	AccessGroupEpoch string `gorm:"type:varchar(36);not null;default:''"`
}

func (PoolShareGrant) TableName() string { return "ci_pool_share_grants" }
