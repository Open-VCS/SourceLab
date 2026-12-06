package issueapi

import (
	"context"
	"strings"
)

// issueOrderClause translates the validated sort/order filter into a portable
// ORDER BY clause. The created_at tie-breaker keeps title ordering stable.
func issueOrderClause(filter issueFilter) string {
	direction := "DESC"
	if filter.Order == "asc" {
		direction = "ASC"
	}
	if filter.Sort == "title" {
		return "issues.title " + direction + ", issues.created_at DESC"
	}
	return "issues.created_at " + direction
}

// escapeLikePattern neutralizes the LIKE metacharacters so a search term is a
// literal substring. '!' is used as the escape character because it needs no
// backend-specific quoting.
func escapeLikePattern(value string) string {
	return strings.NewReplacer("!", "!!", "%", "!%", "_", "!_").Replace(value)
}

// hydrateIssues adds the additive relation fields to a page of issues using a
// constant number of batched queries instead of one query per issue.
func (s *sqlStore) hydrateIssues(ctx context.Context, items []issueDTO) ([]issueDTO, error) {
	if len(items) == 0 {
		return items, nil
	}

	ids := make([]string, 0, len(items))
	authorIDs := make([]string, 0, len(items))
	seenAuthors := make(map[string]struct{}, len(items))
	for i := range items {
		ids = append(ids, items[i].ID)
		items[i].Labels = []labelSummaryDTO{}
		items[i].Assignees = []assigneeSummaryDTO{}
		if items[i].AuthorID == "" {
			continue
		}
		if _, ok := seenAuthors[items[i].AuthorID]; ok {
			continue
		}
		seenAuthors[items[i].AuthorID] = struct{}{}
		authorIDs = append(authorIDs, items[i].AuthorID)
	}

	usernames, err := s.usernamesByID(ctx, authorIDs)
	if err != nil {
		return nil, err
	}
	labels, err := s.labelsByIssue(ctx, ids)
	if err != nil {
		return nil, err
	}
	milestones, err := s.milestonesByIssue(ctx, ids)
	if err != nil {
		return nil, err
	}
	assignees, err := s.assigneesByIssue(ctx, ids)
	if err != nil {
		return nil, err
	}
	commentCounts, err := s.commentCountsByIssue(ctx, ids)
	if err != nil {
		return nil, err
	}

	for i := range items {
		items[i].AuthorUsername = usernames[items[i].AuthorID]
		if labelsForIssue, ok := labels[items[i].ID]; ok {
			items[i].Labels = labelsForIssue
		}
		items[i].Milestone = milestones[items[i].ID]
		if assigneesForIssue, ok := assignees[items[i].ID]; ok {
			items[i].Assignees = assigneesForIssue
		}
		items[i].CommentsCount = commentCounts[items[i].ID]
	}
	return items, nil
}

func (s *sqlStore) usernamesByID(ctx context.Context, userIDs []string) (map[string]string, error) {
	usernames := make(map[string]string, len(userIDs))
	if len(userIDs) == 0 {
		return usernames, nil
	}
	var rows []struct {
		ID       string `gorm:"column:id"`
		Username string `gorm:"column:username"`
	}
	if err := s.orm.WithContext(ctx).
		Table("users").
		Select("id, username").
		Where("id IN ?", userIDs).
		Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		usernames[row.ID] = row.Username
	}
	return usernames, nil
}

func (s *sqlStore) labelsByIssue(ctx context.Context, issueIDs []string) (map[string][]labelSummaryDTO, error) {
	grouped := make(map[string][]labelSummaryDTO, len(issueIDs))
	var rows []struct {
		IssueID string `gorm:"column:issue_id"`
		ID      string `gorm:"column:id"`
		Name    string `gorm:"column:name"`
		Color   string `gorm:"column:color"`
	}
	if err := s.orm.WithContext(ctx).
		Table("labels").
		Select("issue_labels.issue_id AS issue_id, labels.id AS id, labels.name AS name, labels.color AS color").
		Joins("JOIN issue_labels ON issue_labels.label_id = labels.id").
		Where("issue_labels.issue_id IN ?", issueIDs).
		Order("labels.name ASC").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		grouped[row.IssueID] = append(grouped[row.IssueID], labelSummaryDTO{
			ID:    row.ID,
			Name:  row.Name,
			Color: row.Color,
		})
	}
	return grouped, nil
}

func (s *sqlStore) milestonesByIssue(ctx context.Context, issueIDs []string) (map[string]*milestoneSummaryDTO, error) {
	grouped := make(map[string]*milestoneSummaryDTO, len(issueIDs))
	var rows []struct {
		IssueID string `gorm:"column:issue_id"`
		ID      string `gorm:"column:id"`
		Title   string `gorm:"column:title"`
		State   string `gorm:"column:state"`
	}
	if err := s.orm.WithContext(ctx).
		Table("milestones").
		Select("issue_milestones.issue_id AS issue_id, milestones.id AS id, milestones.title AS title, milestones.state AS state").
		Joins("JOIN issue_milestones ON issue_milestones.milestone_id = milestones.id").
		Where("issue_milestones.issue_id IN ?", issueIDs).
		Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		grouped[row.IssueID] = &milestoneSummaryDTO{
			ID:    row.ID,
			Title: row.Title,
			State: row.State,
		}
	}
	return grouped, nil
}

func (s *sqlStore) assigneesByIssue(ctx context.Context, issueIDs []string) (map[string][]assigneeSummaryDTO, error) {
	grouped := make(map[string][]assigneeSummaryDTO, len(issueIDs))
	var rows []struct {
		IssueID  string `gorm:"column:issue_id"`
		ID       string `gorm:"column:id"`
		Username string `gorm:"column:username"`
	}
	if err := s.orm.WithContext(ctx).
		Table("issue_assignees").
		Select("issue_assignees.issue_id AS issue_id, users.id AS id, users.username AS username").
		Joins("JOIN users ON users.id = issue_assignees.user_id").
		Where("issue_assignees.issue_id IN ?", issueIDs).
		Order("users.username ASC").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		grouped[row.IssueID] = append(grouped[row.IssueID], assigneeSummaryDTO{
			ID:       row.ID,
			Username: row.Username,
		})
	}
	return grouped, nil
}

func (s *sqlStore) commentCountsByIssue(ctx context.Context, issueIDs []string) (map[string]int, error) {
	counts := make(map[string]int, len(issueIDs))
	var rows []struct {
		IssueID string `gorm:"column:issue_id"`
		Total   int64  `gorm:"column:total"`
	}
	if err := s.orm.WithContext(ctx).
		Model(&commentRow{}).
		Select("issue_id, COUNT(*) AS total").
		Where("issue_id IN ?", issueIDs).
		Group("issue_id").
		Scan(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		counts[row.IssueID] = int(row.Total)
	}
	return counts, nil
}
