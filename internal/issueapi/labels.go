package issueapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"gorm.io/gorm"
)

// errConflict reports a uniqueness violation that callers can resolve by
// choosing another name.
var errConflict = errors.New("conflict")

// labelDTO is the HTTP representation of a repository label. It is
// deliberately independent of the persistence model so schema changes do not
// leak into the API contract.
type labelDTO struct {
	ID           string `json:"id"`
	RepositoryID string `json:"repository_id"`
	Name         string `json:"name"`
	Color        string `json:"color"`
	Description  string `json:"description"`
	CreatedAt    string `json:"created_at"`
}

// labelSummaryDTO is the compact label embedded in an issue response.
type labelSummaryDTO struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Color string `json:"color"`
}

// milestoneProgress counts current issue states, separately from the milestone's state.
type milestoneProgress struct {
	Closed int `json:"closed"`
	Total  int `json:"total"`
}

// milestoneDTO is the HTTP representation of a repository milestone.
type milestoneDTO struct {
	ID           string             `json:"id"`
	RepositoryID string             `json:"repository_id"`
	Title        string             `json:"title"`
	Description  string             `json:"description"`
	DueDate      *string            `json:"due_date"`
	State        string             `json:"state"`
	CreatedAt    string             `json:"created_at"`
	ClosedAt     *string            `json:"closed_at"`
	Progress     *milestoneProgress `json:"progress,omitempty"` // Included when listing milestones.
}

// milestoneSummaryDTO is the compact milestone embedded in an issue response.
type milestoneSummaryDTO struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	State string `json:"state"`
}

type labelRow struct {
	ID           string `gorm:"column:id;primaryKey"`
	RepositoryID string `gorm:"column:repository_id"`
	Name         string `gorm:"column:name"`
	Color        string `gorm:"column:color"`
	Description  string `gorm:"column:description"`
	CreatedAt    string `gorm:"column:created_at"`
}

func (labelRow) TableName() string { return "labels" }

type milestoneRow struct {
	ID           string  `gorm:"column:id;primaryKey"`
	RepositoryID string  `gorm:"column:repository_id"`
	Title        string  `gorm:"column:title"`
	Description  string  `gorm:"column:description"`
	DueDate      *string `gorm:"column:due_date"`
	State        string  `gorm:"column:state"`
	CreatedAt    string  `gorm:"column:created_at"`
	ClosedAt     *string `gorm:"column:closed_at"`
}

func (milestoneRow) TableName() string { return "milestones" }

// labelStore is the persistence seam for labels, milestones, and the
// associations between them and issues.
type labelStore interface {
	listLabels(ctx context.Context, repositoryID, userID string) ([]labelDTO, error)
	createLabel(ctx context.Context, repositoryID, userID, name, color, description string) (labelDTO, error)
	updateLabel(ctx context.Context, repositoryID, labelID, userID, name, color, description string) (labelDTO, error)
	deleteLabel(ctx context.Context, repositoryID, labelID, userID string) error

	listMilestones(ctx context.Context, repositoryID, userID string) ([]milestoneDTO, error)
	createMilestone(ctx context.Context, repositoryID, userID, title, description, dueDate, state string) (milestoneDTO, error)
	updateMilestone(ctx context.Context, repositoryID, milestoneID, userID, title, description, dueDate, state string) (milestoneDTO, error)
	deleteMilestone(ctx context.Context, repositoryID, milestoneID, userID string) error

	listIssueLabels(ctx context.Context, repositoryID, issueID, userID string) ([]labelDTO, error)
	replaceIssueLabels(ctx context.Context, repositoryID, issueID, userID string, labelIDs []string) ([]labelDTO, error)
	setIssueMilestone(ctx context.Context, repositoryID, issueID, userID string, milestoneID *string) (*milestoneDTO, error)
}

var _ labelStore = (*sqlStore)(nil)

// Request bodies.

type createLabelRequest struct {
	Name        *string `json:"name"`
	Color       *string `json:"color"`
	Description *string `json:"description"`
}

