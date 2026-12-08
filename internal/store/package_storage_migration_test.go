package store

import (
	"bytes"
	"testing"
)

type legacyPackageMigrationModel struct {
	ID           string  `gorm:"column:id;type:varchar(36);primaryKey"`
	RepositoryID string  `gorm:"column:repository_id;type:varchar(36);not null;uniqueIndex:idx_package_version,priority:1;index:idx_package_list,priority:1"`
	Name         string  `gorm:"column:name;type:varchar(64);not null;uniqueIndex:idx_package_version,priority:2"`
	Version      string  `gorm:"column:version;type:varchar(64);not null"`
	VersionKey   string  `gorm:"column:version_key;type:varchar(64);not null;uniqueIndex:idx_package_version,priority:3"`
	Filename     string  `gorm:"column:filename;type:varchar(255);not null"`
	SHA256       string  `gorm:"column:sha256;type:varchar(64);not null"`
	SizeBytes    int64   `gorm:"column:size_bytes;not null"`
	CreatedAt    string  `gorm:"column:created_at;type:varchar(64);not null;index:idx_package_list,priority:3"`
	RemovedAt    *string `gorm:"column:removed_at;type:varchar(64);index:idx_package_list,priority:2"`
}

func (legacyPackageMigrationModel) TableName() string { return "repository_packages" }

func TestPackageStorageMigrationPreservesLegacyRows(t *testing.T) {
	ctx := t.Context()
	db, err := Open(ctx, "sqlite::memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	orm, err := OpenGORMFromDB(db)
	if err != nil {
		t.Fatal(err)
	}
	if err := orm.WithContext(ctx).AutoMigrate(&legacyPackageMigrationModel{}, &repositoryPackageBlobModel{}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO repository_packages VALUES ('existing', 'repo', 'output', 'V1', 'v1', 'file.bin', 'digest', 5, 'created', NULL)`); err != nil {
		t.Fatal(err)
	}
	content := []byte{0, 1, 127, 128, 255}
	if _, err := db.ExecContext(ctx, "INSERT INTO repository_package_blobs VALUES ('existing', ?)", content); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := Migrate(ctx, db); err != nil {
			t.Fatal(err)
		}
	}
	var backend, version string
	var payload []byte
	if err := db.QueryRowContext(ctx, `SELECT storage_backend, version, payload FROM repository_packages
		JOIN repository_package_blobs ON package_id = id WHERE id = 'existing'`).
		Scan(&backend, &version, &payload); err != nil {
		t.Fatal(err)
	}
	if backend != "database" || version != "V1" || !bytes.Equal(content, payload) {
		t.Fatalf("legacy package storage changed: %q %q %v", backend, version, payload)
	}
}
