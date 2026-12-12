package repoapi

import (
	"net/http"

	"github.com/Open-VCS/SourceLab/internal/repositorywiki"
)

func (s *Server) setWikiEnabled(w http.ResponseWriter, r *http.Request) {
	parent, actor, ok := s.loadAdminRepository(w, r)
	if !ok {
		return
	}
	var body struct {
		Enabled *bool `json:"enabled"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1024)
	if err := decodeJSON(r, &body); err != nil || body.Enabled == nil {
		fail(w, r, http.StatusBadRequest, "provide the desired wiki enabled state")
		return
	}
	from, to := repositorywiki.StateActive, repositorywiki.StateDisabled
	action := "disable_wiki"
	if *body.Enabled {
		from, to = to, from
		action = "enable_wiki"
	}
	ctx := r.Context()
	err := s.auditMutation(ctx, actor, parent.ID, action, func(tx *Server) error {
		result := tx.orm.WithContext(ctx).Model(&repositorywiki.Binding{}).
			Where("repository_id=? AND state=?", parent.ID, from).Update("state", to)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 1 {
			return nil
		}
		var existing int64
		if err := tx.orm.Model(&repositorywiki.Binding{}).Where("repository_id=? AND state=?", parent.ID, to).Count(&existing).Error; err != nil {
			return err
		}
		if existing != 0 {
			return errAuditNoChange
		}
		return &apiError{http.StatusNotFound, "no provisioned wiki was found"}
	})
	if err != nil {
		problem := normalizeError(err)
		fail(w, r, problem.status, problem.message)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