type updateLabelRequest struct {
	Name        *string `json:"name"`
	Color       *string `json:"color"`
	Description *string `json:"description"`
}

type createMilestoneRequest struct {
	Title       *string `json:"title"`
	Description *string `json:"description"`
	DueDate     *string `json:"due_date"`
	State       *string `json:"state"`
}

type updateMilestoneRequest struct {
	Title       *string `json:"title"`
	Description *string `json:"description"`
	DueDate     *string `json:"due_date"`
	State       *string `json:"state"`
}

type replaceIssueLabelsRequest struct {
	LabelIDs *[]string `json:"label_ids"`
}

type setIssueMilestoneRequest struct {
	MilestoneID json.RawMessage `json:"milestone_id"`
}

type issueLabelsResponse struct {
	Labels []labelDTO `json:"labels"`
}

type issueMilestoneResponse struct {
	Milestone *milestoneDTO `json:"milestone"`
}

// Validation bounds. They are intentionally generous but bounded so a client
// cannot store unbounded text through these endpoints.
const (
	maxLabelNameLength       = 64
	maxLabelDescription      = 255
	maxMilestoneTitle        = 255
	maxMilestoneDescription  = 4096
	maxIssueLabelsPerRequest = 100
)

var colorPattern = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

func validLabelName(name string) bool {
	return len(name) > 0 && len(name) <= maxLabelNameLength
}

func validLabelColor(color string) bool {
	return colorPattern.MatchString(color)
}

func validMilestoneState(state string) bool {
	return state == "open" || state == "closed"
}

// normalizeDueDate accepts either a bare date (YYYY-MM-DD) or an RFC 3339
// timestamp and returns the canonical stored representation.
func normalizeDueDate(raw string) (string, bool) {
	if raw == "" {
		return "", false
	}
	if parsed, err := time.Parse("2006-01-02", raw); err == nil {
		return parsed.UTC().Format(time.RFC3339Nano), true
	}
	for _, layout := range timestampLayouts {
		if parsed, err := time.Parse(layout, raw); err == nil {
			return parsed.UTC().Format(time.RFC3339Nano), true
		}
	}
	return "", false
}

func normalizeColor(color string) string {
	return strings.ToLower(color)
}

// Handlers.

func (h *handler) listLabels(w http.ResponseWriter, r *http.Request) {
	caller := h.optionalCaller(r)
	repoID := r.PathValue("repo_id")
	if !validUUID(repoID) {
		writeError(w, http.StatusUnprocessableEntity, "invalid repository ID")
		return
	}
	items, err := h.labels.listLabels(r.Context(), repoID, caller)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (h *handler) createLabel(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.authenticate(w, r)
	if !ok {
		return
	}
	repoID := r.PathValue("repo_id")
	if !validUUID(repoID) {
		writeError(w, http.StatusUnprocessableEntity, "invalid repository ID")
		return
	}

	var request createLabelRequest
	if !decodeJSON(w, r, &request) {
		return
	}
	if request.Name == nil || request.Color == nil {
		writeError(w, http.StatusBadRequest, "missing required field")
		return
	}
	name := strings.TrimSpace(*request.Name)
	if !validLabelName(name) {
		writeError(w, http.StatusUnprocessableEntity, "label name must be between 1 and 64 characters")
		return
	}
	if !validLabelColor(*request.Color) {
		writeError(w, http.StatusUnprocessableEntity, "label color must be a #RRGGBB value")
		return
	}
	description := ""
	if request.Description != nil {
		description = *request.Description
	}
	if len(description) > maxLabelDescription {
		writeError(w, http.StatusUnprocessableEntity, "label description is too long")
		return
	}

	label, err := h.labels.createLabel(r.Context(), repoID, caller, name, *request.Color, description)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, label)
}

