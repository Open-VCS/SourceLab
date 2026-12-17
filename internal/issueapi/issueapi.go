// Package issueapi serves the issue, comment, tag, milestone, and pull request
// endpoints for the Go backend.
//
// The HTTP contract mirrors the existing SvelteKit API clients: repository
// issue and comment listings are paginated, while the per-user issue and pull
// request listings return plain arrays. Reads resolve owner, collaborator, and
// teamNamespace grants (in that order); public repositories may be read
// anonymously, while writes always require an authenticated caller with a
// suitable grant.
package issueapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Open-VCS/SourceLab/internal/httpjson"
	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/listpage"
	"github.com/Open-VCS/SourceLab/internal/timeutil"
	"github.com/Open-VCS/SourceLab/internal/uuidutil"
	"github.com/Open-VCS/SourceLab/internal/worksearch"
)

// Register mounts the issue, comment, and pull request listing routes on mux.
//
// userID resolves the authenticated caller from the request. Returning an error
// or an empty id is treated as unauthenticated.
func Register(mux *http.ServeMux, db *sql.DB, userID func(*http.Request) (string, error)) {
	RegisterWithConfiguration(mux, db, userID, nil)
}

// RegisterWithConfiguration uses the live instance policy for issue intake.
func RegisterWithConfiguration(mux *http.ServeMux, db *sql.DB, userID func(*http.Request) (string, error), config *instanceconfig.Manager) *RepositoryReads {
	st := newSQLStore(db)
	st.newIssueRestriction = config.NewIssueRestriction
	st.configuration = config
	h := register(mux, st, userID, config)
	registerIssueBoard(mux, st, userID)
	registerIssueHierarchy(mux, st, userID, config)
	registerIssueDependencies(mux, st, userID, config)
	registerIssueDuplicates(mux, st, userID, config)
	registerIssueFields(mux, st, userID, config)
	registerTeamIssueBoard(mux, st, userID)
	registerTeamProjectBoard(mux, st, userID)
	registerTeamMilestones(mux, st, userID)
	return &RepositoryReads{handler: h, store: st}
}

func register(mux *http.ServeMux, st store, userID func(*http.Request) (string, error), configs ...*instanceconfig.Manager) *handler {
	var config *instanceconfig.Manager
	if len(configs) > 0 {
		config = configs[0]
	}
	labels, _ := st.(labelStore)
	assignees, _ := st.(assigneeStore)
	h := &handler{store: st, labels: labels, assignees: assignees, userID: userID, configuration: config}
	mux.HandleFunc("GET /api/v1/repos/{repo_id}/issues", h.listRepositoryIssues)
	mux.HandleFunc("POST /api/v1/repos/{repo_id}/issues", h.createIssue)
	mux.HandleFunc("GET /api/v1/repos/{repo_id}/issues/{issue_id}", h.getIssue)
	mux.HandleFunc("PATCH /api/v1/repos/{repo_id}/issues/{issue_id}", h.updateIssue)
	mux.HandleFunc("POST /api/v1/repos/{repo_id}/issues/{issue_id}/close", h.closeIssue)
	mux.HandleFunc("POST /api/v1/repos/{repo_id}/issues/{issue_id}/reopen", h.reopenIssue)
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
	mux.HandleFunc("GET /api/v1/repos/{repo_id}/issues/{issue_id}/assignees", h.listIssueAssignees)
	mux.HandleFunc("PUT /api/v1/repos/{repo_id}/issues/{issue_id}/assignees", h.replaceIssueAssignees)
	mux.HandleFunc("PATCH /api/v1/repos/{repo_id}/issues/{issue_id}/milestone", h.setIssueMilestone)
	return h
}

type handler struct {
	store         store
	labels        labelStore
	assignees     assigneeStore
	userID        func(*http.Request) (string, error)
	configuration *instanceconfig.Manager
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
	h.listRepositoryIssuesAs(w, r, h.optionalCaller(r), h.store.authorizeRepository)
}

