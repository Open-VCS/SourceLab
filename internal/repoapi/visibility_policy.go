package repoapi

import (
	"errors"
	"net/http"

	"github.com/Open-VCS/VersionLab/internal/instance"
	"github.com/Open-VCS/VersionLab/internal/instanceconfig"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// checkPublicVisibility is an additional admission rule, never a grant of
// repository or project access. On write paths db is the caller's transaction.
func (s *Server) checkPublicVisibility(db *gorm.DB, actor string) error {
	if instance.CreationOpenToUsers(s.configuration, instanceconfig.AllowUserPublicVisibilityKey) {
		return nil
	}
	var user struct {
		IsAdmin   bool
		Suspended bool
	}
	// A locking read uses the current account state on InnoDB even if earlier
	// ordinary reads in this transaction established a consistent snapshot.
	err := db.Table("users").Select("is_admin", "suspended").Where("id=?", actor).
		Clauses(clause.Locking{Strength: "UPDATE"}).Take(&user).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return &apiError{http.StatusServiceUnavailable, "instance public visibility policy unavailable"}
	}
	if err != nil || !user.IsAdmin || user.Suspended {
		return &apiError{http.StatusForbidden, "only instance administrators can make repositories public on this instance"}
	}
	return nil
}
