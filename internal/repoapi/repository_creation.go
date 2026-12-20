package repoapi

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/Open-VCS/SourceLab/internal/instance"
	"github.com/Open-VCS/SourceLab/internal/store"
	"github.com/Open-VCS/SourceLab/internal/teamcreation"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	repositoryCreationTimeout = 75 * time.Second
	repositoryCreationLease   = 2 * time.Minute
)

type repositoryCreation struct {
	GoverningAccessGroupID *string
	GoverningTeamID        *string
	NativeAttempted        bool
	fresh                  bool   `gorm:"-"`
	previousInitialFiles   bool   `gorm:"-"`
	RepositoryID           string `gorm:"primaryKey"`
	ProjectID              string
	Slug                   string
	OwnerID                string
	StorageID              string
	LoreID                 string
	RemoteName             string
	LeaseID                string
	LeaseUntil             int64
	InitialFiles           *string
	TemplateBinding        *string
	InitialRevision        *string
	Visibility             *string
	IssuesEnabled          *bool
}

func (repositoryCreation) TableName() string { return "repository_creations" }

func retryableRepositoryState(state string) bool {
	return state == "failed" || state == "provisioning" || state == "pending"
}

// acquireRepositoryCreation reserves both the project slug and the owner's
// native name, but not a repository row. A timed lease prevents two requests
// (or processes) from using the same workspace. Expiration lets a process
// restart safely reuse the immutable native identity.
func (s *Server) acquireRepositoryCreation(ctx context.Context, repo repository, legacy bool, initial []repositoryInitialFile, scope teamcreation.Scope, previous []repositoryInitialFile, template *repositoryTemplatePin) (repositoryCreation, error) {
	var receipt repositoryCreation
	limit := s.userOwnedRepositoryLimit()
	counted := !legacy && countsUserOwnedRepository(repo.Slug, scope.AccessGroupID)
	err := s.orm.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := teamcreation.LockTeamNamespace(tx, scope.TeamID); err != nil {
			return err
		}
		if counted {
			if err := lockRepositoryQuotaOwner(tx, repo.OwnerID); err != nil {
				return err
			}
		}
		if err := s.checkTeamCreation(tx, scope, repo.OwnerID, repo.Slug); err != nil {
			return err
		}
		teamVisibility, err := teamcreation.LockRepositoryVisibility(tx, scope.TeamID)
		if err != nil {
			return err
		}
		requested := repo.Visibility
		if !legacy && requested == "" {
			var instanceDefault string
			if s.configuration == nil {
				instanceDefault = instance.DefaultRepositoryVisibility(ctx, tx)
			} else {
				settings, err := instance.Policy(ctx, tx, s.configuration)
				if err != nil {
					return &apiError{http.StatusServiceUnavailable, "instance settings unavailable"}
				}
				instanceDefault = settings.DefaultRepositoryVisibility
			}
			repo.Visibility = teamVisibility.EffectiveDefault(instanceDefault)
		}
		if !legacy && scope.TeamID != "" {
			repo.IssuesEnabled = s.configuration.DefaultRepositoryIssuesEnabled()
			var row struct{ DefaultRepositoryIssuesEnabled *bool }
			if err := tx.Table("teams").Select("default_repository_issues_enabled").Where("id=?", scope.TeamID).Take(&row).Error; err != nil {
				return err
			}
			if row.DefaultRepositoryIssuesEnabled != nil {
				repo.IssuesEnabled = *row.DefaultRepositoryIssuesEnabled
			}
		}
		got, err := s.acquireRepositoryCreationLocked(ctx, tx, repo, legacy, initial, scope, previous, template)
		if err != nil {
			return err
		}
		if !legacy {
			if got.Visibility == nil {
				// Older receipts did not pin the intended visibility. Do not silently
				// adopt a different default for one that may already exist natively.
				if requested == "" {
					return &apiError{http.StatusConflict, "retry this interrupted creation with its originally selected visibility"}
				}
				if err = tx.Model(&repositoryCreation{}).Where("repository_id=? AND lease_id=? AND visibility IS NULL", got.RepositoryID, got.LeaseID).
					Update("visibility", requested).Error; err != nil {
					return err
				}
				got.Visibility = &requested
			} else if requested != "" && requested != *got.Visibility {
				return &apiError{http.StatusConflict, "retry repository creation using its originally selected visibility"}
			}
			repo.Visibility = *got.Visibility
			// Older reservations do not have an issue default to recover.
			// Pin once on retry, without changing a stored repository.
			if got.IssuesEnabled == nil {
				if err = tx.Model(&repositoryCreation{}).Where("repository_id=? AND lease_id=? AND issues_enabled IS NULL", got.RepositoryID, got.LeaseID).
					Update("issues_enabled", repo.IssuesEnabled).Error; err != nil {
					return err
				}
				got.IssuesEnabled = &repo.IssuesEnabled
			}
		}
		if repo.Visibility == "public" {
			if err = s.checkTeamPublicVisibility(tx, teamVisibility, repo.OwnerID); err != nil {
				return err
			}
		}
		if counted {
			if err := checkRepositoryQuota(tx, repo.OwnerID, got.RepositoryID, limit); err != nil {
				return err
			}
		}
		if !legacy {
			if err := s.checkTeamRepositoryQuota(tx, scope.TeamID, repo.Slug, got.RepositoryID); err != nil {
				return err
			}
		}
		receipt = got
		return nil
	})
	return receipt, err
}

