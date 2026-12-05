package repoapi

import (
	"net/http"

	"github.com/google/uuid"
)

type addCollaboratorRequest struct {
	UserID string `json:"user_id"`
	Role   string `json:"role"`
}

type collaboratorResponse struct {
	ID           string `json:"id"`
	RepositoryID string `json:"repository_id"`
	UserID       string `json:"user_id"`
	Role         string `json:"role"`
	CreatedAt    string `json:"created_at"`
}

func collaboratorResponseFor(c collaborator) collaboratorResponse {
	return collaboratorResponse{
		ID:           c.ID,
		RepositoryID: c.RepositoryID,
		UserID:       c.UserID,
		Role:         c.Role,
		CreatedAt:    normalizeTimestamp(c.CreatedAt),
	}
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
	if repo == nil {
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

	rows, err := s.listCollaboratorRows(r.Context(), repoID)
	if err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return
	}
	responses := make([]collaboratorResponse, 0, len(rows))
	for _, row := range rows {
		responses = append(responses, collaboratorResponseFor(row))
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
	if repo == nil {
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
	if err := s.insertCollaborator(r.Context(), created); err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return
	}
	writeJSON(w, http.StatusCreated, collaboratorResponseFor(created))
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
	if repo == nil {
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
	if err := s.deleteCollaboratorRow(r.Context(), repoID, userID); err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
