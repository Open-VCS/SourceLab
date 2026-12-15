package repoapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var errTemplateSharingChanged = &apiError{http.StatusConflict, "repository template sharing changed; refresh before trying again"}

func (s *Server) eligiblePublicTemplate(row repositoryRow) bool {
	repo := repositoryFromRow(row)
	return s.validStatusRepository(&repo) && repo.isPublic()
}

// setRepositoryTemplateSharing changes only explicit consent. Consumers
// recheck the exact generation before publication.
func (s *Server) setRepositoryTemplateSharing(ctx context.Context, repoID, actor, expected string, enabled bool) (string, error) {
	if s.configuration.ReadOnlyMode() {
		return "", &apiError{http.StatusForbidden, "this SourceLab instance is read-only"}
	}
	var generation string
	err := s.auditMutation(ctx, actor, repoID, "set_repository_template_sharing", func(tx *Server) error {
		active, err := activeTemplateActor(ctx, tx.orm, actor)
		if err != nil {
			return err
		}
		if !active {
			return &apiError{http.StatusForbidden, "an active administrator is required to change sharing"}
		}
		var row repositoryRow
		if err := tx.orm.Where("id = ?", repoID).Take(&row).Error; err != nil {
			return err
		}
		if row.TemplateSharingGeneration != expected {
			return errTemplateSharingChanged
		}
		if enabled && !s.eligiblePublicTemplate(row) {
			return &apiError{http.StatusConflict, "only active public Lore repositories can be shared as templates"}
		}
		if enabled == (expected != "") {
			generation = expected
			return errAuditNoChange
		}
		if enabled {
			generation = uuid.NewString()
		}
		return tx.orm.Model(&repositoryRow{}).Where("id = ?", repoID).
			Update("template_sharing_generation", generation).Error
	})
	if err != nil {
		return "", err
	}
	return generation, nil
}

// requireSharedRepositoryTemplate checks the exact source identity and consent
// on the same database handle as the consuming operation. Only use lock=true
// from a transaction; it keeps an eligibility check and publication ordered.
func (s *Server) requireSharedRepositoryTemplate(ctx context.Context, db *gorm.DB, repoID, nativeID, generation, actor string, lock bool) (*repository, error) {
	if generation == "" {
		return nil, errTemplateSharingChanged
	}
	var row repositoryRow
	q := db.WithContext(ctx).Where("id = ? AND lore_repository_id = ? AND template_sharing_generation = ?", repoID, nativeID, generation)
	if lock {
		q = q.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	err := q.Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) || err == nil && !s.eligiblePublicTemplate(row) {
		return nil, errTemplateSharingChanged
	}
	if err != nil {
		return nil, err
	}
	// A public source can be browsed without repository membership. Creating
	// a repository from it still requires a current signed-in account and
	// must also pass the destination creation policy at the caller.
	active, err := activeTemplateActor(ctx, db, actor)
	if err != nil {
		return nil, err
	}
	if !active {
		return nil, errTemplateSharingChanged
	}
	repo := repositoryFromRow(row)
	return &repo, nil
}

func activeTemplateActor(ctx context.Context, db *gorm.DB, actor string) (bool, error) {
	var count int64
	err := db.WithContext(ctx).Table("users").Where("id = ? AND suspended = FALSE", actor).Count(&count).Error
	return count == 1, err
}