func (h *handler) listRepositoryIssuesAs(w http.ResponseWriter, r *http.Request, caller string, authorize func(context.Context, string, string) error) {
	repoID := r.PathValue("repo_id")
	if !validUUID(repoID) {
		writeError(w, http.StatusUnprocessableEntity, "invalid repository ID")
		return
	}

	filter, page, err := parseIssueFilter(r, h.configuration.RepositoryWorkItemsPerPage())
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	ctx := r.Context()
	if err := authorize(ctx, repoID, caller); err != nil {
		writeStoreError(w, err)
		return
	}

	items, total, err := h.store.listRepositoryIssues(ctx, repoID, filter, page.Size, page.Offset())
	if err != nil {
		writeStoreError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, listpage.NewResult(items, total, page))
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
	Title       *string   `json:"title"`
	Body        *string   `json:"body"`
	LabelIDs    *[]string `json:"label_ids"`
	MilestoneID *string   `json:"milestone_id"`
	AssigneeIDs *[]string `json:"assignee_ids"`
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

	options, err := parseIssueCreateOptions(request)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}

	issue, err := h.store.createIssue(r.Context(), repoID, caller, *request.Title, *request.Body, options)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, issue)
}

// parseIssueCreateOptions validates the optional relations accepted by the
// create endpoint. The zero value keeps title/body-only requests unchanged.
func parseIssueCreateOptions(request createIssueRequest) (issueCreateOptions, error) {
	var options issueCreateOptions
	if request.LabelIDs != nil {
		if len(*request.LabelIDs) > maxIssueLabelsPerRequest {
			return issueCreateOptions{}, fmt.Errorf("too many labels")
		}
		labelIDs, err := normalizeIDs(*request.LabelIDs)
		if err != nil {
			return issueCreateOptions{}, fmt.Errorf("invalid label ID")
		}
		options.LabelIDs = labelIDs
	}
	if request.MilestoneID != nil && *request.MilestoneID != "" {
		if !validUUID(*request.MilestoneID) {
			return issueCreateOptions{}, fmt.Errorf("invalid milestone ID")
		}
		milestoneID := *request.MilestoneID
		options.MilestoneID = &milestoneID
	}
	if request.AssigneeIDs != nil {
		if len(*request.AssigneeIDs) > maxIssueAssigneesPerRequest {
			return issueCreateOptions{}, fmt.Errorf("too many assignees")
		}
		assigneeIDs, err := normalizeIDs(*request.AssigneeIDs)
		if err != nil {
			return issueCreateOptions{}, fmt.Errorf("invalid assignee ID")
		}
		options.AssigneeIDs = assigneeIDs
	}
	return options, nil
}

