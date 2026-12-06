// Package issueapi serves the read-only issue, comment, and pull request
// listing endpoints for the Go backend.
//
// The HTTP contract mirrors the existing SvelteKit API clients: repository
// issue and comment listings are paginated, while the per-user issue and pull
// request listings return plain arrays. Reads resolve owner, collaborator, and
// organisation grants (in that order); public repositories may be read
// anonymously, while writes always require an authenticated caller with a
// suitable grant.
package issueapi

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"time"
)

// Register mounts the issue, comment, and pull request listing routes on mux.
//
// userID resolves the authenticated caller from the request. Returning an error
// or an empty id is treated as unauthenticated.
func Register(mux *http.ServeMux, db *sql.DB, userID func(*http.Request) (string, error)) {
	register(mux, newSQLStore(db), userID)
}

func register(mux *http.ServeMux, st store, userID func(*http.Request) (string, error)) {
	labels, _ := st.(labelStore)
	h := &handler{store: st, labels: labels, userID: userID}
	mux.HandleFunc("GET /api/v1/repos/{repo_id}/issues", h.listRepositoryIssues)
	mux.HandleFunc("POST /api/v1/repos/{repo_id}/issues", h.createIssue)
	mux.HandleFunc("GET /api/v1/repos/{repo_id}/issues/{issue_id}", h.getIssue)
	mux.HandleFunc("PATCH /api/v1/repos/{repo_id}/issues/{issue_id}", h.updateIssue)
	mux.HandleFunc("POST /api/v1/repos/{repo_id}/issues/{issue_id}/close", h.closeIssue)
	mux.HandleFunc("DELETE /api/v1/repos/{repo_id}/issues/{issue_id}", h.deleteIssue)
	mux.HandleFunc("GET /api/v1/user/issues", h.listUserIssues)
	mux.HandleFunc("GET /api/v1/issues/{issue_id}/comments", h.listIssueComments)
	mux.HandleFunc("POST /api/v1/issues/{issue_id}/comments", h.createComment)
	mux.HandleFunc("GET /api/v1/comments/{comment_id}", h.getComment)
	mux.HandleFunc("PATCH /api/v1/comments/{comment_id}", h.updateComment)
	mux.HandleFunc("DELETE /api/v1/comments/{comment_id}", h.deleteComment)
	mux.HandleFunc("GET /api/v1/user/pulls", h.listUserPullRequests)
	mux.HandleFunc("GET /api/v1/repos/{repo_id}/labels", h.listLabels)
	mux.HandleFunc("POST /api/v1/repos/{repo_id}/labels", h.createLabel)
	mux.HandleFunc("PATCH /api/v1/repos/{repo_id}/labels/{label_id}", h.updateLabel)
	mux.HandleFunc("DELETE /api/v1/repos/{repo_id}/labels/{label_id}", h.deleteLabel)
	mux.HandleFunc("GET /api/v1/repos/{repo_id}/milestones", h.listMilestones)
	mux.HandleFunc("POST /api/v1/repos/{repo_id}/milestones", h.createMilestone)
	mux.HandleFunc("PATCH /api/v1/repos/{repo_id}/milestones/{milestone_id}", h.updateMilestone)
	mux.HandleFunc("DELETE /api/v1/repos/{repo_id}/milestones/{milestone_id}", h.deleteMilestone)
	mux.HandleFunc("GET /api/v1/repos/{repo_id}/issues/{issue_id}/labels", h.listIssueLabels)
	mux.HandleFunc("PUT /api/v1/repos/{repo_id}/issues/{issue_id}/labels", h.replaceIssueLabels)
	mux.HandleFunc("PATCH /api/v1/repos/{repo_id}/issues/{issue_id}/milestone", h.setIssueMilestone)
}

type handler struct {
	store  store
	labels labelStore
	userID func(*http.Request) (string, error)
}

