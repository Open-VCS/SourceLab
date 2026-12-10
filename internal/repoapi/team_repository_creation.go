package repoapi

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/Open-VCS/SourceLab/internal/instance"
	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/organisationprofile"
	"github.com/Open-VCS/SourceLab/internal/repositoryacl"
	"github.com/Open-VCS/SourceLab/internal/teamcreation"
	"gorm.io/gorm"
)

func (s *Server) checkTeamCreation(db *gorm.DB, scope teamcreation.Scope, actor, slug string) error {
	var claim struct{ Role string }
	query := db.Raw(`SELECT m.role FROM memberships m JOIN users u ON u.id=m.user_id AND u.suspended=FALSE
	  JOIN organisations o ON o.id=m.organisation_id JOIN projects p ON p.organisation_id=o.id
	  WHERE p.id=? AND o.id=? AND m.user_id=?`, scope.ProjectID, scope.OrganisationID, actor).Scan(&claim)
	if query.Error != nil {
		return query.Error
	}
	if query.RowsAffected != 1 {
		return &apiError{http.StatusForbidden, "insufficient permissions to create repositories"}
	}
	d, err := teamcreation.Check(db, scope.ProjectID, scope.OrganisationID, actor)
	if err != nil {
		return err
	}
	if d.Governed {
		if !d.Allowed {
			return &apiError{http.StatusForbidden, "you are not on this project's team repository creation list"}
		}
		if scope.TeamID != d.TeamID {
			return &apiError{http.StatusConflict, "confirm the project's current governing team before creating the repository"}
		}
		if _, special := organisationprofile.RequiredVisibility(slug); special && !repositoryacl.MembershipAllows(claim.Role, repositoryacl.ManageProject) {
			return &apiError{http.StatusForbidden, "team creation delegation does not grant organisation profile administration"}
		}
		return s.checkInstanceCreationGate(db, actor)
	}
	if scope.TeamID != "" {
		return &apiError{http.StatusConflict, "the project's team creation policy changed"}
	}
	if !repositoryacl.MembershipAllows(claim.Role, repositoryacl.ManageProject) {
		return &apiError{http.StatusForbidden, "insufficient permissions to create repositories"}
	}
	return s.checkInstanceCreationGate(db, actor)
}

func (s *Server) checkInstanceCreationGate(db *gorm.DB, actor string) error {
	allowed, err := instance.CanCreate(db.Statement.Context, db, s.configuration, instanceconfig.AllowUserRepositoryCreationKey, actor)
	if err != nil {
		return &apiError{http.StatusServiceUnavailable, "instance repository creation policy unavailable"}
	}
	if !allowed {
		return &apiError{http.StatusForbidden, "only instance administrators can create repositories on this instance"}
	}
	return nil
}

// Mark immediately before spawning any process that can create persistent
// native state. Team deletion cannot invalidate this receipt after admission.
func (s *Server) markGovernedNativeAttempt(ctx context.Context, receipt repositoryCreation, scope teamcreation.Scope) error {
	if scope.TeamID == "" {
		return nil
	}
	return s.orm.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := teamcreation.LockOrganisation(tx, scope.OrganisationID); err != nil {
			return err
		}
		if err := s.checkTeamCreation(tx, scope, receipt.OwnerID, receipt.Slug); err != nil {
			return err
		}
		res := tx.Model(&repositoryCreation{}).Where("repository_id=? AND lease_id=? AND lease_until>? AND governing_org_id=? AND governing_team_id=?",
			receipt.RepositoryID, receipt.LeaseID, time.Now().Unix(), scope.OrganisationID, scope.TeamID).Update("native_attempted", true)
		if res.Error != nil {
			return res.Error
		}
		// A retry may already carry this marker. Read the exact live lease
		// instead of relying on MySQL's no-op update RowsAffected.
		var n int64
		if err := tx.Model(&repositoryCreation{}).Where("repository_id=? AND lease_id=? AND lease_until>? AND governing_org_id=? AND governing_team_id=? AND native_attempted=TRUE",
			receipt.RepositoryID, receipt.LeaseID, time.Now().Unix(), scope.OrganisationID, scope.TeamID).Count(&n).Error; err != nil {
			return err
		}
		if n != 1 {
			return &apiError{http.StatusConflict, "repository creation reservation expired"}
		}
		return nil
	})
}

// Unlike the legacy delete path, a governed association cannot be cleared by
// an ambiguous CLI error or a failing lookup. Address only the saved native ID.
func (s *Server) deleteGovernedNativeRepository(ctx context.Context, repo *repository) error {
	unavailable := &apiError{http.StatusBadGateway, "Lore did not confirm deletion of the exact governed repository; team ownership is unchanged"}
	if repo.LoreRepositoryID == nil || !validLoreRepositoryID(*repo.LoreRepositoryID) {
		return unavailable
	}
	dir, err := s.repositoryWorkspace(ctx, repo)
	if err != nil || !mergeCloneMatches(dir, repo) {
		return unavailable
	}
	scoped, ok := s.lore.(interface {
		RunWithAccessToken(context.Context, string, string, ...string) (string, error)
	})
	if !ok {
		return unavailable
	}
	token, err := s.accessToken(ctx, repo.OwnerID)
	if err != nil {
		return unavailable
	}
	raw, err := scoped.RunWithAccessToken(ctx, dir, token, "--json", "repository", "delete", *repo.LoreRepositoryID)
	if err != nil {
		return unavailable
	}
	for _, event := range parseLoreEvents(raw) {
		if event.TagName == "complete" {
			var exit struct{ Status *int }
			if json.Unmarshal(event.Data, &exit) == nil && exit.Status != nil && *exit.Status == 0 {
				return nil
			}
			break
		}
	}
	return unavailable
}
