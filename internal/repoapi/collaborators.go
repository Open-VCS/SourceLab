package repoapi

import (
	"context"
	"net/http"

	"github.com/google/uuid"
)

type addCollaboratorRequest struct {
	UserID string `json:"user_id"`
	Role   string `json:"role"`
}

type updateCollaboratorRequest struct {
	Role string `json:"role"`
}

type collaboratorUserResponse struct {
	ID           string `json:"id"`
	RepositoryID string `json:"repository_id"`
	UserID       string `json:"user_id"`
	Username     string `json:"username"`
	Role         string `json:"role"`
	CreatedAt    string `json:"created_at"`
}

func (s *Server) collaboratorUserResponseFor(ctx context.Context, c collaborator) collaboratorUserResponse {
	username, _ := s.usernameByID(ctx, c.UserID)
	return collaboratorUserResponse{
		ID:           c.ID,
		RepositoryID: c.RepositoryID,
		UserID:       c.UserID,
		Username:     username,
		Role:         c.Role,
		CreatedAt:    normalizeTimestamp(c.CreatedAt),
	}
}

func (s *Server) listCollaboratorUsers(ctx context.Context, repoID string) ([]collaboratorUserResponse, error) {
	rows, err := s.listCollaboratorRows(ctx, repoID)
	if err != nil {
		return nil, err
	}
	responses := make([]collaboratorUserResponse, 0, len(rows))
	for _, row := range rows {
		responses = append(responses, s.collaboratorUserResponseFor(ctx, row))
	}
	return responses, nil
}

func (s *Server) listCollaborators(w http.ResponseWriter, r *http.Request) {
	callerID, ok := s.caller(w, r, true)
	if !ok {
		return
	}
	repoID := r.PathValue("repo_id")
	if !isUUID(repoID) {
		fail(w, r, http.StatusUnprocessableEntity, "invalid repository ID")
		return
	}
	repo, err := s.findRepository(r.Context(), repoID)
	if err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return
	}
	if repo == nil || !repo.isUserVisible() {
		fail(w, r, http.StatusNotFound, "repository not found")
		return
	}
	allowed, err := s.canView(r.Context(), repo, callerID)
	if err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return
	}
	if !allowed {
		fail(w, r, http.StatusForbidden, "insufficient permissions to list collaborators")
		return
	}

	responses, err := s.listCollaboratorUsers(r.Context(), repoID)
	if err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return
	}
	writeJSON(w, http.StatusOK, responses)
}

func (s *Server) addCollaborator(w http.ResponseWriter, r *http.Request) {
	callerID, ok := s.caller(w, r, true)
	if !ok {
		return
	}
	repoID := r.PathValue("repo_id")
	if !isUUID(repoID) {
		fail(w, r, http.StatusUnprocessableEntity, "invalid repository ID")
		return
	}

	var body addCollaboratorRequest
	if err := decodeJSON(r, &body); err != nil {
		fail(w, r, http.StatusBadRequest, "invalid request body")
		return
	}
	if !isUUID(body.UserID) {
		fail(w, r, http.StatusUnprocessableEntity, "invalid user ID")
		return
	}
	if !validCollaboratorRole(body.Role) {
		fail(w, r, http.StatusUnprocessableEntity, "invalid collaborator role")
		return
	}

	repo, err := s.findRepository(r.Context(), repoID)
	if err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return
	}
	if repo == nil || !repo.isUserVisible() {
		fail(w, r, http.StatusNotFound, "repository not found")
		return
	}
	allowed, err := s.canAdmin(r.Context(), repo, callerID)
	if err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return
	}
	if !allowed {
		fail(w, r, http.StatusForbidden, "insufficient permissions to manage collaborators")
		return
	}
	// The target must be a registered VersionLab user.
	if _, err := s.usernameByID(r.Context(), body.UserID); err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, "target user not found")
		return
	}

	_, exists, err := s.collaboratorRole(r.Context(), repoID, body.UserID)
	if err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return
	}
	if exists {
		fail(w, r, http.StatusConflict, "user is already a collaborator on this repository")
		return
	}

	created := collaborator{
		ID:           uuid.NewString(),
		RepositoryID: repoID,
		UserID:       body.UserID,
		Role:         body.Role,
		CreatedAt:    nowTimestamp(),
	}
	if err := s.auditMutation(r.Context(), callerID, repoID, "add_collaborator", func(tx *Server) error {
		return tx.insertCollaborator(r.Context(), created)
	}); err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return
	}
	writeJSON(w, http.StatusCreated, s.collaboratorUserResponseFor(r.Context(), created))
}

