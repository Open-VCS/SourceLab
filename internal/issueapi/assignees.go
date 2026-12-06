package issueapi

import (
	"context"
	"fmt"
	"net/http"

	"gorm.io/gorm"
)

// assigneeSummaryDTO is the compact user embedded in an issue response and
// returned by the assignee endpoints.
type assigneeSummaryDTO struct {
	ID       string `json:"id"`
	Username string `json:"username"`
}

type issueAssigneeRow struct {
	IssueID string `gorm:"column:issue_id;primaryKey"`
	UserID  string `gorm:"column:user_id;primaryKey"`
}

func (issueAssigneeRow) TableName() string { return "issue_assignees" }

// assigneeStore is the persistence seam for issue assignees.
type assigneeStore interface {
	listIssueAssignees(ctx context.Context, repositoryID, issueID, userID string) ([]assigneeSummaryDTO, error)
	replaceIssueAssignees(ctx context.Context, repositoryID, issueID, userID string, assigneeIDs []string) ([]assigneeSummaryDTO, error)
}

var _ assigneeStore = (*sqlStore)(nil)

type replaceIssueAssigneesRequest struct {
	AssigneeIDs *[]string `json:"assignee_ids"`
}

type issueAssigneesResponse struct {
	Assignees []assigneeSummaryDTO `json:"assignees"`
}

// maxIssueAssigneesPerRequest bounds the replacement body so one request
// cannot create an unbounded number of association rows.
const maxIssueAssigneesPerRequest = 100

func (h *handler) listIssueAssignees(w http.ResponseWriter, r *http.Request) {
	repoID := r.PathValue("repo_id")
	issueID := r.PathValue("issue_id")
	if !validUUID(repoID) || !validUUID(issueID) {
		writeError(w, http.StatusUnprocessableEntity, "invalid issue or repository ID")
		return
	}
	caller := h.optionalCaller(r)
	items, err := h.assignees.listIssueAssignees(r.Context(), repoID, issueID, caller)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, issueAssigneesResponse{Assignees: items})
}

func (h *handler) replaceIssueAssignees(w http.ResponseWriter, r *http.Request) {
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

	var request replaceIssueAssigneesRequest
	if !decodeJSON(w, r, &request) {
		return
	}
	if request.AssigneeIDs == nil {
		writeError(w, http.StatusBadRequest, "missing required field")
		return
	}
	if len(*request.AssigneeIDs) > maxIssueAssigneesPerRequest {
		writeError(w, http.StatusUnprocessableEntity, "too many assignees")
		return
	}
	assigneeIDs, err := normalizeIDs(*request.AssigneeIDs)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, "invalid assignee ID")
		return
	}

	assignees, err := h.assignees.replaceIssueAssignees(r.Context(), repoID, issueID, caller, assigneeIDs)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, issueAssigneesResponse{Assignees: assignees})
}

// normalizeIDs validates UUID identifiers and removes duplicates while keeping
// the caller's order.
func normalizeIDs(values []string) ([]string, error) {
	seen := make(map[string]struct{}, len(values))
	normalized := make([]string, 0, len(values))
	for _, value := range values {
		if !validUUID(value) {
			return nil, fmt.Errorf("invalid ID %q", value)
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		normalized = append(normalized, value)
	}
	return normalized, nil
}

// validateIssueRelations checks the optional create relations before any row
// is written. Missing entities are reported as not found, never as a 500.
func (s *sqlStore) validateIssueRelations(ctx context.Context, repositoryID string, options issueCreateOptions) error {
	if len(options.LabelIDs) > 0 {
		var count int64
		if err := s.orm.WithContext(ctx).
			Model(&labelRow{}).
			Where("repository_id = ? AND id IN ?", repositoryID, options.LabelIDs).
			Count(&count).Error; err != nil {
			return err
		}
		if int(count) != len(options.LabelIDs) {
			return fmt.Errorf("%w: one or more labels do not belong to repository %s", errNotFound, repositoryID)
		}
	}
	if options.MilestoneID != nil {
		var count int64
		if err := s.orm.WithContext(ctx).
			Model(&milestoneRow{}).
			Where("repository_id = ? AND id = ?", repositoryID, *options.MilestoneID).
			Count(&count).Error; err != nil {
			return err
		}
		if count == 0 {
			return fmt.Errorf("%w: milestone %s", errNotFound, *options.MilestoneID)
		}
	}
	if len(options.AssigneeIDs) > 0 {
		if err := s.ensureUsersExist(ctx, options.AssigneeIDs); err != nil {
			return err
		}
	}
	return nil
}

// ensureUsersExist rejects assignee IDs that do not belong to a user account.
func (s *sqlStore) ensureUsersExist(ctx context.Context, userIDs []string) error {
	var count int64
	if err := s.orm.WithContext(ctx).
		Table("users").
		Where("id IN ?", userIDs).
		Count(&count).Error; err != nil {
		return err
	}
	if int(count) != len(userIDs) {
		return fmt.Errorf("%w: one or more assignees do not exist", errNotFound)
	}
	return nil
}

func (s *sqlStore) listIssueAssignees(ctx context.Context, repositoryID, issueID, userID string) ([]assigneeSummaryDTO, error) {
	if err := s.authorizeRepositoryPermission(ctx, repositoryID, userID, permViewRepository); err != nil {
		return nil, err
	}
	if err := s.issueInRepository(ctx, repositoryID, issueID); err != nil {
		return nil, err
	}
	return s.queryIssueAssignees(ctx, issueID)
}

func (s *sqlStore) replaceIssueAssignees(ctx context.Context, repositoryID, issueID, userID string, assigneeIDs []string) ([]assigneeSummaryDTO, error) {
	if err := s.authorizeRepositoryPermission(ctx, repositoryID, userID, permWriteRepository); err != nil {
		return nil, err
	}
	if err := s.issueInRepository(ctx, repositoryID, issueID); err != nil {
		return nil, err
	}
	if len(assigneeIDs) > 0 {
		if err := s.ensureUsersExist(ctx, assigneeIDs); err != nil {
			return nil, err
		}
	}
	err := s.orm.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("issue_id = ?", issueID).Delete(&issueAssigneeRow{}).Error; err != nil {
			return err
		}
		for _, assigneeID := range assigneeIDs {
			if err := tx.Create(&issueAssigneeRow{IssueID: issueID, UserID: assigneeID}).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.queryIssueAssignees(ctx, issueID)
}

func (s *sqlStore) queryIssueAssignees(ctx context.Context, issueID string) ([]assigneeSummaryDTO, error) {
	var rows []struct {
		ID       string `gorm:"column:id"`
		Username string `gorm:"column:username"`
	}
	if err := s.orm.WithContext(ctx).
		Table("issue_assignees").
		Select("users.id AS id, users.username AS username").
		Joins("JOIN users ON users.id = issue_assignees.user_id").
		Where("issue_assignees.issue_id = ?", issueID).
		Order("users.username ASC").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	items := make([]assigneeSummaryDTO, 0, len(rows))
	for _, row := range rows {
		items = append(items, assigneeSummaryDTO{ID: row.ID, Username: row.Username})
	}
	return items, nil
}
