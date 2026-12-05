package repoapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"strconv"
	"strings"
)

type treeEntryResponse struct {
	Path string `json:"path"`
	Kind string `json:"kind"`
}

type treeResponse struct {
	Entries  []treeEntryResponse `json:"entries"`
	Revision string              `json:"revision"`
}

type fileResponse struct {
	Content  string `json:"content"`
	IsBinary bool   `json:"is_binary"`
	Path     string `json:"path"`
	Revision string `json:"revision"`
}

type historyEntryResponse struct {
	Revision string `json:"revision"`
	Summary  string `json:"summary"`
}

type historyResponse struct {
	Entries []historyEntryResponse `json:"entries"`
	HasMore bool                   `json:"has_more"`
}

type readmeResponse struct {
	Content string `json:"content"`
	Path    string `json:"path"`
}

type commitRequest struct {
	Message string   `json:"message"`
	Files   []string `json:"files"`
}

type commitResponse struct {
	Revision string `json:"revision"`
	Message  string `json:"message"`
}

func (s *Server) requireLore(w http.ResponseWriter, r *http.Request) bool {
	if s.lore == nil {
		fail(w, r, http.StatusServiceUnavailable, "lore integration is not available")
		return false
	}
	return true
}

func (s *Server) repositoryWorkspace(ctx context.Context, repo *repository) (string, error) {
	return s.workspacePath(repo.StorageID)
}

func (s *Server) getTree(w http.ResponseWriter, r *http.Request) {
	callerID, ok := s.caller(w, r, true)
	if !ok {
		return
	}
	repoID := r.PathValue("repo_id")
	if !isUUID(repoID) {
		fail(w, r, http.StatusUnprocessableEntity, "invalid repository ID")
		return
	}
	if !s.requireLore(w, r) {
		return
	}
	repo, err := s.repositoryForView(r.Context(), repoID, callerID)
	if err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return
	}
	workspace, err := s.repositoryWorkspace(r.Context(), repo)
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "invalid repository storage path")
		return
	}

	path := r.URL.Query().Get("path")
	if path != "" && !validRepositoryPath(path) {
		fail(w, r, http.StatusUnprocessableEntity, "invalid repository path")
		return
	}
	revision := r.URL.Query().Get("revision")

	args := []string{"repository", "dump"}
	if isRevisionHash(revision) {
		args = append(args, "--revision", revision)
	}
	if path != "" {
		args = append(args, "--path", path)
	}
	events, err := s.runLore(r.Context(), workspace, true, args...)
	if err != nil {
		api := loreFailure(err)
		fail(w, r, api.status, api.message)
		return
	}

	entries := make([]treeEntryResponse, 0)
	for _, event := range events {
		if event.TagName != "repositoryStateDumpNode" {
			continue
		}
		var node loreDumpNode
		if err := json.Unmarshal(event.Data, &node); err != nil {
			continue
		}
		kind := "file"
		// Current Lore marks directories with a "child" payload and a trailing
		// slash; mode is zero for both files and directories.
		if strings.HasPrefix(node.TypeData, "child") || strings.HasSuffix(node.Name, "/") {
			kind = "dir"
		}
		name := strings.TrimSuffix(node.Name, "/")
		if !validRepositoryPath(name) {
			continue
		}
		entries = append(entries, treeEntryResponse{Path: name, Kind: kind})
	}
	writeJSON(w, http.StatusOK, treeResponse{Entries: entries, Revision: "HEAD"})
}

func (s *Server) getFile(w http.ResponseWriter, r *http.Request) {
	callerID, ok := s.caller(w, r, true)
	if !ok {
		return
	}
	repoID := r.PathValue("repo_id")
	if !isUUID(repoID) {
		fail(w, r, http.StatusUnprocessableEntity, "invalid repository ID")
		return
	}
	if !s.requireLore(w, r) {
		return
	}
	repo, err := s.repositoryForView(r.Context(), repoID, callerID)
	if err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return
	}
	workspace, err := s.repositoryWorkspace(r.Context(), repo)
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "invalid repository storage path")
		return
	}

	path := r.URL.Query().Get("path")
	if !validRepositoryPath(path) {
		fail(w, r, http.StatusUnprocessableEntity, "invalid file path")
		return
	}
	revision := r.URL.Query().Get("revision")
	if !isRevisionHash(revision) {
		revision = ""
	}
	content, err := s.fetchFileBytes(r.Context(), workspace, path, revision)
	if err != nil {
		api := loreFailure(err)
		fail(w, r, api.status, api.message)
		return
	}
	isBinary := bytes.Contains(content, []byte{0})
	display := string(content)
	if isBinary {
		display = "[binary file]"
	} else if len(content) > 1024*1024 {
		display = string(content[:1024*1024]) + "\n... [truncated at 1MB]"
	}
	writeJSON(w, http.StatusOK, fileResponse{
		Content:  display,
		IsBinary: isBinary,
		Path:     path,
		Revision: "HEAD",
	})
}

func (s *Server) fetchFileBytes(ctx context.Context, workspace, path, revision string) ([]byte, error) {
	tmp, err := os.CreateTemp(workspace, ".sourcelab-file-*")
	if err != nil {
		return nil, err
	}
	tmpName := tmp.Name()
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return nil, err
	}
	_ = os.Remove(tmpName)

	args := []string{"file", "write", "--path", path, "--output", tmpName}
	if revision != "" {
		args = append(args, "--revision", revision)
	}
	if _, err := s.runLore(ctx, workspace, true, args...); err != nil {
		_ = os.Remove(tmpName)
		return nil, err
	}
	defer os.Remove(tmpName)
	return os.ReadFile(tmpName)
}