func (h *handler) authenticate(w http.ResponseWriter, r *http.Request) (string, bool) {
	caller, err := h.userID(r)
	if err != nil || caller == "" {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return "", false
	}
	return caller, true
}

// optionalCaller resolves the caller for read endpoints. A missing or invalid
// session becomes an anonymous request; the store then decides whether the
// repository is public. Unsafe methods still use authenticate.
func (h *handler) optionalCaller(r *http.Request) string {
	caller, err := h.userID(r)
	if err != nil {
		return ""
	}
	return caller
}

func (h *handler) listRepositoryIssues(w http.ResponseWriter, r *http.Request) {
	repoID := r.PathValue("repo_id")
	if !validUUID(repoID) {
		writeError(w, http.StatusUnprocessableEntity, "invalid repository ID")
		return
	}

	state, page, err := parseIssueFilter(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	ctx := r.Context()
	caller := h.optionalCaller(r)
	if err := h.store.authorizeRepository(ctx, repoID, caller); err != nil {
		writeStoreError(w, err)
		return
	}

	items, total, err := h.store.listRepositoryIssues(ctx, repoID, state, page.limit, page.offset)
	if err != nil {
		writeStoreError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, newPage(items, total, page))
}

func (h *handler) listUserIssues(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.authenticate(w, r)
	if !ok {
		return
	}

	items, err := h.store.listUserIssues(r.Context(), caller)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	if items == nil {
		items = []issueDTO{}
	}
	writeJSON(w, http.StatusOK, items)
}

func (h *handler) listIssueComments(w http.ResponseWriter, r *http.Request) {
	issueID := r.PathValue("issue_id")
	if !validUUID(issueID) {
		writeError(w, http.StatusUnprocessableEntity, "invalid issue ID")
		return
	}

	page, err := parsePagination(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	ctx := r.Context()
	caller := h.optionalCaller(r)
	if err := h.store.authorizeIssue(ctx, issueID, caller); err != nil {
		writeStoreError(w, err)
		return
	}

	items, total, err := h.store.listIssueComments(ctx, issueID, page.limit, page.offset)
	if err != nil {
		writeStoreError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, newPage(items, total, page))
}

func (h *handler) listUserPullRequests(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.authenticate(w, r)
	if !ok {
		return
	}

	items, err := h.store.listUserPullRequests(r.Context(), caller)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	if items == nil {
		items = []pullRequestDTO{}
	}
	writeJSON(w, http.StatusOK, items)
}

// createIssueRequest mirrors the required fields of the Rust DTO. Pointers let
// the handler distinguish a missing field (400) from an empty value (422).
type createIssueRequest struct {
	Title *string `json:"title"`
	Body  *string `json:"body"`
}

type updateIssueRequest struct {
	Title *string `json:"title"`
	Body  *string `json:"body"`
	State *string `json:"state"`
}

type createCommentRequest struct {
	Body *string `json:"body"`
}

type updateCommentRequest struct {
	Body *string `json:"body"`
}

func (h *handler) createIssue(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.authenticate(w, r)
	if !ok {
		return
	}

	repoID := r.PathValue("repo_id")
	if !validUUID(repoID) {
		writeError(w, http.StatusUnprocessableEntity, "invalid repository ID")
		return
	}

	var request createIssueRequest
	if !decodeJSON(w, r, &request) {
		return
	}
	if request.Title == nil || request.Body == nil {
		writeError(w, http.StatusBadRequest, "missing required field")
		return
	}
	if !validTitle(*request.Title) {
		writeError(w, http.StatusUnprocessableEntity, "title must be between 1 and 255 characters")
		return
	}

	issue, err := h.store.createIssue(r.Context(), repoID, caller, *request.Title, *request.Body)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, issue)
}

func (h *handler) getIssue(w http.ResponseWriter, r *http.Request) {
	issueID := r.PathValue("issue_id")
	if !validUUID(issueID) {
		writeError(w, http.StatusUnprocessableEntity, "invalid issue ID")
		return
	}

	caller := h.optionalCaller(r)
	issue, err := h.store.getIssue(r.Context(), issueID, caller)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, issue)
}

