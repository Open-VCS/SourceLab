package repoapi

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Open-VCS/SourceLab/internal/repositorywiki"
	"github.com/Open-VCS/SourceLab/internal/teamcreation"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const maxWikiHomeBytes = 256 << 10

func (s *Server) createWikiHome(w http.ResponseWriter, r *http.Request) {
	parent, actor, ok := s.loadAdminRepository(w, r)
	if !ok || !s.requireLore(w, r) {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 6*maxWikiHomeBytes+1024)
	var body struct {
		Markdown string `json:"markdown"`
	}
	if err := decodeJSON(r, &body); err != nil {
		fail(w, r, http.StatusBadRequest, "invalid wiki page request")
		return
	}
	if !validWikiMarkdown(body.Markdown) {
		fail(w, r, http.StatusUnprocessableEntity, "enter a wiki page of at most 256 KiB")
		return
	}
	binding, revision, err := s.provisionWikiHome(r.Context(), parent.ID, actor, body.Markdown)
	if err != nil {
		problem := normalizeError(err)
		fail(w, r, problem.status, problem.message)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusCreated, struct {
		Path     string `json:"path"`
		Revision string `json:"revision"`
		LoreURL  string `json:"lore_url,omitempty"`
	}{wikiHomeFile, revision, s.wikiCloneURL(binding.RemoteName)})
}

func lockWikiParent(ctx context.Context, tx *gorm.DB, parentID, actor string) (*repository, error) {
	// The no-op write is a portable lock, including SQLite. All wiki
	// reservations also revalidate the parent in the publishing transaction.
	lock := tx.Exec("UPDATE repositories SET id=id WHERE id=? AND provisioning_state='active' AND archived=FALSE", parentID)
	if lock.Error != nil {
		return nil, lock.Error
	}
	service := &Server{orm: tx}
	parent, err := service.findRepository(ctx, parentID)
	if err != nil {
		return nil, err
	}
	if parent == nil || !parent.isUserVisible() || parent.Archived || parent.LoreRepositoryID == nil || *parent.LoreRepositoryID == "" {
		return nil, &apiError{http.StatusConflict, "wiki provisioning requires an active, unarchived native repository"}
	}
	allowed, err := service.canAdmin(ctx, parent, actor)
	if err != nil {
		return nil, err
	}
	if !allowed {
		return nil, &apiError{http.StatusForbidden, "repository administration permission required"}
	}
	return parent, nil
}

func (s *Server) reserveWikiHome(ctx context.Context, parentID, actor string, files []repositoryInitialFile) (repositorywiki.Binding, repositoryCreation, error) {
	var binding repositorywiki.Binding
	var receipt repositoryCreation
	err := s.orm.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		parent, err := lockWikiParent(ctx, tx, parentID, actor)
		if err != nil {
			return err
		}
		if err := s.checkInstanceCreationGate(tx, actor); err != nil {
			return err
		}
		name, ok := repositorywiki.RemoteName(parent.LoreRemoteName)
		if !ok {
			return &apiError{http.StatusConflict, "the native parent name cannot identify a wiki"}
		}
		_, slug, _ := strings.Cut(name, "/")
		next := repository{ID: uuid.NewString(), ProjectID: parent.ProjectID, StorageID: uuid.NewString(),
			OwnerID: actor, Slug: slug, LoreRemoteName: name, Visibility: "private"}
		find := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("repository_id=?", parentID).Take(&binding).Error
		switch {
		case find == nil:
			if binding.State != repositorywiki.StatePreparing || binding.RemoteName != name {
				return &apiError{http.StatusConflict, "this repository already has a wiki"}
			}
			next.LoreRepositoryID = &binding.LoreID
		case !errors.Is(find, gorm.ErrRecordNotFound):
			return find
		}
		var existing int64
		if err := tx.Model(&repositoryRow{}).Where("lore_remote_name=?", name).Count(&existing).Error; err != nil {
			return err
		}
		if existing != 0 {
			return &apiError{http.StatusConflict, "an existing repository already uses the wiki name"}
		}
		receipt, err = s.acquireRepositoryCreationLocked(ctx, tx, next, false, files, teamcreation.Scope{}, nil, nil)
		if err != nil {
			return err
		}
		if find == nil {
			if receipt.LoreID != binding.LoreID || receipt.StorageID != binding.StorageID {
				return &apiError{http.StatusConflict, "the native wiki reservation does not match its binding"}
			}
			return nil
		}
		if !receipt.fresh {
			return &apiError{http.StatusConflict, "another repository already reserved the wiki name"}
		}
		binding = repositorywiki.Binding{RepositoryID: parentID, LoreID: receipt.LoreID, RemoteName: receipt.RemoteName,
			StorageID: receipt.StorageID, State: repositorywiki.StatePreparing, CreatedAt: time.Now().Unix()}
		return tx.Create(&binding).Error
	})
	return binding, receipt, err
}

