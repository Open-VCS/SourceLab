package cijob

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

const (
	MaxPipelineCacheBytes = 1 << 20
	pipelineCachePerRepo  = 8
	pipelineCacheSeconds  = 24 * 60 * 60
	pipelineCacheReap     = 64
)

var (
	ErrPipelineCacheInvalid = errors.New("invalid pipeline cache record")
	ErrPipelineCacheFull    = errors.New("repository pipeline cache is full")
)

// PipelineCacheScope is built only by the server from an active lease and its
// verified pinned plan. The key digest can include per-executor compatibility
// data without exposing user-controlled strings in storage paths or logs.
type PipelineCacheScope struct {
	RepositoryID string `gorm:"type:varchar(36);not null;uniqueIndex:idx_pipeline_cache_scope,priority:1"`
	BranchID     string `gorm:"type:varchar(32);not null;uniqueIndex:idx_pipeline_cache_scope,priority:2"`
	Protected    bool   `gorm:"not null;uniqueIndex:idx_pipeline_cache_scope,priority:3"`
	Key          string `gorm:"column:cache_key;type:varchar(64);not null;uniqueIndex:idx_pipeline_cache_scope,priority:4"`
}

type PipelineCacheEntry struct {
	ID string `gorm:"type:varchar(36);primaryKey"`
	PipelineCacheScope
	ExpiresAt int64  `gorm:"not null;index"`
	Digest    string `gorm:"type:varchar(64);not null"`
	Data      []byte `gorm:"not null" json:"-"`
}

func (PipelineCacheEntry) TableName() string { return "ci_pipeline_cache_entries" }

func (s PipelineCacheScope) valid() bool {
	id, err := uuid.Parse(s.RepositoryID)
	return err == nil && id != uuid.Nil && id.String() == s.RepositoryID && dagNativeID.MatchString(s.BranchID) && dagRevision.MatchString(s.Key)
}

func (s PipelineCacheScope) filter(db *gorm.DB) *gorm.DB {
	return db.Where("repository_id=? AND branch_id=? AND protected=? AND cache_key=?", s.RepositoryID, s.BranchID, s.Protected, s.Key)
}

func validPipelineCacheData(data []byte, digest string) bool {
	if len(data) == 0 || len(data) > MaxPipelineCacheBytes || !dagRevision.MatchString(digest) {
		return false
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]) == digest
}

func LoadPipelineCache(ctx context.Context, db *gorm.DB, scope PipelineCacheScope, now int64) (PipelineCacheEntry, error) {
	var entry PipelineCacheEntry
	if !scope.valid() || now <= 0 {
		return entry, ErrPipelineCacheInvalid
	}
	if err := scope.filter(db.WithContext(ctx)).Where("expires_at>?", now).Take(&entry).Error; err != nil {
		return PipelineCacheEntry{}, err
	}
	if !validPipelineCacheData(entry.Data, entry.Digest) {
		return PipelineCacheEntry{}, ErrPipelineCacheInvalid
	}
	return entry, nil
}

// SavePipelineCache preserves the first entry until expiration. The existing CI
// repository fence serializes the byte quota and revalidates caller authority
// inside the publication transaction. Case-separated namespaces share quota.
func SavePipelineCache(ctx context.Context, db *gorm.DB, scope PipelineCacheScope, data []byte, digest string, now int64, authorize func(*gorm.DB) error) error {
	if !scope.valid() || !validPipelineCacheData(data, digest) || now <= 0 || authorize == nil {
		return ErrPipelineCacheInvalid
	}
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if _, err := LockRepositoryConcurrency(tx, scope.RepositoryID); err != nil {
			return err
		}
		if err := authorize(tx); err != nil {
			return err
		}
		rows := tx.Model(&PipelineCacheEntry{}).Where("repository_id=?", scope.RepositoryID)
		if err := rows.Session(&gorm.Session{}).Where("expires_at<=?", now).Delete(&PipelineCacheEntry{}).Error; err != nil {
			return err
		}
		var exists int64
		if err := scope.filter(tx.Model(&PipelineCacheEntry{})).Count(&exists).Error; err != nil || exists != 0 {
			return err
		}
		var count int64
		if err := rows.Count(&count).Error; err != nil {
			return err
		}
		if count >= pipelineCachePerRepo {
			return ErrPipelineCacheFull
		}
		return tx.Create(&PipelineCacheEntry{
			ID: uuid.NewString(), PipelineCacheScope: scope, ExpiresAt: now + pipelineCacheSeconds, Digest: digest, Data: data,
		}).Error
	}, RepositoryAdmissionOptions(db, true)...)
}

func ReapPipelineCache(ctx context.Context, db *gorm.DB, now int64) (int64, error) {
	rows := db.WithContext(ctx).Model(&PipelineCacheEntry{}).Where("expires_at<=?", now)
	var ids []string
	if err := rows.Session(&gorm.Session{}).Order("expires_at, id").Limit(pipelineCacheReap).Pluck("id", &ids).Error; err != nil || len(ids) == 0 {
		return 0, err
	}
	res := db.WithContext(ctx).Where("id IN ? AND expires_at<=?", ids, now).Delete(&PipelineCacheEntry{})
	return res.RowsAffected, res.Error
}