func (h *handler) updateLabel(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.authenticate(w, r)
	if !ok {
		return
	}
	repoID := r.PathValue("repo_id")
	labelID := r.PathValue("label_id")
	if !validUUID(repoID) || !validUUID(labelID) {
		writeError(w, http.StatusUnprocessableEntity, "invalid label or repository ID")
		return
	}

	var request updateLabelRequest
	if !decodeJSON(w, r, &request) {
		return
	}
	if request.Name == nil || request.Color == nil {
		writeError(w, http.StatusBadRequest, "missing required field")
		return
	}
	name := strings.TrimSpace(*request.Name)
	if !validLabelName(name) {
		writeError(w, http.StatusUnprocessableEntity, "label name must be between 1 and 64 characters")
		return
	}
	if !validLabelColor(*request.Color) {
		writeError(w, http.StatusUnprocessableEntity, "label color must be a #RRGGBB value")
		return
	}
	description := ""
	if request.Description != nil {
		description = *request.Description
	}
	if len(description) > maxLabelDescription {
		writeError(w, http.StatusUnprocessableEntity, "label description is too long")
		return
	}

	label, err := h.labels.updateLabel(r.Context(), repoID, labelID, caller, name, *request.Color, description)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, label)
}

func (h *handler) deleteLabel(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.authenticate(w, r)
	if !ok {
		return
	}
	repoID := r.PathValue("repo_id")
	labelID := r.PathValue("label_id")
	if !validUUID(repoID) || !validUUID(labelID) {
		writeError(w, http.StatusUnprocessableEntity, "invalid label or repository ID")
		return
	}
	if err := h.labels.deleteLabel(r.Context(), repoID, labelID, caller); err != nil {
		writeStoreError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *handler) listMilestones(w http.ResponseWriter, r *http.Request) {
	caller := h.optionalCaller(r)
	repoID := r.PathValue("repo_id")
	if !validUUID(repoID) {
		writeError(w, http.StatusUnprocessableEntity, "invalid repository ID")
		return
	}
	items, err := h.labels.listMilestones(r.Context(), repoID, caller)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (h *handler) createMilestone(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.authenticate(w, r)
	if !ok {
		return
	}
	repoID := r.PathValue("repo_id")
	if !validUUID(repoID) {
		writeError(w, http.StatusUnprocessableEntity, "invalid repository ID")
		return
	}

	var request createMilestoneRequest
	if !decodeJSON(w, r, &request) {
		return
	}
	if request.Title == nil {
		writeError(w, http.StatusBadRequest, "missing required field")
		return
	}
	title := strings.TrimSpace(*request.Title)
	if !validTitle(title) {
		writeError(w, http.StatusUnprocessableEntity, "title must be between 1 and 255 characters")
		return
	}
	description := ""
	if request.Description != nil {
		description = *request.Description
	}
	if len(description) > maxMilestoneDescription {
		writeError(w, http.StatusUnprocessableEntity, "milestone description is too long")
		return
	}
	dueDate := ""
	if request.DueDate != nil && *request.DueDate != "" {
		normalized, ok := normalizeDueDate(*request.DueDate)
		if !ok {
			writeError(w, http.StatusUnprocessableEntity, "due_date must be an RFC 3339 timestamp or YYYY-MM-DD date")
			return
		}
		dueDate = normalized
	}
	state := "open"
	if request.State != nil {
		if !validMilestoneState(*request.State) {
			writeError(w, http.StatusUnprocessableEntity, "invalid milestone state")
			return
		}
		state = *request.State
	}

	milestone, err := h.labels.createMilestone(r.Context(), repoID, caller, title, description, dueDate, state)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, milestone)
}

func (h *handler) updateMilestone(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.authenticate(w, r)
	if !ok {
		return
	}
	repoID := r.PathValue("repo_id")
	milestoneID := r.PathValue("milestone_id")
	if !validUUID(repoID) || !validUUID(milestoneID) {
		writeError(w, http.StatusUnprocessableEntity, "invalid milestone or repository ID")
		return
	}

	var request updateMilestoneRequest
	if !decodeJSON(w, r, &request) {
		return
	}
	if request.Title == nil || request.State == nil {
		writeError(w, http.StatusBadRequest, "missing required field")
		return
	}
	title := strings.TrimSpace(*request.Title)
	if !validTitle(title) {
		writeError(w, http.StatusUnprocessableEntity, "title must be between 1 and 255 characters")
		return
	}
	description := ""
	if request.Description != nil {
		description = *request.Description
	}
	if len(description) > maxMilestoneDescription {
		writeError(w, http.StatusUnprocessableEntity, "milestone description is too long")
		return
	}
	if !validMilestoneState(*request.State) {
		writeError(w, http.StatusUnprocessableEntity, "invalid milestone state")
		return
	}
	dueDate := ""
	if request.DueDate != nil && *request.DueDate != "" {
		normalized, ok := normalizeDueDate(*request.DueDate)
		if !ok {
			writeError(w, http.StatusUnprocessableEntity, "due_date must be an RFC 3339 timestamp or YYYY-MM-DD date")
			return
		}
		dueDate = normalized
	}

	milestone, err := h.labels.updateMilestone(r.Context(), repoID, milestoneID, caller, title, description, dueDate, *request.State)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, milestone)
}