func (h *handler) updateIssue(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.authenticate(w, r)
	if !ok {
		return
	}

	issueID := r.PathValue("issue_id")
	if !validUUID(issueID) {
		writeError(w, http.StatusUnprocessableEntity, "invalid issue ID")
		return
	}

	var request updateIssueRequest
	if !decodeJSON(w, r, &request) {
		return
	}
	if request.Title == nil || request.Body == nil || request.State == nil {
		writeError(w, http.StatusBadRequest, "missing required field")
		return
	}
	if !validTitle(*request.Title) {
		writeError(w, http.StatusUnprocessableEntity, "title must be between 1 and 255 characters")
		return
	}
	if *request.State != "open" && *request.State != "closed" {
		writeError(w, http.StatusBadRequest, "invalid issue state")
		return
	}

	issue, err := h.store.updateIssue(r.Context(), issueID, caller, *request.Title, *request.Body, *request.State)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, issue)
}

func (h *handler) closeIssue(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.authenticate(w, r)
	if !ok {
		return
	}

	issueID := r.PathValue("issue_id")
	if !validUUID(issueID) {
		writeError(w, http.StatusUnprocessableEntity, "invalid issue ID")
		return
	}

	issue, err := h.store.closeIssue(r.Context(), issueID, caller)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, issue)
}

func (h *handler) deleteIssue(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.authenticate(w, r)
	if !ok {
		return
	}

	issueID := r.PathValue("issue_id")
	if !validUUID(issueID) {
		writeError(w, http.StatusUnprocessableEntity, "invalid issue ID")
		return
	}

	if err := h.store.deleteIssue(r.Context(), issueID, caller); err != nil {
		writeStoreError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *handler) createComment(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.authenticate(w, r)
	if !ok {
		return
	}

	issueID := r.PathValue("issue_id")
	if !validUUID(issueID) {
		writeError(w, http.StatusUnprocessableEntity, "invalid issue ID")
		return
	}

	var request createCommentRequest
	if !decodeJSON(w, r, &request) {
		return
	}
	if request.Body == nil {
		writeError(w, http.StatusBadRequest, "missing required field")
		return
	}
	if *request.Body == "" {
		writeError(w, http.StatusUnprocessableEntity, "comment body must not be empty")
		return
	}

	comment, err := h.store.createComment(r.Context(), issueID, caller, *request.Body)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, comment)
}

func (h *handler) getComment(w http.ResponseWriter, r *http.Request) {
	commentID := r.PathValue("comment_id")
	if !validUUID(commentID) {
		writeError(w, http.StatusUnprocessableEntity, "invalid comment ID")
		return
	}

	caller := h.optionalCaller(r)
	comment, err := h.store.getComment(r.Context(), commentID, caller)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, comment)
}

func (h *handler) updateComment(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.authenticate(w, r)
	if !ok {
		return
	}

	commentID := r.PathValue("comment_id")
	if !validUUID(commentID) {
		writeError(w, http.StatusUnprocessableEntity, "invalid comment ID")
		return
	}

	var request updateCommentRequest
	if !decodeJSON(w, r, &request) {
		return
	}
	if request.Body == nil {
		writeError(w, http.StatusBadRequest, "missing required field")
		return
	}
	if *request.Body == "" {
		writeError(w, http.StatusUnprocessableEntity, "comment body must not be empty")
		return
	}

	comment, err := h.store.updateComment(r.Context(), commentID, caller, *request.Body)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, comment)
}

