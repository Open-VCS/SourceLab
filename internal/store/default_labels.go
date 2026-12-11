package store

import (
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// DefaultLabel is authored catalogue content copied into newly published
// repositories, not a setting and not a live reference from existing labels.
type DefaultLabel struct {
	ID          string `gorm:"type:varchar(36);primaryKey"`
	Name        string `gorm:"type:varchar(64);not null"`
	NameKey     string `gorm:"type:varchar(128);not null;uniqueIndex"`
	Color       string `gorm:"type:varchar(7);not null"`
	Description string `gorm:"type:varchar(255);not null"`
}

func (DefaultLabel) TableName() string { return "instance_default_labels" }

const MaxDefaultLabels = 100

// SeedRepositoryDefaultLabels must run in the transaction which publishes a
// newly managed repository. One read obtains the complete catalogue snapshot;
// every copy has its own ID and repository ownership.
func SeedRepositoryDefaultLabels(tx *gorm.DB, repositoryID, createdAt string) error {
	var templates []DefaultLabel
	if err := tx.Order("name, id").Find(&templates).Error; err != nil {
		return err
	}
	if len(templates) == 0 {
		return nil
	}
	labels := make([]labelModel, 0, len(templates))
	for _, t := range templates {
		labels = append(labels, labelModel{ID: uuid.NewString(), RepositoryID: repositoryID,
			Name: t.Name, Color: t.Color, Description: t.Description, CreatedAt: createdAt})
	}
	return tx.Create(&labels).Error
}
