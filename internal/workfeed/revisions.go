package workfeed

import (
	"context"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// LoreRevision records a revision created and successfully pushed through
// SourceLab. It does not represent revisions pushed directly by Lore clients.
type LoreRevision struct {
	ID           string `gorm:"primaryKey;size:36"`
	RepositoryID string `gorm:"not null;size:36;uniqueIndex:idx_work_lore_revision,priority:1;index:idx_work_lore_repository_time,priority:1"`
	ActorID      string `gorm:"not null;size:36;index:idx_work_lore_actor_time,priority:1"`
	Revision     string `gorm:"not null;size:64;uniqueIndex:idx_work_lore_revision,priority:2"`
	Title        string `gorm:"not null;size:255"`
	OccurredAt   string `gorm:"not null;size:35;index:idx_work_lore_repository_time,priority:2;index:idx_work_lore_actor_time,priority:2"`
}

func (LoreRevision) TableName() string { return "work_lore_revisions" }

func SchemaModels() []any { return []any{&LoreRevision{}} }

// RecordRevision is idempotent per repository and actual Lore revision.
// Duplicate recording preserves the first actor and occurrence time.
func RecordRevision(ctx context.Context, db *gorm.DB, repoID, actorID, revision, message string) error {
	if db == nil || repoID == "" || actorID == "" || !validRevision(revision) {
		return errors.New("invalid work activity revision")
	}
	subject, _, _ := strings.Cut(message, "\n")
	subject = strings.TrimSpace(subject)
	if subject == "" {
		subject = "Created Lore revision"
	}
	runes := []rune(subject)
	if len(runes) > 255 {
		subject = string(runes[:254]) + "…"
	}
	record := LoreRevision{
		ID: uuid.NewString(), RepositoryID: repoID, ActorID: actorID,
		Revision: strings.ToLower(revision), Title: subject, OccurredAt: time.Now().UTC().Format(time.RFC3339Nano),
	}
	return db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "repository_id"}, {Name: "revision"}}, DoNothing: true,
	}).Create(&record).Error
}

func validRevision(revision string) bool {
	if len(revision) != 64 || strings.Trim(revision, "0") == "" {
		return false
	}
	_, err := hex.DecodeString(revision)
	return err == nil
}