func (s *Server) acquireRepositoryCreationLocked(ctx context.Context, tx *gorm.DB, repo repository, legacy bool, initial []repositoryInitialFile, scope teamcreation.Scope, previous []repositoryInitialFile, template *repositoryTemplatePin) (repositoryCreation, error) {
	loreID := ""
	if repo.LoreRepositoryID != nil && validLoreRepositoryID(*repo.LoreRepositoryID) {
		loreID = *repo.LoreRepositoryID
	}
	if loreID == "" {
		var err error
		loreID, err = newLoreRepositoryID()
		if err != nil {
			return repositoryCreation{}, err
		}
	}

	templateBinding, err := encodeRepositoryTemplateBinding(template, initial)
	if err != nil {
		return repositoryCreation{}, err
	}
	if err := s.checkRepositoryTemplateBinding(ctx, tx, templateBinding, repo.OwnerID, true); err != nil {
		return repositoryCreation{}, err
	}
	now := time.Now()
	receipt := repositoryCreation{
		RepositoryID: repo.ID, ProjectID: repo.ProjectID, Slug: repo.Slug, OwnerID: repo.OwnerID,
		StorageID: repo.StorageID, LoreID: loreID, RemoteName: repo.LoreRemoteName,
		LeaseID: uuid.NewString(), LeaseUntil: now.Add(repositoryCreationLease).Unix(), InitialFiles: fingerprintInitialFiles(initial), TemplateBinding: templateBinding,
	}
	if !legacy && scope.TeamID != "" {
		receipt.Visibility = &repo.Visibility
		receipt.IssuesEnabled = &repo.IssuesEnabled
	}
	if scope.AccessGroupID != "" {
		receipt.GoverningAccessGroupID = &scope.AccessGroupID
		receipt.GoverningTeamID = &scope.TeamID
	}
	result := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&receipt)
	if result.Error != nil {
		return repositoryCreation{}, result.Error
	}
	// Do not trust RowsAffected on MySQL/MariaDB: clientFoundRows can count
	// the no-op duplicate-key statement as one.
	var stored repositoryCreation
	err = tx.Where("project_id = ? AND slug = ?", repo.ProjectID, repo.Slug).Take(&stored).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return repositoryCreation{}, &apiError{status: http.StatusConflict, message: "another request has reserved this repository name"}
	}
	if err != nil {
		return repositoryCreation{}, err
	}
	if stored.OwnerID != repo.OwnerID || stored.RemoteName != repo.LoreRemoteName || (legacy && stored.RepositoryID != repo.ID) {
		return repositoryCreation{}, &apiError{status: http.StatusConflict, message: "another request has reserved this repository name"}
	}
	if (stored.GoverningAccessGroupID == nil) != (scope.AccessGroupID == "") || (stored.GoverningAccessGroupID != nil && (*stored.GoverningAccessGroupID != scope.AccessGroupID || stored.GoverningTeamID == nil || *stored.GoverningTeamID != scope.TeamID)) {
		return repositoryCreation{}, &apiError{http.StatusConflict, "retry repository creation under its original governing scope"}
	}

	renewConsent := false
	if (stored.TemplateBinding == nil) != (receipt.TemplateBinding == nil) {
		return repositoryCreation{}, &apiError{http.StatusConflict, "retry repository creation using the original shared template revision"}
	}
	if stored.TemplateBinding != nil && *stored.TemplateBinding != *receipt.TemplateBinding {
		renewConsent = sameTemplateContentFromRenewedConsent(*stored.TemplateBinding, *receipt.TemplateBinding)
		if !renewConsent {
			return repositoryCreation{}, &apiError{http.StatusConflict, "retry repository creation using the original shared template revision"}
		}
	}
	if !sameInitialFingerprint(stored.InitialFiles, receipt.InitialFiles) {
		if len(previous) == 0 || !sameInitialFingerprint(stored.InitialFiles, fingerprintInitialFiles(previous)) {
			return repositoryCreation{}, &apiError{status: http.StatusConflict, message: "retry repository creation using the original README, description, and license options"}
		}
		stored.previousInitialFiles = true
	}
	if stored.LeaseID == receipt.LeaseID {
		stored.fresh = true
		return stored, nil
	}
	update := map[string]any{"lease_id": receipt.LeaseID, "lease_until": receipt.LeaseUntil}
	lease := tx.Model(&repositoryCreation{}).
		Where("repository_id = ? AND lease_id = ? AND lease_until <= ?", stored.RepositoryID, stored.LeaseID, now.Unix())
	if renewConsent {
		lease = lease.Where("template_binding = ?", *stored.TemplateBinding)
		update["template_binding"] = *receipt.TemplateBinding
	}
	result = lease.Updates(update)
	if result.Error != nil {
		return repositoryCreation{}, result.Error
	}
	if result.RowsAffected != 1 {
		return repositoryCreation{}, &apiError{status: http.StatusConflict, message: "repository creation is already in progress"}
	}
	stored.LeaseID, stored.LeaseUntil = receipt.LeaseID, receipt.LeaseUntil
	if renewConsent {
		stored.TemplateBinding = receipt.TemplateBinding
	}
	return stored, nil
}