func (s *Server) provisionWikiHome(ctx context.Context, parentID, actor, markdown string) (repositorywiki.Binding, string, error) {
	files := []repositoryInitialFile{{wikiHomeFile, []byte(markdown)}}
	binding, receipt, err := s.reserveWikiHome(ctx, parentID, actor, files)
	if err != nil {
		return binding, "", err
	}
	// Always preserve the receipt after an attempt. The remote can have
	// accepted native writes even if its response never reached SourceLab.
	defer s.releaseRepositoryCreation(ctx, receipt, true)
	workspace, err := s.workspacePath(binding.StorageID)
	if err != nil {
		return binding, "", err
	}
	if err := os.MkdirAll(workspace, 0o700); err != nil {
		return binding, "", err
	}
	child := &repository{OwnerID: actor, LoreRemoteName: binding.RemoteName}
	bind, cleanup, err := s.exactCreationWorkspace(ctx, workspace, binding.LoreID)
	if err != nil {
		return binding, "", err
	}
	defer cleanup()
	if err := s.provisionRemoteRepository(ctx, child, bind, binding.LoreID); err != nil {
		return binding, "", err
	}
	if err := s.commitRepositoryInitialFiles(ctx, workspace, receipt, binding.LoreID, files); err != nil {
		return binding, "", err
	}
	var revision string
	err = s.orm.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if _, err := lockWikiParent(ctx, tx, parentID, actor); err != nil {
			return err
		}
		if err := s.checkInstanceCreationGate(tx, actor); err != nil {
			return err
		}
		var stored repositoryCreation
		if err := tx.Where("repository_id=? AND lease_id=? AND lease_until>?", receipt.RepositoryID, receipt.LeaseID, time.Now().Unix()).Take(&stored).Error; err != nil {
			return err
		}
		if stored.InitialRevision == nil {
			return errors.New("wiki initial revision has no verified receipt")
		}
		revision = *stored.InitialRevision
		result := tx.Model(&repositorywiki.Binding{}).Where("repository_id=? AND lore_id=? AND state=?",
			parentID, binding.LoreID, repositorywiki.StatePreparing).Update("state", repositorywiki.StateActive)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return &apiError{http.StatusConflict, "the wiki binding changed during provisioning"}
		}
		if err := tx.Delete(&stored).Error; err != nil {
			return err
		}
		return appendRepositoryAudit(tx, actor, parentID, "create_wiki")
	})
	return binding, revision, err
}

// exactCreationWorkspace prevents adopting an existing native name with a
// foreign ID and preserves an existing workspace during exact-ID retries.
func (s *Server) exactCreationWorkspace(ctx context.Context, workspace, loreID string) (string, func(), error) {
	noop := func() {}
	if id, ok := s.workspaceLoreID(ctx, workspace); ok {
		if id != loreID {
			return "", noop, &apiError{http.StatusConflict, "repository workspace holds a different Lore identity"}
		}
		bind, err := os.MkdirTemp(filepath.Dir(workspace), ".create-check-")
		if err != nil {
			return "", noop, err
		}
		return bind, func() { _ = os.RemoveAll(bind) }, nil
	}
	if _, err := os.Lstat(filepath.Join(workspace, ".lore")); !errors.Is(err, os.ErrNotExist) {
		return "", noop, &apiError{http.StatusConflict, "unverified Lore workspace requires recovery"}
	}
	return workspace, noop, nil
}
