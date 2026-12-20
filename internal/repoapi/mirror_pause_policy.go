package repoapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/mirrorjob"
)

type mirrorPauseState struct {
	instance bool
	scoped   mirrorjob.ScopedPause
}

func (state mirrorPauseState) denial() error {
	switch {
	case state.instance:
		return mirrorjob.ErrInstancePaused
	case state.scoped.Team:
		return mirrorjob.ErrTeamPaused
	case state.scoped.Repository:
		return mirrorjob.ErrRepositoryPaused
	default:
		return nil
	}
}

func (s *Server) mirrorPolicyPaused() bool {
	return instanceconfig.ManagedMirrorsPaused(s.configuration)
}

func (s *Server) mirrorPauseState(ctx context.Context, repositoryID string) (mirrorPauseState, error) {
	state, err := mirrorjob.RepositoryPauseState(ctx, s.orm, repositoryID)
	return mirrorPauseState{instance: s.mirrorPolicyPaused(), scoped: state}, err
}

func (s *Server) checkMirrorPolicy(ctx context.Context, repositoryID string) error {
	// Keep a pause independent of the health of the repository or Team store.
	if s.mirrorPolicyPaused() {
		return mirrorjob.ErrInstancePaused
	}
	state, err := s.mirrorPauseState(ctx, repositoryID)
	if err != nil {
		return err
	}
	return state.denial()
}

func (s *Server) requireMirrorPolicy(w http.ResponseWriter, r *http.Request, repositoryID string) bool {
	err := s.checkMirrorPolicy(r.Context(), repositoryID)
	switch {
	case err == nil:
		return true
	case errors.Is(err, mirrorjob.ErrInstancePaused), errors.Is(err, mirrorjob.ErrTeamPaused), errors.Is(err, mirrorjob.ErrRepositoryPaused):
		fail(w, r, http.StatusForbidden, err.Error())
	default:
		fail(w, r, http.StatusInternalServerError, "could not load mirror policy")
	}
	return false
}

func (s *Server) setRepositoryMirrorPolicy(w http.ResponseWriter, r *http.Request) {
	repo, actor, ok := s.loadAdminRepository(w, r)
	if !ok {
		return
	}
	if s.configuration.ReadOnlyMode() {
		fail(w, r, http.StatusForbidden, "read-only mode prevents changing mirror policy")
		return
	}

	var in struct {
		Policy string `json:"policy"`
	}
	if !decodeMirror(w, r, &in) {
		return
	}
	if in.Policy != "inherit" && in.Policy != "paused" {
		fail(w, r, http.StatusUnprocessableEntity, "choose inherit or paused")
		return
	}
	pause := in.Policy == "paused"
	action := "inherit_managed_mirror_policy"
	if pause {
		action = "pause_managed_mirrors"
	}
	if err := s.auditMutation(r.Context(), actor, repo.ID, action, func(tx *Server) error {
		var current struct {
			Archived            bool
			PauseManagedMirrors bool
		}
		query := tx.orm.Table("repositories").Where("id = ?", repo.ID)
		if err := query.Select("archived", "pause_managed_mirrors").Take(&current).Error; err != nil {
			return err
		}
		if current.Archived {
			return &apiError{http.StatusConflict, "archived repository policy cannot be changed"}
		}
		if current.PauseManagedMirrors == pause {
			return errAuditNoChange
		}
		return tx.orm.Table("repositories").Where("id = ?", repo.ID).Update("pause_managed_mirrors", pause).Error
	}); err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return
	}
	if !pause {
		s.wakeMirror()
	}
	w.WriteHeader(http.StatusNoContent)
}
