package store

// PersonalProfile stores only content explicitly authored for the profile.
// Existing users have no row and their named profile is private by default.
type PersonalProfile struct {
	UserID      string    `gorm:"type:varchar(36);primaryKey"`
	DisplayName string    `gorm:"type:varchar(300);not null"`
	Bio         string    `gorm:"type:text;not null"`
	Readme      string    `gorm:"type:text;not null"`
	Published   bool      `gorm:"not null"`
	Owner       userModel `gorm:"foreignKey:UserID;references:ID;constraint:OnDelete:CASCADE;"`
}

func (PersonalProfile) TableName() string { return "personal_profiles" }
