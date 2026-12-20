package repoapi

import (
	"context"
	"errors"
	"net/http"
	"time"

	"gorm.io/gorm"
)

type templateSharingView struct {
	Enabled    bool   `json:"enabled"`
	Generation string `json:"generation"`
	Available  bool   `json:"available"`
	ReadOnly   bool   `json:"read_only"`
}

func (s *Server) registerRepositoryTemplates(mux *http.ServeMux) {
	const repo = "/api/v1/repos/{repo_id}"
	mux.HandleFunc("GET /api/v1/repository-templates", s.listRepositoryTemplates)
	mux.HandleFunc("GET "+repo+"/template-sharing", s.getRepositoryTemplateSharing)
	mux.HandleFunc("PUT "+repo+"/template-sharing", s.putRepositoryTemplateSharing)
	mux.HandleFunc("GET "+repo+"/template", s.getRepositoryTemplate)
}

func (s *Server) getRepositoryTemplateSharing(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	repo, _, ok := s.loadAdminRepository(w, r)
	if !ok {
		return
	}
	var source repositoryRow
	if err := s.orm.WithContext(r.Context()).Where("id=?", repo.ID).Take(&source).Error; err != nil {
		statusMutationError(w, r, err, "could not read template sharing")
		return
	}
	writeJSON(w, http.StatusOK, s.templateSharingView(source))
}

func (s *Server) templateSharingView(source repositoryRow) templateSharingView {
	return templateSharingView{
		Enabled: source.TemplateSharingGeneration != "", Generation: source.TemplateSharingGeneration,
		Available: s.eligiblePublicTemplate(source), ReadOnly: s.configuration.ReadOnlyMode(),
	}
}

func (s *Server) putRepositoryTemplateSharing(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	repo, actor, ok := s.loadAdminRepository(w, r)
	if !ok {
		return
	}
	var in struct {
		Enabled    *bool   `json:"enabled"`
		Generation *string `json:"generation"`
	}
	if !decodeStatusRequest(w, r, &in) {
		return
	}
	if in.Enabled == nil || in.Generation == nil || (*in.Generation != "" && !isUUID(*in.Generation)) {
		fail(w, r, http.StatusUnprocessableEntity, "provide the current template generation and whether sharing should be enabled")
		return
	}
	_, err := s.setRepositoryTemplateSharing(r.Context(), repo.ID, actor, *in.Generation, *in.Enabled)
	if err != nil {
		statusMutationError(w, r, err, "could not save template sharing")
		return
	}
	// Return live settings so a subsequent visibility change is not presented
	// as an enabled template. Reauthorize in case access changed with it.
	s.getRepositoryTemplateSharing(w, r)
}

func (s *Server) getRepositoryTemplate(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	actor, ok := s.caller(w, r, true)
	if !ok {
		return
	}
	if s.configuration.ReadOnlyMode() {
		fail(w, r, http.StatusForbidden, "this SourceLab instance is read-only")
		return
	}
	id := r.PathValue("repo_id")
	if !isUUID(id) {
		fail(w, r, http.StatusUnprocessableEntity, "invalid repository ID")
		return
	}
	db := s.orm.WithContext(r.Context())
	var selected repositoryRow
	err := db.Where("id=? AND template_sharing_generation<>''", id).Take(&selected).Error
	if errors.Is(err, gorm.ErrRecordNotFound) || err == nil && !s.eligiblePublicTemplate(selected) {
		fail(w, r, http.StatusNotFound, "shared repository template not found")
		return
	}
	if err != nil {
		statusMutationError(w, r, err, "could not read the repository template")
		return
	}
	generation := selected.TemplateSharingGeneration
	nativeID := *selected.LoreRepositoryID
	repo, err := s.requireSharedRepositoryTemplate(r.Context(), db, id, nativeID, generation, actor, false)
	if errors.Is(err, errTemplateSharingChanged) {
		fail(w, r, http.StatusNotFound, "shared repository template not found")
		return
	}
	if err != nil {
		statusMutationError(w, r, err, "could not read the repository template")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	select {
	case statusVerificationSlots <- struct{}{}:
		defer func() { <-statusVerificationSlots }()
	default:
		fail(w, r, http.StatusTooManyRequests, "native repository verification is busy")
		return
	}
	branch, revision, err := s.templateDefaultPosition(ctx, repo, actor)
	if err != nil {
		statusMutationError(w, r, err, "could not verify the shared template revision")
		return
	}
	repo, err = s.requireSharedRepositoryTemplate(ctx, db, id, nativeID, generation, actor, false)
	if err != nil {
		statusMutationError(w, r, err, "could not read the repository template")
		return
	}
	owner, err := s.repositoryRouteNamespace(ctx, repo)
	if err != nil {
		statusMutationError(w, r, err, "could not read the repository template")
		return
	}
	writeJSON(w, http.StatusOK, struct {
		repositoryTemplatePin
		Owner string `json:"owner"`
		Slug  string `json:"slug"`
	}{repositoryTemplatePin{id, nativeID, generation, branch, revision}, owner, repo.Slug})
}

func (s *Server) templateDefaultPosition(ctx context.Context, repo *repository, actor string) (string, string, error) {
	unavailable := &apiError{http.StatusServiceUnavailable, "could not verify the shared template revision"}
	workspace, err := s.repositoryWorkspace(ctx, repo)
	if err != nil || !mergeCloneMatches(workspace, repo) {
		return "", "", unavailable
	}
	token, err := s.accessToken(ctx, actor)
	if err != nil {
		return "", "", unavailable
	}
	info, err := s.runMirrorLore(ctx, workspace, token, false, "repository", "info", "--remote")
	if err != nil {
		return "", "", unavailable
	}
	branch := readDefaultBranch(info)
	if !fullMergeHash(branch, 32) {
		return "", "", &apiError{http.StatusConflict, "this repository has no verified default branch to use as a template"}
	}
	events, err := s.runMirrorLore(ctx, workspace, token, false, "--remote", "branch", "info", branch)
	if err != nil {
		return "", "", unavailable
	}
	tip, err := confirmedBranchTip(events, branch)
	if err != nil || !fullMergeHash(tip.Revision, 64) {
		return "", "", &apiError{http.StatusConflict, "the template default branch has no verified revision"}
	}
	return branch, tip.Revision, nil
}