func (h *handler) deleteMilestone(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.authenticate(w, r)
	if !ok {
		return
	}
	repoID := r.PathValue("repo_id")
	milestoneID := r.PathValue("milestone_id")
	if !validUUID(repoID) || !validUUID(milestoneID) {
		writeError(w, http.StatusUnprocessableEntity, "invalid milestone or repository ID")
		return
	}
	if err := h.labels.deleteMilestone(r.Context(), repoID, milestoneID, caller); err != nil {
		writeStoreError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *handler) listIssueLabels(w http.ResponseWriter, r *http.Request) {
	caller := h.optionalCaller(r)
	repoID := r.PathValue("repo_id")
	issueID := r.PathValue("issue_id")
	if !validUUID(repoID) || !validUUID(issueID) {
		writeError(w, http.StatusUnprocessableEntity, "invalid issue or repository ID")
		return
	}
	items, err := h.labels.listIssueLabels(r.Context(), repoID, issueID, caller)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, issueLabelsResponse{Labels: items})
}

func (h *handler) replaceIssueLabels(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.authenticate(w, r)
	if !ok {
		return
	}
	repoID := r.PathValue("repo_id")
	issueID := r.PathValue("issue_id")
	if !validUUID(repoID) || !validUUID(issueID) {
		writeError(w, http.StatusUnprocessableEntity, "invalid issue or repository ID")
		return
	}

	var request replaceIssueLabelsRequest
	if !decodeJSON(w, r, &request) {
		return
	}
	if request.LabelIDs == nil {
		writeError(w, http.StatusBadRequest, "missing required field")
		return
	}
	if len(*request.LabelIDs) > maxIssueLabelsPerRequest {
		writeError(w, http.StatusUnprocessableEntity, "too many labels")
		return
	}
	seen := make(map[string]struct{}, len(*request.LabelIDs))
	labelIDs := make([]string, 0, len(*request.LabelIDs))
	for _, id := range *request.LabelIDs {
		if !validUUID(id) {
			writeError(w, http.StatusUnprocessableEntity, "invalid label ID")
			return
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		labelIDs = append(labelIDs, id)
	}

	labels, err := h.labels.replaceIssueLabels(r.Context(), repoID, issueID, caller, labelIDs)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, issueLabelsResponse{Labels: labels})
}

func (h *handler) setIssueMilestone(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.authenticate(w, r)
	if !ok {
		return
	}
	repoID := r.PathValue("repo_id")
	issueID := r.PathValue("issue_id")
	if !validUUID(repoID) || !validUUID(issueID) {
		writeError(w, http.StatusUnprocessableEntity, "invalid issue or repository ID")
		return
	}

	var request setIssueMilestoneRequest
	if !decodeJSON(w, r, &request) {
		return
	}
	if len(request.MilestoneID) == 0 {
		writeError(w, http.StatusBadRequest, "missing required field")
		return
	}
	var milestoneID *string
	if string(request.MilestoneID) != "null" {
		var id string
		if err := json.Unmarshal(request.MilestoneID, &id); err != nil || !validUUID(id) {
			writeError(w, http.StatusUnprocessableEntity, "invalid milestone ID")
			return
		}
		milestoneID = &id
	}

	milestone, err := h.labels.setIssueMilestone(r.Context(), repoID, issueID, caller, milestoneID)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, issueMilestoneResponse{Milestone: milestone})
}

