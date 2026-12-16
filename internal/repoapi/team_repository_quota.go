package repoapi

import (
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/teamcreation"
	"github.com/Open-VCS/SourceLab/internal/teamprofile"
	"gorm.io/gorm"
)

// Both callers have already locked the Team namespace in this transaction.
func (s *Server) checkTeamRepositoryQuota(tx *gorm.DB, team, slug, exclude string) error {
	_, profile := teamprofile.RequiredVisibility(slug)
	if team == "" || profile {
		return nil
	}
	var quota teamcreation.RepositoryQuota
	err := teamcreation.SharedNamespace(tx.Table("teams").Select("repository_limit")).Where("teams.id=?", team).Take(&quota).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil // The existing creation policy independently verifies the Team.
	}
	if err != nil {
		return err
	}
	limit := quota.Effective(instanceconfig.TeamRepositoryLimit(s.configuration))
	if limit == 0 {
		return nil
	}
	usage, err := teamcreation.RepositoryQuotaUsage(tx, team, exclude, time.Now())
	if err != nil {
		return err
	}
	if usage >= limit {
		return &apiError{http.StatusConflict, fmt.Sprintf("This Team has reached its managed repository limit (%d). Archiving does not free a slot.", limit)}
	}
	return nil
}
