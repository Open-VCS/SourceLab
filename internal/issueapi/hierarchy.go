package issueapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	sourcestore "github.com/Open-VCS/SourceLab/internal/store"
	"gorm.io/gorm"
)

const maxSubIssues = 100

type relatedIssue struct {
	ID     string `json:"id"`
	Number *int64 `json:"number,omitempty" gorm:"column:work_number"`
	Title  string `json:"title"`
	State  string `json:"state"`
}

type issueHierarchy struct {
	Parent   *relatedIssue  `json:"parent"`
	Children []relatedIssue `json:"children"`
	CanEdit  bool           `json:"can_edit"`
	Limit    int            `json:"limit"`
}

func (s *sqlStore) issueRelationshipGrant(ctx context.Context, repositoryID, issueID, actor string) (repositoryGrant, error) {
	grant, err := s.resolveRepositoryGrant(ctx, repositoryID, actor)
	if err != nil {
		return grant, err
	}
	if !grant.allows(permViewRepository) {
		return grant, fmt.Errorf("%w: issue not found", errNotFound)
	}
	if !grant.issuesEnabled {
		return grant, errIssuesDisabled
	}
	return grant, s.issueInRepository(ctx, repositoryID, issueID)
}

func (s *sqlStore) readIssueHierarchy(ctx context.Context, repositoryID, issueID, actor string) (issueHierarchy, error) {
	grant, err := s.issueRelationshipGrant(ctx, repositoryID, issueID, actor)
	if err != nil {
		return issueHierarchy{}, err
	}
	view := issueHierarchy{
		Children: make([]relatedIssue, 0),
		CanEdit:  canEditIssueRelationships(grant, actor),
		Limit:    maxSubIssues,
	}
	type relationRow struct {
		Issue    relatedIssue `gorm:"embedded"`
		IsParent bool
	}
	var rows []relationRow
	if err := s.orm.WithContext(ctx).Table("issue_parents edge").
		Select("i.id, i.work_number, i.title, i.state, edge.child_id = ? AS is_parent", issueID).
		Joins("JOIN issues i ON i.repository_id=edge.repository_id AND ((edge.parent_id=? AND i.id=edge.child_id) OR (edge.child_id=? AND i.id=edge.parent_id))", issueID, issueID).
		Joins("JOIN repositories r ON r.id=edge.repository_id").
		Where("edge.repository_id=? AND (edge.parent_id=? OR edge.child_id=?)", repositoryID, issueID, issueID).
		Where("r.provisioning_state='active' AND r.issues_enabled=TRUE AND (r.visibility='public' OR "+boardGrant(permViewRepository)+")", actor).
		Order("i.work_number ASC, i.id ASC").
		Limit(maxSubIssues + 1).
		Scan(&rows).Error; err != nil {
		return issueHierarchy{}, err
	}
	for _, row := range rows {
		if row.IsParent {
			view.Parent = &row.Issue
		} else {
			view.Children = append(view.Children, row.Issue)
		}
	}
	return view, nil
}

// lockIssueRelationships takes the repository write fence before reading a
// graph. On SQLite the first statement must be a write to avoid upgrading an
// old read snapshot; on server databases the row serializes this repo only.
// Issue deletion takes the same fence before cleaning up either endpoint.
func lockIssueRelationships(tx *gorm.DB, repositoryID string) error {
	return tx.Exec("UPDATE repositories SET id=id WHERE id=?", repositoryID).Error
}

func canEditIssueRelationships(grant repositoryGrant, actor string) bool {
	return !grant.archived && actor != "" && grant.allows(permWriteRepository)
}

func (s *sqlStore) changeIssueRelationship(ctx context.Context, repositoryID, issueID, relatedID, actor, kind string, change func(*gorm.DB) error) error {
	return s.orm.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockIssueRelationships(tx, repositoryID); err != nil {
			return err
		}
		txStore := *s
		txStore.orm = tx
		grant, err := txStore.issueRelationshipGrant(ctx, repositoryID, issueID, actor)
		if err != nil {
			return err
		}
		if !canEditIssueRelationships(grant, actor) {
			return fmt.Errorf("%w: repository write access is required to change %s", errForbidden, kind)
		}
		var active bool
		if err := tx.Raw("SELECT EXISTS(SELECT 1 FROM users WHERE id=? AND suspended=FALSE)", actor).Row().Scan(&active); err != nil {
			return err
		}
		if !active {
			return errForbidden
		}
		if err := txStore.issueInRepository(ctx, repositoryID, relatedID); err != nil {
			return err
		}
		return change(tx)
	})
}