// Store implementation.

func (s *sqlStore) listLabels(ctx context.Context, repositoryID, userID string) ([]labelDTO, error) {
	if err := s.authorizeRepositoryPermission(ctx, repositoryID, userID, permViewRepository); err != nil {
		return nil, err
	}
	var rows []labelRow
	if err := s.orm.WithContext(ctx).
		Where("repository_id = ?", repositoryID).
		Order("name ASC").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	return labelDTOsFromRows(rows)
}

func (s *sqlStore) createLabel(ctx context.Context, repositoryID, userID, name, color, description string) (labelDTO, error) {
	if err := s.authorizeRepositoryPermission(ctx, repositoryID, userID, permWriteRepository); err != nil {
		return labelDTO{}, err
	}
	id, err := newUUID()
	if err != nil {
		return labelDTO{}, err
	}
	row := labelRow{
		ID:           id,
		RepositoryID: repositoryID,
		Name:         name,
		Color:        normalizeColor(color),
		Description:  description,
		CreatedAt:    storedTime(time.Now().UTC()),
	}
	if err := s.orm.WithContext(ctx).Create(&row).Error; err != nil {
		if isUniqueViolation(err) {
			return labelDTO{}, fmt.Errorf("%w: label name %q", errConflict, name)
		}
		return labelDTO{}, err
	}
	return labelDTOFromRow(row)
}

func (s *sqlStore) updateLabel(ctx context.Context, repositoryID, labelID, userID, name, color, description string) (labelDTO, error) {
	if err := s.authorizeRepositoryPermission(ctx, repositoryID, userID, permWriteRepository); err != nil {
		return labelDTO{}, err
	}
	res := s.orm.WithContext(ctx).
		Model(&labelRow{}).
		Where("id = ? AND repository_id = ?", labelID, repositoryID).
		Updates(map[string]any{
			"name":        name,
			"color":       normalizeColor(color),
			"description": description,
		})
	if res.Error != nil {
		if isUniqueViolation(res.Error) {
			return labelDTO{}, fmt.Errorf("%w: label name %q", errConflict, name)
		}
		return labelDTO{}, res.Error
	}
	if res.RowsAffected == 0 {
		// A no-op update can report zero rows; confirm existence before
		// treating it as not found.
		var count int64
		if err := s.orm.WithContext(ctx).Model(&labelRow{}).
			Where("id = ? AND repository_id = ?", labelID, repositoryID).
			Count(&count).Error; err != nil {
			return labelDTO{}, err
		}
		if count == 0 {
			return labelDTO{}, fmt.Errorf("%w: label %s", errNotFound, labelID)
		}
	}
	return s.queryOneLabel(ctx, repositoryID, labelID)
}

func (s *sqlStore) deleteLabel(ctx context.Context, repositoryID, labelID, userID string) error {
	if err := s.authorizeRepositoryPermission(ctx, repositoryID, userID, permAdministerRepository); err != nil {
		return err
	}
	return s.orm.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.Where("id = ? AND repository_id = ?", labelID, repositoryID).Delete(&labelRow{})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return fmt.Errorf("%w: label %s", errNotFound, labelID)
		}
		return tx.Where("label_id = ?", labelID).Delete(&issueLabelRow{}).Error
	})
}

