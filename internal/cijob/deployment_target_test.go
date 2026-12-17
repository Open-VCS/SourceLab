package cijob

import (
	"testing"

	"gorm.io/gorm"
)

func createDeploymentPolicyRepositoryFixture(t *testing.T, db *gorm.DB, repository, native string) {
	t.Helper()
	if err := db.Exec("CREATE TABLE repositories (id TEXT PRIMARY KEY, lore_repository_id TEXT)").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("INSERT INTO repositories (id,lore_repository_id) VALUES (?,?)", repository, native).Error; err != nil {
		t.Fatal(err)
	}
}