func (s *sqlStore) changeSubIssue(ctx context.Context, repositoryID, parentID, childID, actor string, attach bool) error {
	return s.changeIssueRelationship(ctx, repositoryID, parentID, childID, actor, "sub-issues", func(tx *gorm.DB) error {
		if !attach {
			return tx.Where("repository_id=? AND parent_id=? AND child_id=?", repositoryID, parentID, childID).
				Delete(&sourcestore.IssueParent{}).Error
		}
		return attachIssueParent(tx, repositoryID, parentID, childID)
	})
}

func attachIssueParent(tx *gorm.DB, repositoryID, parentID, childID string) error {
	if parentID == childID {
		return fmt.Errorf("%w: an issue cannot be its own sub-issue", errConflict)
	}
	var existing sourcestore.IssueParent
	err := tx.Where("repository_id=? AND child_id=?", repositoryID, childID).Take(&existing).Error
	if err == nil {
		if existing.ParentID == parentID {
			return nil
		}
		return fmt.Errorf("%w: that issue already has a parent; detach it first", errConflict)
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	var children int64
	if err := tx.Model(&sourcestore.IssueParent{}).Where("repository_id=? AND parent_id=?", repositoryID, parentID).Count(&children).Error; err != nil {
		return err
	}
	if children >= maxSubIssues {
		return fmt.Errorf("%w: each issue can have up to %d sub-issues", errConflict, maxSubIssues)
	}
	// Only walk the candidate parent's ancestors. The repository fence is held
	// from before the first read, so reciprocal concurrent writes cannot both pass.
	var cycle bool
	if err := tx.Raw(`WITH RECURSIVE ancestors(parent_id) AS (
		SELECT parent_id FROM issue_parents WHERE repository_id=? AND child_id=?
		UNION
		SELECT p.parent_id FROM issue_parents p JOIN ancestors a ON a.parent_id=p.child_id WHERE p.repository_id=?
	) SELECT EXISTS (SELECT 1 FROM ancestors WHERE parent_id=?)`, repositoryID, parentID, repositoryID, childID).Row().Scan(&cycle); err != nil {
		return err
	}
	if cycle {
		return fmt.Errorf("%w: this relationship would create a cycle", errConflict)
	}
	return tx.Create(&sourcestore.IssueParent{RepositoryID: repositoryID, ParentID: parentID, ChildID: childID}).Error
}

func registerIssueHierarchy(mux *http.ServeMux, s *sqlStore, userID func(*http.Request) (string, error), config *instanceconfig.Manager) {
	h := &handler{userID: userID}
	const path = "/api/v1/repos/{repo_id}/issues/{issue_id}/sub-issues"
	mux.HandleFunc("GET "+path, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		repo, issue := r.PathValue("repo_id"), r.PathValue("issue_id")
		if !validUUID(repo) || !validUUID(issue) {
			writeError(w, http.StatusUnprocessableEntity, "invalid repository or issue ID")
			return
		}
		view, err := s.readIssueHierarchy(r.Context(), strings.ToLower(repo), strings.ToLower(issue), h.optionalCaller(r))
		if err != nil {
			writeStoreError(w, err)
			return
		}
		view.CanEdit = view.CanEdit && !config.ReadOnlyMode()
		writeJSON(w, http.StatusOK, view)
	})
	set := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		actor, ok := h.authenticate(w, r)
		if !ok {
			return
		}
		if config.ReadOnlyMode() {
			writeError(w, http.StatusForbidden, "This SourceLab instance is read-only.")
			return
		}
		repo, parent, child := r.PathValue("repo_id"), r.PathValue("issue_id"), r.PathValue("child_id")
		if !validUUID(repo) || !validUUID(parent) || !validUUID(child) {
			writeError(w, http.StatusUnprocessableEntity, "invalid repository or issue ID")
			return
		}
		if err := s.changeSubIssue(r.Context(), strings.ToLower(repo), strings.ToLower(parent), strings.ToLower(child), actor, r.Method == http.MethodPut); err != nil {
			writeStoreError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
	mux.HandleFunc("PUT "+path+"/{child_id}", set)
	mux.HandleFunc("DELETE "+path+"/{child_id}", set)
}