func (s *sqlStore) listMilestones(ctx context.Context, repositoryID, userID string) ([]milestoneDTO, error) {
	if err := s.authorizeRepositoryPermission(ctx, repositoryID, userID, permViewRepository); err != nil {
		return nil, err
	}
	var rows []milestoneRow
	if err := s.orm.WithContext(ctx).
		Where("repository_id = ?", repositoryID).
		Order("created_at DESC").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	items, err := milestoneDTOsFromRows(rows)
	if err != nil || len(items) == 0 {
		return items, err
	}
	// One aggregate for the whole repository, not two queries per milestone.
	// Scope both ends of the relation to avoid disclosing cross-repo rows.
	type issueProgressRow struct {
		MilestoneID string `gorm:"column:milestone_id"`
		Closed      int    `gorm:"column:closed_issues"`
		Total       int    `gorm:"column:total_issues"`
	}
	var progressRows []issueProgressRow
	if err := s.orm.WithContext(ctx).Table("issue_milestones AS linked").
		Select("linked.milestone_id, COUNT(*) AS total_issues, SUM(CASE WHEN i.state = ? THEN 1 ELSE 0 END) AS closed_issues", "closed").
		Joins("JOIN issues AS i ON i.id = linked.issue_id").
		Joins("JOIN milestones AS m ON m.id = linked.milestone_id AND m.repository_id = i.repository_id").
		Where("m.repository_id = ?", repositoryID).
		Group("linked.milestone_id").
		Scan(&progressRows).Error; err != nil {
		return nil, err
	}
	progressByID := make(map[string]milestoneProgress, len(progressRows))
	for _, row := range progressRows {
		progressByID[row.MilestoneID] = milestoneProgress{Closed: row.Closed, Total: row.Total}
	}
	for index := range items {
		progress := progressByID[items[index].ID]
		items[index].Progress = &progress
	}
	return items, nil
}

func (s *sqlStore) createMilestone(ctx context.Context, repositoryID, userID, title, description, dueDate, state string) (milestoneDTO, error) {
	if err := s.authorizeRepositoryPermission(ctx, repositoryID, userID, permWriteRepository); err != nil {
		return milestoneDTO{}, err
	}
	id, err := newUUID()
	if err != nil {
		return milestoneDTO{}, err
	}
	now := storedTime(time.Now().UTC())
	row := milestoneRow{
		ID:           id,
		RepositoryID: repositoryID,
		Title:        title,
		Description:  description,
		State:        state,
		CreatedAt:    now,
	}
	if dueDate != "" {
		row.DueDate = &dueDate
	}
	if state == "closed" {
		row.ClosedAt = &now
	}
	if err := s.orm.WithContext(ctx).Create(&row).Error; err != nil {
		return milestoneDTO{}, err
	}
	return milestoneDTOFromRow(row)
}

func (s *sqlStore) updateMilestone(ctx context.Context, repositoryID, milestoneID, userID, title, description, dueDate, state string) (milestoneDTO, error) {
	if err := s.authorizeRepositoryPermission(ctx, repositoryID, userID, permWriteRepository); err != nil {
		return milestoneDTO{}, err
	}
	var existing milestoneRow
	err := s.orm.WithContext(ctx).
		Where("id = ? AND repository_id = ?", milestoneID, repositoryID).
		Take(&existing).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return milestoneDTO{}, fmt.Errorf("%w: milestone %s", errNotFound, milestoneID)
	}
	if err != nil {
		return milestoneDTO{}, err
	}

	updates := map[string]any{
		"title":       title,
		"description": description,
		"state":       state,
	}
	if dueDate == "" {
		updates["due_date"] = nil
	} else {
		updates["due_date"] = dueDate
	}
	switch {
	case state == "closed" && existing.State != "closed":
		updates["closed_at"] = storedTime(time.Now().UTC())
	case state == "open":
		updates["closed_at"] = nil
	}
	if err := s.orm.WithContext(ctx).
		Model(&milestoneRow{}).
		Where("id = ? AND repository_id = ?", milestoneID, repositoryID).
		Updates(updates).Error; err != nil {
		return milestoneDTO{}, err
	}
	return s.queryOneMilestone(ctx, repositoryID, milestoneID)
}

func (s *sqlStore) deleteMilestone(ctx context.Context, repositoryID, milestoneID, userID string) error {
	if err := s.authorizeRepositoryPermission(ctx, repositoryID, userID, permAdministerRepository); err != nil {
		return err
	}
	return s.orm.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.Where("id = ? AND repository_id = ?", milestoneID, repositoryID).Delete(&milestoneRow{})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return fmt.Errorf("%w: milestone %s", errNotFound, milestoneID)
		}
		return tx.Where("milestone_id = ?", milestoneID).Delete(&issueMilestoneRow{}).Error
	})
}