func (s *Server) getHistory(w http.ResponseWriter, r *http.Request) {
	callerID, ok := s.caller(w, r, true)
	if !ok {
		return
	}
	repoID := r.PathValue("repo_id")
	if !isUUID(repoID) {
		fail(w, r, http.StatusUnprocessableEntity, "invalid repository ID")
		return
	}
	if !s.requireLore(w, r) {
		return
	}
	repo, err := s.repositoryForView(r.Context(), repoID, callerID)
	if err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return
	}
	workspace, err := s.repositoryWorkspace(r.Context(), repo)
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "invalid repository storage path")
		return
	}

	limit := 50
	if value := r.URL.Query().Get("limit"); value != "" {
		parsed, parseErr := strconv.Atoi(value)
		if parseErr != nil || parsed < 1 {
			fail(w, r, http.StatusUnprocessableEntity, "invalid history limit")
			return
		}
		limit = parsed
	}
	if limit > 200 {
		limit = 200
	}

	events, err := s.runLore(r.Context(), workspace, true, "history", strconv.Itoa(limit))
	if err != nil {
		api := loreFailure(err)
		fail(w, r, api.status, api.message)
		return
	}

	entries := make([]historyEntryResponse, 0)
	for _, event := range events {
		switch event.TagName {
		case "revisionHistoryEntry":
			var entry loreHistoryEntry
			if err := json.Unmarshal(event.Data, &entry); err != nil || entry.Revision == "" {
				continue
			}
			entries = append(entries, historyEntryResponse{Revision: entry.Revision, Summary: "No message"})
		case "metadata":
			var metadata loreMetadata
			if err := json.Unmarshal(event.Data, &metadata); err != nil || metadata.Key != "message" {
				continue
			}
			var summary string
			if err := json.Unmarshal(metadata.Value.Data, &summary); err == nil && len(entries) > 0 {
				entries[len(entries)-1].Summary = summary
			}
		}
	}
	writeJSON(w, http.StatusOK, historyResponse{
		Entries: entries,
		HasMore: len(entries) >= limit,
	})
}

func (s *Server) getReadme(w http.ResponseWriter, r *http.Request) {
	callerID, ok := s.caller(w, r, true)
	if !ok {
		return
	}
	repoID := r.PathValue("repo_id")
	if !isUUID(repoID) {
		fail(w, r, http.StatusUnprocessableEntity, "invalid repository ID")
		return
	}
	if !s.requireLore(w, r) {
		return
	}
	repo, err := s.repositoryForView(r.Context(), repoID, callerID)
	if err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return
	}
	workspace, err := s.repositoryWorkspace(r.Context(), repo)
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "invalid repository storage path")
		return
	}

	candidates := []string{"README.md", "readme.md", "README.rst", "README.txt", "README"}
	for _, candidate := range candidates {
		content, fileErr := s.fetchFileBytes(r.Context(), workspace, candidate, "")
		if fileErr != nil {
			continue
		}
		if len(content) == 0 || bytes.Contains(content, []byte{0}) {
			continue
		}
		writeJSON(w, http.StatusOK, readmeResponse{Content: string(content), Path: candidate})
		return
	}
	fail(w, r, http.StatusNotFound, "README not found")
}

func (s *Server) commitFiles(w http.ResponseWriter, r *http.Request) {
	callerID, ok := s.caller(w, r, true)
	if !ok {
		return
	}
	repoID := r.PathValue("repo_id")
	if !isUUID(repoID) {
		fail(w, r, http.StatusUnprocessableEntity, "invalid repository ID")
		return
	}
	if !s.requireLore(w, r) {
		return
	}
	repo, err := s.repositoryForView(r.Context(), repoID, callerID)
	if err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return
	}

	allowed, err := s.hasRepositoryPermission(r.Context(), repo, callerID, permPushRepository)
	if err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return
	}
	if !allowed {
		fail(w, r, http.StatusForbidden, "insufficient permissions to push")
		return
	}

	var body commitRequest
	if err := decodeJSON(r, &body); err != nil {
		fail(w, r, http.StatusBadRequest, "invalid request body")
		return
	}
	if strings.TrimSpace(body.Message) == "" {
		fail(w, r, http.StatusUnprocessableEntity, "commit message is required")
		return
	}
	for _, file := range body.Files {
		if !validRepositoryPath(file) {
			fail(w, r, http.StatusUnprocessableEntity, "invalid file path: "+file)
			return
		}
	}
	workspace, err := s.repositoryWorkspace(r.Context(), repo)
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "invalid repository storage path")
		return
	}

	for _, file := range body.Files {
		if _, err := s.runLore(r.Context(), workspace, true, "stage", file); err != nil {
			api := loreFailure(err)
			fail(w, r, api.status, "stage failed: "+api.message)
			return
		}
	}
	events, err := s.runLore(r.Context(), workspace, true, "commit", body.Message)
	if err != nil {
		api := loreFailure(err)
		fail(w, r, api.status, "commit failed: "+api.message)
		return
	}

	revision := ""
	for _, event := range events {
		if event.TagName != "revisionCommitRevision" {
			continue
		}
		var commit loreCommitRevision
		if err := json.Unmarshal(event.Data, &commit); err == nil {
			revision = commit.Revision
		}
	}
	writeJSON(w, http.StatusOK, commitResponse{Revision: revision, Message: body.Message})
}
