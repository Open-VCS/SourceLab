package issueapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/listpage"
	sourcestore "github.com/Open-VCS/SourceLab/internal/store"
	"gorm.io/gorm"
)

// ErrIssueHasDuplicates lets exact moderation report an actionable conflict
// without disclosing linked issue titles or IDs to the moderator.
var ErrIssueHasDuplicates = fmt.Errorf("%w: remove the duplicate links before deleting this issue", errConflict)

type issueDuplicates struct {
	Canonical  *relatedIssue                 `json:"canonical"`
	Duplicates listpage.Result[relatedIssue] `json:"duplicates"`
	CanEdit    bool                          `json:"can_edit"`
}

func (s *sqlStore) readIssueDuplicates(ctx context.Context, repositoryID, issueID, actor string, page listpage.Request) (issueDuplicates, error) {
	grant, err := s.issueRelationshipGrant(ctx, repositoryID, issueID, actor)
	if err != nil {
		return issueDuplicates{}, err
	}
	view := issueDuplicates{CanEdit: canEditIssueRelationships(grant, actor)}
	// Recheck read access in each projection; a grant can be revoked or the
	// repository made private after the initial permission check.
	edges := func(endpoint string) *gorm.DB {
		return s.orm.WithContext(ctx).Table("issue_duplicates edge").
			Joins("JOIN issues i ON i.repository_id=edge.repository_id AND i.id=edge."+endpoint).
			Joins("JOIN repositories r ON r.id=edge.repository_id").
			Where("edge.repository_id=? AND r.provisioning_state='active' AND r.issues_enabled=TRUE", repositoryID).
			Where("r.visibility='public' OR "+boardGrant(permViewRepository), actor)
	}
	var canonical relatedIssue
	const fields = "i.id, i.work_number, i.title, i.state"
	if result := edges("canonical_id").Where("edge.duplicate_id=?", issueID).Select(fields).Limit(1).Scan(&canonical); result.Error != nil {
		return issueDuplicates{}, result.Error
	} else if result.RowsAffected > 0 {
		view.Canonical = &canonical
	}
	incoming := func() *gorm.DB { return edges("duplicate_id").Where("edge.canonical_id=?", issueID) }
	var total int64
	if err := incoming().Count(&total).Error; err != nil {
		return issueDuplicates{}, err
	}
	page.Number = min(page.Number, max(1, 1+(int(total)-1)/page.Size))
	var duplicates []relatedIssue
	if total > 0 {
		if err := incoming().Select(fields).Order("i.work_number ASC, i.id ASC").
			Limit(page.Size).Offset(page.Offset()).Scan(&duplicates).Error; err != nil {
			return issueDuplicates{}, err
		}
	}
	view.Duplicates = listpage.NewResult(duplicates, int(total), page)
	return view, nil
}

func (s *sqlStore) changeIssueDuplicate(ctx context.Context, edge sourcestore.IssueDuplicate, actor string, attach bool) error {
	return s.changeIssueRelationship(ctx, edge.RepositoryID, edge.DuplicateID, edge.CanonicalID, actor, "duplicate links", func(tx *gorm.DB) error {
		if !attach {
			// Removal targets exactly the shown edge. A delayed retry cannot
			// remove a new link pointing to a different canonical issue.
			return tx.Where(&edge).Delete(&sourcestore.IssueDuplicate{}).Error
		}
		return attachIssueDuplicate(tx, edge)
	})
}

func attachIssueDuplicate(tx *gorm.DB, edge sourcestore.IssueDuplicate) error {
	if edge.DuplicateID == edge.CanonicalID {
		return fmt.Errorf("%w: an issue cannot be a duplicate of itself", errConflict)
	}
	var existing sourcestore.IssueDuplicate
	err := tx.Where("repository_id=? AND duplicate_id=?", edge.RepositoryID, edge.DuplicateID).Take(&existing).Error
	if err == nil {
		if existing.CanonicalID == edge.CanonicalID {
			return nil
		}
		return fmt.Errorf("%w: this issue already has a canonical issue; remove that link first", errConflict)
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	// A graph of canonical issues with direct duplicates has no chains or
	// cycles. Keep every existing link intact rather than moving any of
	// them as a side effect; the same repository fence covers both checks.
	var invalidTarget bool
	if err := tx.Raw("SELECT EXISTS(SELECT 1 FROM issue_duplicates WHERE repository_id=? AND duplicate_id=?)",
		edge.RepositoryID, edge.CanonicalID).Row().Scan(&invalidTarget); err != nil {
		return err
	}
	if invalidTarget {
		return fmt.Errorf("%w: the selected issue is already a duplicate; choose its canonical issue", errConflict)
	}
	hasDuplicates, err := issueHasDuplicates(tx, edge.RepositoryID, edge.DuplicateID)
	if err != nil {
		return err
	}
	if hasDuplicates {
		return fmt.Errorf("%w: this is a canonical issue; remove its existing duplicate links first", errConflict)
	}
	return tx.Create(&edge).Error
}

func issueHasDuplicates(tx *gorm.DB, repositoryID, issueID string) (bool, error) {
	var exists bool
	err := tx.Raw("SELECT EXISTS(SELECT 1 FROM issue_duplicates WHERE repository_id=? AND canonical_id=?)",
		repositoryID, issueID).Row().Scan(&exists)
	return exists, err
}

func registerIssueDuplicates(mux *http.ServeMux, s *sqlStore, userID func(*http.Request) (string, error), config *instanceconfig.Manager) {
	h := &handler{userID: userID}
	const path = "/api/v1/repos/{repo_id}/issues/{issue_id}/duplicates"
	mux.HandleFunc("GET "+path, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		repo, issue := r.PathValue("repo_id"), r.PathValue("issue_id")
		if !validUUID(repo) || !validUUID(issue) {
			writeError(w, http.StatusUnprocessableEntity, "invalid repository or issue ID")
			return
		}
		page, err := listpage.Parse(r.URL.Query(), config.RepositoryWorkItemsPerPage())
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		view, err := s.readIssueDuplicates(r.Context(), strings.ToLower(repo), strings.ToLower(issue), h.optionalCaller(r), page)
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
		repo, issue, canonical := r.PathValue("repo_id"), r.PathValue("issue_id"), r.PathValue("canonical_id")
		if !validUUID(repo) || !validUUID(issue) || !validUUID(canonical) {
			writeError(w, http.StatusUnprocessableEntity, "invalid repository or issue ID")
			return
		}
		edge := sourcestore.IssueDuplicate{RepositoryID: strings.ToLower(repo), DuplicateID: strings.ToLower(issue), CanonicalID: strings.ToLower(canonical)}
		if err := s.changeIssueDuplicate(r.Context(), edge, actor, r.Method == http.MethodPut); err != nil {
			writeStoreError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
	mux.HandleFunc("PUT "+path+"/{canonical_id}", set)
	mux.HandleFunc("DELETE "+path+"/{canonical_id}", set)
}