func (s *Server) releaseRepositoryCreation(ctx context.Context, receipt repositoryCreation, retain bool) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	query := s.orm.WithContext(ctx).Where("repository_id = ? AND lease_id = ?", receipt.RepositoryID, receipt.LeaseID)
	var err error
	if retain {
		err = query.Model(&repositoryCreation{}).Update("lease_until", int64(0)).Error
	} else {
		err = query.Delete(&repositoryCreation{}).Error
	}
	if err != nil {
		log.Printf("sourcelab: release repository creation %s: %v", receipt.RepositoryID, err)
	}
}

func (s *Server) createRepositorySafely(ctx context.Context, repo repository, legacy bool, initial []repositoryInitialFile, scope teamcreation.Scope, previous []repositoryInitialFile, template *repositoryTemplatePin) (*repository, error) {
	if template != nil && (s.remote == "" || legacy || len(previous) != 0) {
		return nil, &apiError{http.StatusConflict, "templates require a new managed Lore repository"}
	}
	if !validLoreRemoteName(repo.LoreRemoteName) {
		return nil, &apiError{status: http.StatusUnprocessableEntity, message: "invalid Lore remote name"}
	}
	receipt, err := s.acquireRepositoryCreation(ctx, repo, legacy, initial, scope, previous, template)
	if err != nil {
		return nil, err
	}
	if receipt.previousInitialFiles {
		initial = previous
	}
	// A remote attempt can have committed even when its output or context was
	// lost. Never delete by remote name on this path. Retain the same identity.
	retain := !receipt.fresh
	defer func() { s.releaseRepositoryCreation(ctx, receipt, retain) }()
	if err := s.checkRepositoryTemplateBinding(ctx, s.orm, receipt.TemplateBinding, repo.OwnerID, false); err != nil {
		return nil, err
	}
	// Requests may have read metadata before another lease published or an
	// administrator changed the name. Do not start a second native creation.
	current, err := s.getRepositoryByProjectSlug(ctx, repo.ProjectID, repo.Slug)
	if err != nil {
		return nil, err
	}
	if (!legacy && current != nil) || (legacy && (current == nil || current.ID != repo.ID ||
		current.OwnerID != repo.OwnerID || !retryableRepositoryState(current.ProvisioningState))) {
		return nil, &apiError{status: http.StatusConflict, message: "repository name is no longer available"}
	}
	exceptID := ""
	if legacy {
		exceptID = repo.ID
	}
	owned, err := s.repositorySlugOwnedBy(ctx, repo.OwnerID, repo.Slug, exceptID)
	if err != nil {
		return nil, err
	}
	if owned {
		return nil, &apiError{status: http.StatusConflict, message: "repository name is no longer available"}
	}
	repo.ID, repo.StorageID = receipt.RepositoryID, receipt.StorageID
	if !legacy && receipt.Visibility != nil {
		repo.Visibility = *receipt.Visibility
	}
	if !legacy && receipt.IssuesEnabled != nil {
		repo.IssuesEnabled = *receipt.IssuesEnabled
	}
	workspace, err := s.workspacePath(repo.StorageID)
	if err != nil {
		return nil, &apiError{status: http.StatusInternalServerError, message: "invalid repository storage path"}
	}
	if err := os.MkdirAll(workspace, 0o755); err != nil {
		return nil, &apiError{status: http.StatusInternalServerError, message: "failed to create repository workspace"}
	}
	// Remove only an empty temporary workspace that cannot contain local or
	// recovered native data. A failed or interrupted bind can contain files
	// worth preserving, even if the CLI could not read the identity yet.
	published := false
	defer func() {
		if !published && !legacy {
			_ = os.Remove(workspace)
		}
	}()
	loreID := receipt.LoreID
	if s.remote != "" {
		bind, cleanup, err := s.exactCreationWorkspace(ctx, workspace, loreID)
		if err != nil {
			return nil, err
		}
		defer cleanup()
		// Credentials are a preflight: if minting fails we never attempted
		// a native write, so a fresh reservation must not block retries or
		// pin team ownership. A prior ambiguous attempt remains retained.
		token, err := s.remoteRepositoryCreationToken(ctx, repo.OwnerID)
		if err != nil {
			return nil, err
		}
		if err := s.markGovernedNativeAttempt(ctx, receipt, scope); err != nil {
			return nil, err
		}
		retain = true
		if err := s.provisionRemoteRepositoryWithToken(ctx, &repo, bind, loreID, token); err != nil {
			return nil, err
		}
	} else {
		if id, ok := s.workspaceLoreID(ctx, workspace); ok {
			if repo.LoreRepositoryID != nil && *repo.LoreRepositoryID != "" && *repo.LoreRepositoryID != id {
				return nil, &apiError{status: http.StatusConflict, message: "repository workspace holds a different Lore identity"}
			}
			loreID = id
		} else {
			if _, err := os.Lstat(filepath.Join(workspace, ".lore")); !errors.Is(err, os.ErrNotExist) {
				return nil, &apiError{status: http.StatusConflict, message: "unverified Lore workspace requires recovery"}
			}
			if err := s.markGovernedNativeAttempt(ctx, receipt, scope); err != nil {
				return nil, err
			}
			retain = true
			loreID, err = s.lore.Create(ctx, workspace, repo.Slug)
			if err != nil {
				// A clean local failure has no external native state. Keep a
				// receipt only if initialization may have written files.
				if contents, readErr := os.ReadDir(workspace); readErr == nil && len(contents) == 0 {
					retain = !receipt.fresh
				}
				return nil, &apiError{status: http.StatusInternalServerError, message: "lore provisioning failed: " + err.Error()}
			}
		}
	}
	if loreID == "" {
		return nil, &apiError{status: http.StatusBadGateway, message: "native Lore did not confirm a repository identity"}
	}
	retain = true
	if len(initial) != 0 {
		if err := s.commitRepositoryInitialFiles(ctx, workspace, receipt, loreID, initial); err != nil {
			return nil, err
		}
	}
	repo.LoreRepositoryID = &loreID
	repo.ProvisioningState = "active"
	if err := s.publishRepositoryCreation(ctx, receipt, repo, legacy, scope); err != nil {
		return nil, err
	}
	published = true
	return &repo, nil
}

