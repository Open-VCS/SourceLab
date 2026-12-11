package store

// Team membership references one assignment to the teamNamespace, not a user
// account. Removing and reinviting a user cannot recover that assignment.
type AccessGroup struct {
	ID      string `gorm:"type:varchar(36);primaryKey" json:"id"`
	TeamID  string `gorm:"type:varchar(36);not null;uniqueIndex:idx_access_group_name,priority:1" json:"-"`
	NameKey string `gorm:"type:varchar(80);not null;uniqueIndex:idx_access_group_name,priority:2" json:"-"`
	Name    string `gorm:"type:varchar(80);not null" json:"name"`
	// Nullable for teams that predate ownership. Never infer a historical
	// creator or automatically give an existing account additional access.
	OwnerMembershipID *string `gorm:"type:varchar(36);index" json:"owner_membership_id"`
	CreatorUserID     *string `gorm:"type:varchar(36)" json:"creator_user_id"`
	Revision          string  `gorm:"type:varchar(36);not null" json:"revision"`
}

func (AccessGroup) TableName() string { return "access_groups" }

type AccessGroupMember struct {
	AccessGroupID string `gorm:"type:varchar(36);primaryKey"`
	MembershipID  string `gorm:"type:varchar(36);primaryKey;index"`
}

func (AccessGroupMember) TableName() string { return "access_group_members" }

type AccessGroupRepository struct {
	AccessGroupID string `gorm:"type:varchar(36);primaryKey"`
	RepositoryID  string `gorm:"type:varchar(36);primaryKey;index"`
	// A repository lifecycle change invalidates the assignment even if a
	// concurrent grant request observed an earlier repository snapshot.
	Generation int64 `gorm:"not null"`
	// AssignmentEpoch identifies a single incarnation of this link within
	// the repository lifecycle. Empty identifies a retained pre-epoch link;
	// every newly created incarnation gets a unique nonempty value.
	AssignmentEpoch string `gorm:"type:varchar(36);not null;default:''" json:"-"`
}

func (AccessGroupRepository) TableName() string { return "access_group_repositories" }
