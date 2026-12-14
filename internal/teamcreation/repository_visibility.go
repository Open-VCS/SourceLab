package teamcreation

import "gorm.io/gorm"

// ResolveRepositoryVisibility is the default used only when a new repository
// request has no explicit visibility. It does not grant permission to publish.
func ResolveRepositoryVisibility(db *gorm.DB, teamID, instanceDefault string) (string, error) {
	var row struct{ DefaultRepositoryVisibility *string }
	if err := db.Table("teams").Select("default_repository_visibility").Where("id=?", teamID).Take(&row).Error; err != nil {
		return "", err
	}
	if row.DefaultRepositoryVisibility != nil {
		return *row.DefaultRepositoryVisibility, nil
	}
	return instanceDefault, nil
}
