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

// LoreRevision records a web revision or a revision confirmed by a successful remote read.
type LoreRevision struct {
	ID           string `gorm:"primaryKey;size:36"`
	RepositoryID string `gorm:"not null;size:36;uniqueIndex:idx_work_lore_revision,priority:1;index:idx_work_lore_repository_time,priority:1"`
	ActorID      string `gorm:"not null;size:36;index:idx_work_lore_actor_time,priority:1"`
	Origin       string `gorm:"not null;size:12;default:web"`
	Revision     string `gorm:"not null;size:64;uniqueIndex:idx_work_lore_revision,priority:2"`
	Title        string `gorm:"not null;size:255"`
	OccurredAt   string `gorm:"not null;size:35;index:idx_work_lore_repository_time,priority:2;index:idx_work_lore_actor_time,priority:2"`
}

func (LoreRevision) TableName() string { return "work_lore_revisions" }

func SchemaModels() []any {
	return []any{&LoreRevision{}, &nativeCursor{}, &RepositoryWatch{}, &notificationRead{}, &notificationPreference{}}
}

// RecordRevision is idempotent per repository and actual Lore revision.
// Duplicate recording preserves the first actor and occurrence time.
func RecordRevision(ctx context.Context, db *gorm.DB, repoID, actorID, revision, message string) error {
	if db == nil || repoID == "" || actorID == "" || !validRevision(revision) {
		return errors.New("invalid work activity revision")
	}
	record := LoreRevision{
		ID: uuid.NewString(), RepositoryID: repoID, ActorID: actorID, Origin: "web",
		Revision: strings.ToLower(revision), Title: revisionSubject(message, "Created Lore revision"), OccurredAt: time.Now().UTC().Format(time.RFC3339Nano),
	}
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(ignoreRevisionDuplicate()).Create(&record).Error; err != nil {
			return err
		}
		// If a concurrent poll first sees a web push, its actual author and
		// completion time take precedence over the anonymous observation.
		return tx.Model(&LoreRevision{}).
			Where("repository_id = ? AND revision = ? AND origin IN ?", record.RepositoryID, record.Revision, []string{"baseline", "observed"}).
			Updates(map[string]any{"origin": record.Origin, "actor_id": record.ActorID, "title": record.Title, "occurred_at": record.OccurredAt}).Error
	})
}

func ignoreRevisionDuplicate() clause.OnConflict {
	return clause.OnConflict{Columns: []clause.Column{{Name: "repository_id"}, {Name: "revision"}}, DoNothing: true}
}

func revisionSubject(message, fallback string) string {
	subject, _, _ := strings.Cut(message, "\n")
	subject = strings.TrimSpace(subject)
	if subject == "" {
		return fallback
	}
	runes := []rune(subject)
	if len(runes) > 255 {
		return string(runes[:254]) + "…"
	}
	return subject
}

func validRevision(revision string) bool {
	if len(revision) != 64 || strings.Trim(revision, "0") == "" {
		return false
	}
	_, err := hex.DecodeString(revision)
	return err == nil
}