type issueLabelRow struct {
	IssueID string `gorm:"column:issue_id;primaryKey"`
	LabelID string `gorm:"column:label_id;primaryKey"`
}

func (issueLabelRow) TableName() string { return "issue_labels" }

type issueMilestoneRow struct {
	IssueID     string `gorm:"column:issue_id;primaryKey"`
	MilestoneID string `gorm:"column:milestone_id"`
}

func (issueMilestoneRow) TableName() string { return "issue_milestones" }

// issueInRepository confirms the issue exists in the repository from the URL.
// A mismatch is reported as not found so cross-repository IDs stay concealed.
func (s *sqlStore) issueInRepository(ctx context.Context, repositoryID, issueID string) error {
	var count int64
	if err := s.orm.WithContext(ctx).
		Model(&issueRow{}).
		Where("id = ? AND repository_id = ?", issueID, repositoryID).
		Count(&count).Error; err != nil {
		return err
	}
	if count == 0 {
		return fmt.Errorf("%w: issue %s", errNotFound, issueID)
	}
	return nil
}

func (s *sqlStore) listIssueLabels(ctx context.Context, repositoryID, issueID, userID string) ([]labelDTO, error) {
	if err := s.authorizeRepositoryPermission(ctx, repositoryID, userID, permViewRepository); err != nil {
		return nil, err
	}
	if err := s.issueInRepository(ctx, repositoryID, issueID); err != nil {
		return nil, err
	}
	var rows []labelRow
	if err := s.orm.WithContext(ctx).
		Model(&labelRow{}).
		Joins("JOIN issue_labels ON issue_labels.label_id = labels.id").
		Where("issue_labels.issue_id = ? AND labels.repository_id = ?", issueID, repositoryID).
		Order("labels.name ASC").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	return labelDTOsFromRows(rows)
}

func (s *sqlStore) replaceIssueLabels(ctx context.Context, repositoryID, issueID, userID string, labelIDs []string) ([]labelDTO, error) {
	if err := s.authorizeRepositoryPermission(ctx, repositoryID, userID, permWriteRepository); err != nil {
		return nil, err
	}
	if err := s.issueInRepository(ctx, repositoryID, issueID); err != nil {
		return nil, err
	}
	if len(labelIDs) > 0 {
		var count int64
		if err := s.orm.WithContext(ctx).
			Model(&labelRow{}).
			Where("repository_id = ? AND id IN ?", repositoryID, labelIDs).
			Count(&count).Error; err != nil {
			return nil, err
		}
		if int(count) != len(labelIDs) {
			return nil, fmt.Errorf("%w: one or more labels do not belong to repository %s", errNotFound, repositoryID)
		}
	}
	err := s.orm.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("issue_id = ?", issueID).Delete(&issueLabelRow{}).Error; err != nil {
			return err
		}
		for _, labelID := range labelIDs {
			row := issueLabelRow{IssueID: issueID, LabelID: labelID}
			if err := tx.Create(&row).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.listIssueLabels(ctx, repositoryID, issueID, userID)
}

func (s *sqlStore) setIssueMilestone(ctx context.Context, repositoryID, issueID, userID string, milestoneID *string) (*milestoneDTO, error) {
	if err := s.authorizeRepositoryPermission(ctx, repositoryID, userID, permWriteRepository); err != nil {
		return nil, err
	}
	if err := s.issueInRepository(ctx, repositoryID, issueID); err != nil {
		return nil, err
	}
	if milestoneID != nil {
		var count int64
		if err := s.orm.WithContext(ctx).
			Model(&milestoneRow{}).
			Where("repository_id = ? AND id = ?", repositoryID, *milestoneID).
			Count(&count).Error; err != nil {
			return nil, err
		}
		if count == 0 {
			return nil, fmt.Errorf("%w: milestone %s", errNotFound, *milestoneID)
		}
	}
	err := s.orm.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("issue_id = ?", issueID).Delete(&issueMilestoneRow{}).Error; err != nil {
			return err
		}
		if milestoneID == nil {
			return nil
		}
		row := issueMilestoneRow{IssueID: issueID, MilestoneID: *milestoneID}
		return tx.Create(&row).Error
	})
	if err != nil {
		return nil, err
	}
	if milestoneID == nil {
		return nil, nil
	}
	milestone, err := s.queryOneMilestone(ctx, repositoryID, *milestoneID)
	if err != nil {
		return nil, err
	}
	return &milestone, nil
}