func (s *Server) publishRepositoryCreation(ctx context.Context, receipt repositoryCreation, repo repository, legacy bool, scope teamcreation.Scope) error {
	limit := s.userOwnedRepositoryLimit()
	counted := !legacy && countsUserOwnedRepository(repo.Slug, scope.AccessGroupID)
	return s.orm.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := teamcreation.LockTeamNamespace(tx, scope.TeamID); err != nil {
			return err
		}
		if counted {
			if err := lockRepositoryQuotaOwner(tx, repo.OwnerID); err != nil {
				return err
			}
		}
		if err := s.checkTeamCreation(tx, scope, repo.OwnerID, repo.Slug); err != nil {
			return err
		}
		visibility := repo.Visibility
		if legacy {
			// Recovery does not change visibility. Check the live persisted
			// value instead of the requested or initially read metadata.
			var current repositoryRow
			err := tx.Select("visibility").Clauses(clause.Locking{Strength: "UPDATE"}).
				Where("id=? AND owner_id=? AND provisioning_state IN ?", repo.ID, repo.OwnerID,
					[]string{"failed", "provisioning", "pending"}).Take(&current).Error
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return &apiError{http.StatusConflict, "legacy repository changed during recovery"}
			}
			if err != nil {
				return err
			}
			visibility = current.Visibility
		}
		if visibility == "public" {
			teamVisibility, err := teamcreation.LockRepositoryVisibility(tx, scope.TeamID)
			if err != nil {
				return err
			}
			if err := s.checkTeamPublicVisibility(tx, teamVisibility, repo.OwnerID); err != nil {
				return err
			}
		}
		if err := s.checkRepositoryTemplateBinding(ctx, tx, receipt.TemplateBinding, repo.OwnerID, true); err != nil {
			return err
		}
		receiptQuery := tx.Where("repository_id = ? AND lease_id = ? AND lease_until > ?",
			receipt.RepositoryID, receipt.LeaseID, time.Now().Unix())
		if receipt.TemplateBinding != nil {
			receiptQuery = receiptQuery.Where("template_binding=? AND initial_revision IS NOT NULL", *receipt.TemplateBinding)
		}
		removed := receiptQuery.Delete(&repositoryCreation{})
		if removed.Error != nil {
			return removed.Error
		}
		if removed.RowsAffected != 1 {
			return &apiError{status: http.StatusConflict, message: "repository creation reservation expired; retry the same name"}
		}
		if counted {
			if err := checkRepositoryQuota(tx, repo.OwnerID, receipt.RepositoryID, limit); err != nil {
				return err
			}
		}
		if !legacy {
			if err := s.checkTeamRepositoryQuota(tx, scope.TeamID, repo.Slug, receipt.RepositoryID); err != nil {
				return err
			}
			if err := tx.Create(repositoryRowFor(repo)).Error; err != nil {
				return err
			}
			if err := store.SeedRepositoryDefaultLabels(tx, repo.ID, repo.CreatedAt); err != nil {
				return err
			}
			if scope.AccessGroupID != "" {
				return tx.Create(&teamcreation.Lineage{AccessGroupID: scope.AccessGroupID, TeamID: scope.TeamID, ProjectID: repo.ProjectID, RepositoryID: repo.ID}).Error
			}
			return nil
		}
		result := tx.Model(&repositoryRow{}).
			Where("id = ? AND owner_id = ? AND project_id = ? AND storage_id = ? AND lore_remote_name = ? AND visibility = ? AND provisioning_state IN ?",
				repo.ID, repo.OwnerID, repo.ProjectID, repo.StorageID, repo.LoreRemoteName, visibility, []string{"failed", "provisioning", "pending"}).
			Updates(map[string]any{"lore_repository_id": repo.LoreRepositoryID, "provisioning_state": "active"})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return &apiError{status: http.StatusConflict, message: "legacy repository changed during recovery"}
		}
		return nil
	})
}
