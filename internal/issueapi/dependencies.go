package issueapi

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	sourcestore "github.com/Open-VCS/SourceLab/internal/store"
	"gorm.io/gorm"
)

const maxIssueDependencies = 100 // incoming and outgoing, independently

type issueDependencies struct {
	BlockedBy []relatedIssue `json:"blocked_by"`
	Blocks    []relatedIssue `json:"blocks"`
	CanEdit   bool           `json:"can_edit"`
	Limit     int            `json:"limit"`
}

func (s *sqlStore) readIssueDependencies(ctx context.Context, repositoryID, issueID, actor string) (issueDependencies, error) {
	grant, err := s.issueRelationshipGrant(ctx, repositoryID, issueID, actor)
	if err != nil {
		return issueDependencies{}, err
	}
	view := issueDependencies{
		BlockedBy: make([]relatedIssue, 0),
		Blocks:    make([]relatedIssue, 0),
		CanEdit:   canEditIssueRelationships(grant, actor),
		Limit:     maxIssueDependencies,
	}
	type relationRow struct {
		Issue    relatedIssue `gorm:"embedded"`
		Incoming bool
	}
	var rows []relationRow
	if err := s.orm.WithContext(ctx).Table("issue_dependencies edge").
		Select("i.id, i.work_number, i.title, i.state, edge.blocked_id=? AS incoming", issueID).
		Joins("JOIN issues i ON i.repository_id=edge.repository_id AND ((edge.blocker_id=? AND i.id=edge.blocked_id) OR (edge.blocked_id=? AND i.id=edge.blocker_id))", issueID, issueID).
		Joins("JOIN repositories r ON r.id=edge.repository_id").
		Where("edge.repository_id=? AND (edge.blocker_id=? OR edge.blocked_id=?)", repositoryID, issueID, issueID).
		Where("r.provisioning_state='active' AND r.issues_enabled=TRUE AND (r.visibility='public' OR "+boardGrant(permViewRepository)+")", actor).
		Order("i.work_number ASC, i.id ASC").
		Limit(2 * maxIssueDependencies).
		Scan(&rows).Error; err != nil {
		return issueDependencies{}, err
	}
	for _, row := range rows {
		if row.Incoming {
			view.BlockedBy = append(view.BlockedBy, row.Issue)
		} else {
			view.Blocks = append(view.Blocks, row.Issue)
		}
	}
	return view, nil
}

func (s *sqlStore) changeIssueDependency(ctx context.Context, repositoryID, issueID, relatedID, direction, actor string, attach bool) error {
	return s.changeIssueRelationship(ctx, repositoryID, issueID, relatedID, actor, "blocking dependencies", func(tx *gorm.DB) error {
		edge := sourcestore.IssueDependency{RepositoryID: repositoryID, BlockerID: issueID, BlockedID: relatedID}
		if direction == "blocked_by" {
			edge.BlockerID, edge.BlockedID = edge.BlockedID, edge.BlockerID
		}
		if !attach {
			return tx.Where(&edge).Delete(&sourcestore.IssueDependency{}).Error
		}
		return addIssueDependency(tx, edge)
	})
}

func addIssueDependency(tx *gorm.DB, edge sourcestore.IssueDependency) error {
	if edge.BlockerID == edge.BlockedID {
		return fmt.Errorf("%w: an issue cannot block itself", errConflict)
	}
	var duplicate int64
	if err := tx.Model(&sourcestore.IssueDependency{}).Where(&edge).Count(&duplicate).Error; err != nil {
		return err
	}
	if duplicate > 0 {
		return fmt.Errorf("%w: that blocking dependency already exists", errConflict)
	}
	for _, bound := range []struct{ column, id string }{
		{"blocker_id", edge.BlockerID},
		{"blocked_id", edge.BlockedID},
	} {
		var count int64
		if err := tx.Model(&sourcestore.IssueDependency{}).Where("repository_id=? AND "+bound.column+"=?", edge.RepositoryID, bound.id).Count(&count).Error; err != nil {
			return err
		}
		if count >= maxIssueDependencies {
			return fmt.Errorf("%w: an issue cannot have more than %d blocking dependencies in either direction", errConflict, maxIssueDependencies)
		}
	}
	// An edge A → B would close a cycle only if B already reaches A. UNION
	// visits each reachable issue once, even if there are several paths to it.
	var cycle bool
	if err := tx.Raw(`WITH RECURSIVE downstream(issue_id) AS (
		SELECT blocked_id FROM issue_dependencies WHERE repository_id=? AND blocker_id=?
		UNION
		SELECT edge.blocked_id FROM issue_dependencies edge JOIN downstream d ON edge.blocker_id=d.issue_id WHERE edge.repository_id=?
	) SELECT EXISTS (SELECT 1 FROM downstream WHERE issue_id=?)`, edge.RepositoryID, edge.BlockedID, edge.RepositoryID, edge.BlockerID).Row().Scan(&cycle); err != nil {
		return err
	}
	if cycle {
		return fmt.Errorf("%w: this blocking dependency would create a cycle", errConflict)
	}
	return tx.Create(&edge).Error
}

func registerIssueDependencies(mux *http.ServeMux, s *sqlStore, userID func(*http.Request) (string, error), config *instanceconfig.Manager) {
	h := &handler{userID: userID}
	const path = "/api/v1/repos/{repo_id}/issues/{issue_id}/dependencies"
	mux.HandleFunc("GET "+path, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		repo, issue := r.PathValue("repo_id"), r.PathValue("issue_id")
		if !validUUID(repo) || !validUUID(issue) {
			writeError(w, http.StatusUnprocessableEntity, "invalid repository or issue ID")
			return
		}
		view, err := s.readIssueDependencies(r.Context(), strings.ToLower(repo), strings.ToLower(issue), h.optionalCaller(r))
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
		repo, issue, related := r.PathValue("repo_id"), r.PathValue("issue_id"), r.PathValue("related_id")
		if !validUUID(repo) || !validUUID(issue) || !validUUID(related) {
			writeError(w, http.StatusUnprocessableEntity, "invalid repository or issue ID")
			return
		}
		direction := r.PathValue("direction")
		if direction != "blocks" && direction != "blocked_by" {
			writeError(w, http.StatusUnprocessableEntity, "choose blocks or blocked_by")
			return
		}
		if err := s.changeIssueDependency(r.Context(), strings.ToLower(repo), strings.ToLower(issue), strings.ToLower(related), direction, actor, r.Method == http.MethodPost); err != nil {
			writeStoreError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
	mux.HandleFunc("POST "+path+"/{direction}/{related_id}", set)
	mux.HandleFunc("DELETE "+path+"/{direction}/{related_id}", set)
}