func (s *Server) updateCollaborator(w http.ResponseWriter, r *http.Request) {
	callerID, ok := s.caller(w, r, true)
	if !ok {
		return
	}
	repoID := r.PathValue("repo_id")
	if !isUUID(repoID) {
		fail(w, r, http.StatusUnprocessableEntity, "invalid repository ID")
		return
	}
	userID := r.PathValue("user_id")
	if !isUUID(userID) {
		fail(w, r, http.StatusUnprocessableEntity, "invalid user ID")
		return
	}
	var body updateCollaboratorRequest
	if err := decodeJSON(r, &body); err != nil {
		fail(w, r, http.StatusBadRequest, "invalid request body")
		return
	}
	if !validCollaboratorRole(body.Role) {
		fail(w, r, http.StatusUnprocessableEntity, "invalid collaborator role")
		return
	}
	repo, err := s.findRepository(r.Context(), repoID)
	if err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return
	}
	if repo == nil || !repo.isUserVisible() {
		fail(w, r, http.StatusNotFound, "repository not found")
		return
	}
	allowed, err := s.canAdmin(r.Context(), repo, callerID)
	if err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return
	}
	if !allowed {
		fail(w, r, http.StatusForbidden, "insufficient permissions to manage collaborators")
		return
	}
	role, exists, err := s.collaboratorRole(r.Context(), repoID, userID)
	if err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return
	}
	if !exists {
		fail(w, r, http.StatusNotFound, "collaborator not found")
		return
	}
	if role != body.Role {
		if err := s.auditMutation(r.Context(), callerID, repoID, "update_collaborator", func(tx *Server) error {
			return tx.updateCollaboratorRole(r.Context(), repoID, userID, body.Role)
		}); err != nil {
			api := normalizeError(err)
			fail(w, r, api.status, api.message)
			return
		}
	}
	updated, err := s.listCollaboratorUsers(r.Context(), repoID)
	if err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return
	}
	for _, candidate := range updated {
		if candidate.UserID == userID {
			writeJSON(w, http.StatusOK, candidate)
			return
		}
	}
	fail(w, r, http.StatusNotFound, "collaborator not found")
}

func (s *Server) removeCollaborator(w http.ResponseWriter, r *http.Request) {
	callerID, ok := s.caller(w, r, true)
	if !ok {
		return
	}
	repoID := r.PathValue("repo_id")
	if !isUUID(repoID) {
		fail(w, r, http.StatusUnprocessableEntity, "invalid repository ID")
		return
	}
	userID := r.PathValue("user_id")
	if !isUUID(userID) {
		fail(w, r, http.StatusUnprocessableEntity, "invalid user ID")
		return
	}

	repo, err := s.findRepository(r.Context(), repoID)
	if err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return
	}
	if repo == nil || !repo.isUserVisible() {
		fail(w, r, http.StatusNotFound, "repository not found")
		return
	}
	allowed, err := s.canAdmin(r.Context(), repo, callerID)
	if err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return
	}
	if !allowed {
		fail(w, r, http.StatusForbidden, "insufficient permissions to manage collaborators")
		return
	}
	if err := s.auditMutation(r.Context(), callerID, repoID, "remove_collaborator", func(tx *Server) error {
		return tx.deleteCollaboratorRow(r.Context(), repoID, userID)
	}); err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
