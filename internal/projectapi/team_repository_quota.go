package projectapi

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"time"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/teamcreation"
	"gorm.io/gorm"
)

type teamRepositoryQuotaAPI struct {
	server *server
	db     *gorm.DB
}

type teamRepositoryQuotaView struct {
	Applicable bool  `json:"applicable"`
	Local      int64 `json:"local"`
	Instance   int64 `json:"instance"`
	Effective  int64 `json:"effective"`
	Used       int64 `json:"used"`
}

func (a teamRepositoryQuotaAPI) register(mux *http.ServeMux) {
	const route = "/api/v1/teams/{team_id}/repository-quota"
	mux.HandleFunc("GET "+route, a.handle)
	mux.HandleFunc("PUT "+route, a.handle)
}

func (a teamRepositoryQuotaAPI) handle(w http.ResponseWriter, r *http.Request) {
	actor, ok := a.server.caller(w, r)
	if !ok {
		return
	}
	team := r.PathValue("team_id")
	if !validUUID(team) {
		writeError(w, errNotFound("team"))
		return
	}
	var input struct {
		Limit *int64 `json:"limit"`
	}
	if r.Method == http.MethodPut {
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256))
		dec.DisallowUnknownFields()
		if dec.Decode(&input) != nil || !errors.Is(dec.Decode(new(any)), io.EOF) ||
			input.Limit == nil || *input.Limit < 0 || *input.Limit > instanceconfig.MaxTeamRepositoryLimit {
			writeError(w, errInvalidOperation("enter a whole repository limit from 0 to 100000"))
			return
		}
	}
	var view teamRepositoryQuotaView
	changed := false
	err := a.db.WithContext(r.Context()).Transaction(func(tx *gorm.DB) error {
		if input.Limit != nil {
			if err := teamcreation.LockTeamNamespace(tx, team); err != nil {
				return err
			}
		}
		var stored struct {
			teamcreation.RepositoryQuota
			Shared bool
		}
		allowed := tx.Table("teams").Select("teams.repository_limit, CASE WHEN "+teamcreation.SharedNamespacePredicate+" THEN TRUE ELSE FALSE END AS shared", teamcreation.SharedNamespaceArguments()...).
			Joins("JOIN memberships m ON m.team_id=teams.id AND m.user_id=? AND m.role='owner'", actor).
			Joins("JOIN users u ON u.id=m.user_id AND u.suspended=FALSE").Where("teams.id=?", team)
		if err := allowed.Take(&stored).Error; err != nil {
			return err
		}
		if !stored.Shared {
			if input.Limit != nil {
				return gorm.ErrRecordNotFound
			}
			return nil
		}
		quota := stored.RepositoryQuota
		if input.Limit != nil && quota.Local != *input.Limit {
			quota.Local = *input.Limit
			if err := tx.Table("teams").Where("id=?", team).UpdateColumn("repository_limit", quota.Local).Error; err != nil {
				return err
			}
			changed = true
		}
		instance := instanceconfig.TeamRepositoryLimit(a.server.configuration)
		used, err := teamcreation.RepositoryQuotaUsage(tx, team, "", time.Now())
		view = teamRepositoryQuotaView{Applicable: true, Local: quota.Local, Instance: instance, Effective: quota.Effective(instance), Used: used}
		return err
	})
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeError(w, errPermissionDenied("only active shared Team owners can manage repository quotas"))
		} else {
			writeInternal(w, err)
		}
		return
	}
	if changed {
		log.Printf("sourcelab: team_audit action=change_repository_quota teamNamespace=%s actor=%s", team, actor)
	}
	w.Header().Set("Cache-Control", "private, no-store")
	writeJSON(w, http.StatusOK, view)
}
