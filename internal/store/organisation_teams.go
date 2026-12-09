package store

// Team membership references one assignment to the organisation, not a user
// account. Removing and reinviting a user cannot recover that assignment.
type OrganisationTeam struct {
	ID             string `gorm:"type:varchar(36);primaryKey" json:"id"`
	OrganisationID string `gorm:"type:varchar(36);not null;uniqueIndex:idx_org_team_name,priority:1" json:"-"`
	NameKey        string `gorm:"type:varchar(80);not null;uniqueIndex:idx_org_team_name,priority:2" json:"-"`
	Name           string `gorm:"type:varchar(80);not null" json:"name"`
	// Nullable for teams that predate ownership. Never infer a historical
	// creator or automatically give an existing account additional access.
	OwnerMembershipID *string `gorm:"type:varchar(36);index" json:"owner_membership_id"`
	CreatorUserID     *string `gorm:"type:varchar(36)" json:"creator_user_id"`
	Revision          string  `gorm:"type:varchar(36);not null" json:"revision"`
}

func (OrganisationTeam) TableName() string { return "organisation_teams" }

type OrganisationTeamMember struct {
	TeamID       string `gorm:"type:varchar(36);primaryKey"`
	MembershipID string `gorm:"type:varchar(36);primaryKey;index"`
}

func (OrganisationTeamMember) TableName() string { return "organisation_team_members" }

type OrganisationTeamRepository struct {
	TeamID       string `gorm:"type:varchar(36);primaryKey"`
	RepositoryID string `gorm:"type:varchar(36);primaryKey;index"`
	// A repository lifecycle change invalidates the assignment even if a
	// concurrent grant request observed an earlier repository snapshot.
	Generation int64 `gorm:"not null"`
	// AssignmentEpoch identifies a single incarnation of this link within
	// the repository lifecycle. Empty identifies a retained pre-epoch link;
	// every newly created incarnation gets a unique nonempty value.
	AssignmentEpoch string `gorm:"type:varchar(36);not null;default:''" json:"-"`
}

func (OrganisationTeamRepository) TableName() string { return "organisation_team_repositories" }