func (h *handler) deleteComment(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.authenticate(w, r)
	if !ok {
		return
	}

	commentID := r.PathValue("comment_id")
	if !validUUID(commentID) {
		writeError(w, http.StatusUnprocessableEntity, "invalid comment ID")
		return
	}

	if err := h.store.deleteComment(r.Context(), commentID, caller); err != nil {
		writeStoreError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func decodeJSON(w http.ResponseWriter, r *http.Request, destination any) bool {
	if err := json.NewDecoder(r.Body).Decode(destination); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return false
	}
	return true
}

func validTitle(title string) bool {
	return len(title) > 0 && len(title) <= 255
}

// pageParams holds the clamped pagination values used by listing queries.
type pageParams struct {
	page    int
	perPage int
	limit   int
	offset  int
}

func parsePagination(r *http.Request) (pageParams, error) {
	p := pageParams{page: 1, perPage: 20}
	q := r.URL.Query()

	if raw := q.Get("page"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 {
			return pageParams{}, fmt.Errorf("invalid page")
		}
		p.page = n
	}
	if raw := q.Get("per_page"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 {
			return pageParams{}, fmt.Errorf("invalid per_page")
		}
		p.perPage = n
	}

	if p.page < 1 {
		p.page = 1
	}
	p.perPage = clamp(p.perPage, 1, 100)
	p.limit = p.perPage
	p.offset = (p.page - 1) * p.perPage
	return p, nil
}

func parseIssueFilter(r *http.Request) (string, pageParams, error) {
	page, err := parsePagination(r)
	if err != nil {
		return "", pageParams{}, err
	}

	state := r.URL.Query().Get("state")
	switch state {
	case "open", "closed":
		return state, page, nil
	default:
		return "", page, nil
	}
}

func clamp(value, minimum, maximum int) int {
	if value < minimum {
		return minimum
	}
	if value > maximum {
		return maximum
	}
	return value
}

// page is the JSON shape of PaginatedResponse used by repository listings.
type page[T any] struct {
	Items      []T `json:"items"`
	Total      int `json:"total"`
	Page       int `json:"page"`
	PerPage    int `json:"per_page"`
	TotalPages int `json:"total_pages"`
}

func newPage[T any](items []T, total int, p pageParams) page[T] {
	if items == nil {
		items = []T{}
	}
	totalPages := 0
	if p.perPage > 0 {
		totalPages = (total + p.perPage - 1) / p.perPage
	}
	return page[T]{
		Items:      items,
		Total:      total,
		Page:       p.page,
		PerPage:    p.perPage,
		TotalPages: totalPages,
	}
}

func writeStoreError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, errForbidden):
		writeError(w, http.StatusForbidden, err.Error())
	case errors.Is(err, errIssuesDisabled):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, errConflict):
		writeError(w, http.StatusConflict, err.Error())
	default:
		writeError(w, http.StatusInternalServerError, "internal server error")
	}
}

type errorResponse struct {
	Error string `json:"error"`
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, errorResponse{Error: message})
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

func validUUID(value string) bool {
	return uuidPattern.MatchString(value)
}

var timestampLayouts = []string{
	time.RFC3339Nano,
	"2006-01-02 15:04:05.999999999-07:00",
	"2006-01-02 15:04:05.999999999 -07:00",
	"2006-01-02 15:04:05.999999999",
	"2006-01-02 15:04:05",
	"2006-01-02T15:04:05.999999999",
	"2006-01-02T15:04:05",
	"2006-01-02",
}

// formatTimestamp normalizes database timestamp values, which may arrive as
// time.Time, string, or []byte depending on the driver, to RFC 3339.
func formatTimestamp(value any) (string, error) {
	switch typed := value.(type) {
	case time.Time:
		return typed.UTC().Format(time.RFC3339Nano), nil
	case string:
		return parseTimestamp(typed)
	case []byte:
		return parseTimestamp(string(typed))
	default:
		return "", fmt.Errorf("unsupported timestamp %T", value)
	}
}

func parseTimestamp(value string) (string, error) {
	for _, layout := range timestampLayouts {
		if parsed, err := time.Parse(layout, value); err == nil {
			return parsed.UTC().Format(time.RFC3339Nano), nil
		}
	}
	return "", fmt.Errorf("invalid timestamp %q", value)
}