func (s *sqlStore) queryOneLabel(ctx context.Context, repositoryID, labelID string) (labelDTO, error) {
	var rows []labelRow
	if err := s.orm.WithContext(ctx).
		Where("id = ? AND repository_id = ?", labelID, repositoryID).
		Find(&rows).Error; err != nil {
		return labelDTO{}, err
	}
	if len(rows) == 0 {
		return labelDTO{}, fmt.Errorf("%w: label %s", errNotFound, labelID)
	}
	return labelDTOFromRow(rows[0])
}

func (s *sqlStore) queryOneMilestone(ctx context.Context, repositoryID, milestoneID string) (milestoneDTO, error) {
	var rows []milestoneRow
	if err := s.orm.WithContext(ctx).
		Where("id = ? AND repository_id = ?", milestoneID, repositoryID).
		Find(&rows).Error; err != nil {
		return milestoneDTO{}, err
	}
	if len(rows) == 0 {
		return milestoneDTO{}, fmt.Errorf("%w: milestone %s", errNotFound, milestoneID)
	}
	return milestoneDTOFromRow(rows[0])
}

// isUniqueViolation recognizes the portable uniqueness errors raised by
// SQLite, PostgreSQL, and MySQL/MariaDB without depending on driver types.
func isUniqueViolation(err error) bool {
	if err == nil {
		return false
	}
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "unique constraint") ||
		strings.Contains(message, "duplicate key") ||
		strings.Contains(message, "duplicate entry") ||
		strings.Contains(message, "duplicated key") ||
		strings.Contains(message, "unique failed") ||
		strings.Contains(message, "constraint failed")
}

func labelDTOsFromRows(rows []labelRow) ([]labelDTO, error) {
	items := make([]labelDTO, 0, len(rows))
	for _, row := range rows {
		item, err := labelDTOFromRow(row)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, nil
}

func labelDTOFromRow(row labelRow) (labelDTO, error) {
	created, err := formatTimestamp(row.CreatedAt)
	if err != nil {
		return labelDTO{}, fmt.Errorf("label %s created_at: %w", row.ID, err)
	}
	return labelDTO{
		ID:           row.ID,
		RepositoryID: row.RepositoryID,
		Name:         row.Name,
		Color:        row.Color,
		Description:  row.Description,
		CreatedAt:    created,
	}, nil
}

func milestoneDTOsFromRows(rows []milestoneRow) ([]milestoneDTO, error) {
	items := make([]milestoneDTO, 0, len(rows))
	for _, row := range rows {
		item, err := milestoneDTOFromRow(row)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, nil
}

func milestoneDTOFromRow(row milestoneRow) (milestoneDTO, error) {
	created, err := formatTimestamp(row.CreatedAt)
	if err != nil {
		return milestoneDTO{}, fmt.Errorf("milestone %s created_at: %w", row.ID, err)
	}
	item := milestoneDTO{
		ID:           row.ID,
		RepositoryID: row.RepositoryID,
		Title:        row.Title,
		Description:  row.Description,
		State:        row.State,
		CreatedAt:    created,
	}
	if row.DueDate != nil {
		due, err := formatTimestamp(*row.DueDate)
		if err != nil {
			return milestoneDTO{}, fmt.Errorf("milestone %s due_date: %w", row.ID, err)
		}
		item.DueDate = &due
	}
	if row.ClosedAt != nil {
		closed, err := formatTimestamp(*row.ClosedAt)
		if err != nil {
			return milestoneDTO{}, fmt.Errorf("milestone %s closed_at: %w", row.ID, err)
		}
		item.ClosedAt = &closed
	}
	return item, nil
}