func (h *handler) getIssue(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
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

func (h *handler) lifecycleIssueID(w http.ResponseWriter, r *http.Request) (string, bool) {
	issueID := r.PathValue("issue_id")
	if !validUUID(issueID) {
		writeError(w, http.StatusUnprocessableEntity, "invalid issue ID")
		return "", false
	}
	repoID := r.PathValue("repo_id")
	if !validUUID(repoID) {
		writeError(w, http.StatusUnprocessableEntity, "invalid repository ID")
		return "", false
	}
	actual, err := h.store.issueRepository(r.Context(), issueID)
	if err != nil {
		writeStoreError(w, err)
		return "", false
	}
	if actual != repoID {
		writeError(w, http.StatusNotFound, "issue not found")
		return "", false
	}
	return issueID, true
}

func (h *handler) updateIssue(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.authenticate(w, r)
	if !ok {
		return
	}

	issueID, ok := h.lifecycleIssueID(w, r)
	if !ok {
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

	issueID, ok := h.lifecycleIssueID(w, r)
	if !ok {
		return
	}

	issue, err := h.store.closeIssue(r.Context(), issueID, caller)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, issue)
}

func (h *handler) reopenIssue(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.authenticate(w, r)
	if !ok {
		return
	}

	issueID, ok := h.lifecycleIssueID(w, r)
	if !ok {
		return
	}

	issue, err := h.store.reopenIssue(r.Context(), issueID, caller)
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

	issueID, ok := h.lifecycleIssueID(w, r)
	if !ok {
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
	page, err := listpage.Parse(r.URL.Query(), 20)
	if err != nil {
		return pageParams{}, err
	}
	return pageParams{page: page.Number, perPage: page.Size, limit: page.Size, offset: page.Offset()}, nil
}

// maxIssueFilterValues bounds the comma-separated label filter.
const maxIssueFilterValues = 100

// parseIssueFilter reads the additive repository issue filters. Unknown states
// remain ignored for backwards compatibility; malformed additive values are
// rejected with a 4xx instead of reaching the store.
func parseIssueFilter(r *http.Request, defaultSize int) (issueFilter, listpage.Request, error) {
	page, err := listpage.Parse(r.URL.Query(), defaultSize)
	if err != nil {
		return issueFilter{}, listpage.Request{}, err
	}

	query := r.URL.Query()
	filter := issueFilter{Sort: "created", Order: "desc"}

	switch state := query.Get("state"); state {
	case "open", "closed":
		filter.State = state
	}

	if raw := query.Get("q"); raw != "" {
		filter.Query = clampString(raw, worksearch.MaxBytes)
	}

	if raw := query.Get("number"); raw != "" {
		number, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || number < 1 {
			return issueFilter{}, listpage.Request{}, fmt.Errorf("invalid issue number")
		}
		filter.Number = number
	}

	if raw := query.Get("labels"); raw != "" {
		values := splitCommaList(raw)
		if len(values) > maxIssueFilterValues {
			return issueFilter{}, listpage.Request{}, fmt.Errorf("too many labels")
		}
		labelIDs, err := normalizeIDs(values)
		if err != nil {
			return issueFilter{}, listpage.Request{}, fmt.Errorf("invalid label filter")
		}
		filter.LabelIDs = labelIDs
	}

	if raw, ok := query["milestone"]; ok {
		value := raw[len(raw)-1]
		switch {
		case value == "":
			// An empty value means the filter was not supplied.
		case value == "none":
			empty := ""
			filter.Milestone = &empty
		case validUUID(value):
			id := value
			filter.Milestone = &id
		default:
			return issueFilter{}, listpage.Request{}, fmt.Errorf("invalid milestone filter")
		}
	}

	if raw, ok := query["assignee"]; ok {
		value := raw[len(raw)-1]
		switch {
		case value == "":
			// An empty value means the filter was not supplied.
		case value == "none":
			empty := ""
			filter.Assignee = &empty
		case validUUID(value):
			id := value
			filter.Assignee = &id
		default:
			return issueFilter{}, listpage.Request{}, fmt.Errorf("invalid assignee filter")
		}
	}

	switch sort := query.Get("sort"); sort {
	case "", "created":
		filter.Sort = "created"
	case "title":
		filter.Sort = "title"
	default:
		return issueFilter{}, listpage.Request{}, fmt.Errorf("invalid sort")
	}

	switch order := query.Get("order"); order {
	case "", "desc":
		filter.Order = "desc"
	case "asc":
		filter.Order = "asc"
	default:
		return issueFilter{}, listpage.Request{}, fmt.Errorf("invalid order")
	}

	return filter, page, nil
}

// splitCommaList splits a comma-separated query value, dropping empty entries
// and surrounding whitespace.
func splitCommaList(value string) []string {
	parts := strings.Split(value, ",")
	items := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		items = append(items, part)
	}
	return items
}

// clampString truncates to at most maximum bytes without splitting a UTF-8
// sequence.
func clampString(value string, maximum int) string {
	if len(value) <= maximum {
		return value
	}
	for maximum > 0 && (value[maximum]&0xc0) == 0x80 {
		maximum--
	}
	return value[:maximum]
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
	case errors.Is(err, errIssuesDisabled), errors.Is(err, errNewIssuesPaused):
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
	httpjson.WriteError(w, status, message)
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	httpjson.WriteJSON(w, status, body)
}

func validUUID(value string) bool {
	return uuidutil.ValidHyphenated(value)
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
		return timeutil.FormatTimestamp(typed), nil
	case string:
		return parseTimestamp(typed)
	case []byte:
		return parseTimestamp(string(typed))
	default:
		return "", fmt.Errorf("unsupported timestamp %T", value)
	}
}

func parseTimestamp(value string) (string, error) {
	if parsed, ok := timeutil.ParseFirst(value, timestampLayouts); ok {
		return timeutil.FormatTimestamp(parsed), nil
	}
	return "", fmt.Errorf("invalid timestamp %q", value)
}
