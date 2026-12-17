package repoapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/Open-VCS/SourceLab/internal/cijob"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var deploymentTargetName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 _-]{0,47}$`)

func (s *Server) registerDeploymentTargets(mux *http.ServeMux) {
	const endpoint = "/api/v1/repos/{repo_id}/ci-deployment-targets"
	mux.HandleFunc("GET "+endpoint, s.listDeploymentTargets)
	mux.HandleFunc("POST "+endpoint, s.createDeploymentTarget)
	mux.HandleFunc("PATCH "+endpoint+"/{target_id}", s.changeDeploymentTargetFreeze)
}

func (s *Server) listDeploymentTargets(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	repo, _, ok := s.loadAdminRepository(w, r)
	if !ok {
		return
	}
	result := struct {
		Items   []cijob.DeploymentTarget `json:"items"`
		CanEdit bool                     `json:"can_edit"`
	}{Items: []cijob.DeploymentTarget{}, CanEdit: s.validStatusRepository(repo) && !s.configuration.ReadOnlyMode()}
	if repo.LoreRepositoryID != nil {
		err := statusDB(s.orm, r.Context()).Where("repository_id=? AND native_id=?", repo.ID, *repo.LoreRepositoryID).
			Order("LOWER(name), id").Limit(cijob.MaxDeploymentTargets).Find(&result.Items).Error
		if err != nil {
			fail(w, r, http.StatusServiceUnavailable, "could not load deployment targets")
			return
		}
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) deploymentTargetEditor(w http.ResponseWriter, r *http.Request) (*repository, string, bool) {
	w.Header().Set("Cache-Control", "private, no-store")
	repo, actor, ok := s.loadAdminRepository(w, r)
	if !ok {
		return nil, "", false
	}
	if s.configuration.ReadOnlyMode() {
		fail(w, r, http.StatusForbidden, "This SourceLab instance is read-only.")
		return nil, "", false
	}
	if !s.validStatusRepository(repo) {
		fail(w, r, http.StatusConflict, "deployment targets require an active, unarchived managed Lore repository")
		return nil, "", false
	}
	return repo, actor, true
}

func decodeDeploymentTarget(w http.ResponseWriter, r *http.Request, out any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	dec.DisallowUnknownFields()
	if dec.Decode(out) != nil || !errors.Is(dec.Decode(new(any)), io.EOF) {
		fail(w, r, http.StatusBadRequest, "invalid deployment target request")
		return false
	}
	return true
}

func (s *Server) createDeploymentTarget(w http.ResponseWriter, r *http.Request) {
	repo, actor, ok := s.deploymentTargetEditor(w, r)
	if !ok {
		return
	}
	var in struct {
		Name     string `json:"name"`
		Branch   string `json:"branch_id"`
		Revision string `json:"revision"`
		Job      string `json:"job_name"`
	}
	if !decodeDeploymentTarget(w, r, &in) {
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if !deploymentTargetName.MatchString(in.Name) || !cijob.ValidDeploymentTargetJob(in.Job) ||
		!fullMergeHash(in.Branch, 32) || !fullMergeHash(in.Revision, 64) || in.Branch != strings.ToLower(in.Branch) || in.Revision != strings.ToLower(in.Revision) {
		fail(w, r, http.StatusUnprocessableEntity, "provide a name of up to 48 letters, digits, spaces, hyphens or underscores, and an exact branch, revision and job")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	select {
	case statusVerificationSlots <- struct{}{}:
		defer func() { <-statusVerificationSlots }()
	default:
		fail(w, r, http.StatusTooManyRequests, "Lore verification is busy")
		return
	}
	protected, err := s.verifyProtectedCIBranchTip(ctx, repo, actor, in.Branch, in.Revision)
	if err != nil {
		fail(w, r, http.StatusServiceUnavailable, "could not verify current native branch protection")
		return
	}
	if !protected {
		fail(w, r, http.StatusConflict, "choose the current revision of a protected Lore branch")
		return
	}
	plan, err := s.readPinnedPipeline(ctx, repo, actor, in.Revision)
	if err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return
	}
	found := false
	for _, job := range plan.Plan.Jobs {
		if job.Name == in.Job && job.RequiresApproval {
			found = true
			break
		}
	}
	if plan.Plan.Version != 2 || !found {
		fail(w, r, http.StatusUnprocessableEntity, "choose a job that requires approval in a version 2 pipeline")
		return
	}
	row := cijob.DeploymentTarget{ID: uuid.NewString(), RepositoryID: repo.ID, NativeID: *repo.LoreRepositoryID,
		Branch: in.Branch, Job: in.Job, JobDigest: cijob.DeploymentJobDigest(in.Job), Name: in.Name, Generation: 1}
	err = s.auditMutation(ctx, actor, repo.ID, "create_ci_deployment_target", func(tx *Server) error {
		if err := s.ciPoolScope(ctx, tx.orm, repo.ID, row.NativeID, actor, true); err != nil {
			return ciPoolAdminError(err)
		}
		return insertDeploymentTarget(ctx, tx.orm, row)
	}, cijob.RepositoryAdmissionOptions(s.orm, true)...)
	if err != nil {
		writeDeploymentTargetMutationError(w, r, err, "could not create deployment target")
		return
	}
	writeJSON(w, http.StatusCreated, row)
}

func insertDeploymentTarget(ctx context.Context, db *gorm.DB, row cijob.DeploymentTarget) error {
	// auditMutation already holds the stable repository lock on server DBs.
	if err := cijob.FenceDeploymentTargetRegistration(ctx, db, row.RepositoryID, row.NativeID); err != nil {
		return err
	}
	scope := func() *gorm.DB {
		return db.Model(&cijob.DeploymentTarget{}).Where("repository_id=? AND native_id=?", row.RepositoryID, row.NativeID)
	}
	var count int64
	if err := scope().Count(&count).Error; err != nil {
		return err
	}
	if count >= cijob.MaxDeploymentTargets {
		return &apiError{http.StatusConflict, "a repository can have up to 32 deployment targets"}
	}
	if err := scope().Where("((branch=? AND job_digest=?) OR LOWER(name)=?)", row.Branch, row.JobDigest, strings.ToLower(row.Name)).Count(&count).Error; err != nil {
		return err
	}
	if count != 0 {
		return &apiError{http.StatusConflict, "a target already uses that name or that exact branch and job"}
	}
	return db.Create(&row).Error
}

func (s *Server) changeDeploymentTargetFreeze(w http.ResponseWriter, r *http.Request) {
	repo, actor, ok := s.deploymentTargetEditor(w, r)
	if !ok {
		return
	}
	id := r.PathValue("target_id")
	if !isUUID(id) {
		fail(w, r, http.StatusNotFound, "deployment target not found")
		return
	}
	var in struct {
		Frozen     *bool `json:"frozen"`
		Generation int64 `json:"generation"`
	}
	if !decodeDeploymentTarget(w, r, &in) {
		return
	}
	if in.Frozen == nil || in.Generation < 1 {
		fail(w, r, http.StatusUnprocessableEntity, "provide the displayed generation and freeze state")
		return
	}
	action := "unfreeze_ci_deployment_target"
	if *in.Frozen {
		action = "freeze_ci_deployment_target"
	}
	ctx := r.Context()
	var result cijob.DeploymentTarget
	err := s.auditMutation(ctx, actor, repo.ID, action, func(tx *Server) error {
		if err := s.ciPoolScope(ctx, tx.orm, repo.ID, *repo.LoreRepositoryID, actor, true); err != nil {
			return ciPoolAdminError(err)
		}
		row, err := updateDeploymentTargetFreeze(tx.orm, repo.ID, *repo.LoreRepositoryID, id, in.Generation, *in.Frozen)
		result = row
		return err
	}, cijob.RepositoryAdmissionOptions(s.orm, true)...)
	if err != nil {
		writeDeploymentTargetMutationError(w, r, err, "could not update deployment target")
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func updateDeploymentTargetFreeze(tx *gorm.DB, repository, native, id string, generation int64, frozen bool) (cijob.DeploymentTarget, error) {
	var row cijob.DeploymentTarget
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("repository_id=? AND native_id=? AND id=?", repository, native, id).Take(&row).Error
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		return row, &apiError{http.StatusNotFound, "deployment target not found"}
	case err != nil:
		return row, err
	case generation != row.Generation:
		return row, &apiError{http.StatusConflict, "deployment target changed; refresh its current state"}
	case row.Frozen == frozen:
		return row, errAuditNoChange
	}
	res := tx.Model(&row).Where("repository_id=? AND native_id=? AND generation=?", repository, native, generation).
		Updates(map[string]any{"frozen": frozen, "generation": gorm.Expr("generation+1")})
	if res.Error != nil {
		return row, res.Error
	}
	if res.RowsAffected != 1 {
		return row, &apiError{http.StatusConflict, "deployment target changed; refresh its current state"}
	}
	row.Frozen = frozen
	row.Generation++
	return row, nil
}

func writeDeploymentTargetMutationError(w http.ResponseWriter, r *http.Request, err error, fallback string) {
	if !writeDeploymentTargetBusy(w, r, err) {
		statusMutationError(w, r, err, fallback)
	}
}

func writeDeploymentTargetBusy(w http.ResponseWriter, r *http.Request, err error) bool {
	if !errors.Is(err, cijob.ErrDeploymentTargetBusy) {
		return false
	}
	fail(w, r, http.StatusServiceUnavailable, "deployment target changed while being checked; retry with current state")
	return true
}
