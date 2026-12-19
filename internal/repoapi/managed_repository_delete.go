package repoapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/Open-VCS/SourceLab/internal/repositoryacl"
	"github.com/Open-VCS/SourceLab/internal/teamcreation"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	managedDeletePending = "deleting-native"
	managedDeleteReceipt = "deleting-confirmed:"
)

func managedRepositoryDeletionState(state string) bool {
	return state == managedDeletePending || strings.HasPrefix(state, managedDeleteReceipt)
}

func pendingRepositoryDeletion(state string) bool {
	return state == "deleting" || managedRepositoryDeletionState(state)
}

func publicRepositoryProvisioningState(state string) string {
	if managedRepositoryDeletionState(state) {
		return "deleting"
	}
	return state
}

func nativeDeleteIdentity(repo *repository) string {
	if repo.LoreRepositoryID != nil && validLoreRepositoryID(*repo.LoreRepositoryID) &&
		strings.Trim(*repo.LoreRepositoryID, "0") != "" {
		return *repo.LoreRepositoryID
	}
	return ""
}

// Reserve an ordinary managed deletion before contacting Lore. A retry can
// only address this native identity, even if the repository name is reused.
func ordinaryNativeDeleteTarget(db *gorm.DB, repo *repository, native, state string) *gorm.DB {
	return db.Model(&repositoryRow{}).Where(`id=? AND owner_id=? AND storage_id=? AND slug=?
		AND lore_repository_id=? AND provisioning_state=? AND archived=FALSE
		AND NOT EXISTS (SELECT 1 FROM repository_wikis WHERE repository_id=?)
		AND NOT EXISTS (SELECT 1 FROM access_group_repository_lineage WHERE repository_id=?)`,
		repo.ID, repo.OwnerID, repo.StorageID, repo.Slug, native, state, repo.ID, repo.ID)
}

type managedDeleteConfirmation struct {
	actor string
	slug  string
}

// Scope is the current project's owning shared Team, never a collaborator or an access group.
// A missing project or Team returns NULL, not an implicit permission to delete.
const teamDeletionPausedSQL = `(SELECT CASE WHEN teams.pause_managed_deletion=TRUE AND ` +
	teamcreation.SharedNamespacePredicate + ` THEN TRUE ELSE FALSE END
 FROM projects p JOIN teams ON teams.id=p.team_id WHERE p.id=r.project_id)`

func (s *Server) deletionPauseScope(teamPaused bool) string {
	if s.configuration.ReadOnlyMode() || !s.configuration.AllowManagedRepositoryDeletion() {
		return "instance"
	}
	if teamPaused {
		return "team"
	}
	return ""
}

func (s *Server) managedDeletionScope(db *gorm.DB, id string) (string, error) {
	if scope := s.deletionPauseScope(false); scope != "" {
		return scope, nil
	}
	var paused bool
	args := append(teamcreation.SharedNamespaceArguments(), id)
	if err := db.Raw("SELECT "+teamDeletionPausedSQL+" FROM repositories r WHERE r.id=?", args...).Row().Scan(&paused); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", &apiError{http.StatusNotFound, "repository not found"}
		}
		return "", &apiError{http.StatusServiceUnavailable, "could not verify repository deletion policy"}
	}
	return s.deletionPauseScope(paused), nil
}

func deletionPauseError(scope string) error {
	if scope == "" {
		return nil
	}
	if scope == "team" {
		return &apiError{http.StatusForbidden, "Team policy pauses repository deletion through SourceLab; you can still archive it"}
	}
	return &apiError{http.StatusForbidden, "instance policy pauses repository deletion through SourceLab; you can still archive it"}
}

// Read the actor, roles, and locked repository in one ordinary statement.
// Do not lock users, Teams or memberships: Team reporting can hold those
// locks while waiting for this repository. On the fenced path this snapshot
// is the authorization decision, not a guarantee against later revocation.
const managedDeleteAuthoritySQL = `SELECT r.slug, r.owner_id, ` + teamDeletionPausedSQL + `,
	(SELECT c.role FROM repository_collaborators c WHERE c.repository_id=r.id AND c.user_id=actor.id LIMIT 1),
	(SELECT m.role FROM projects p JOIN memberships m ON m.team_id=p.team_id
	 WHERE p.id=r.project_id AND m.user_id=actor.id ORDER BY m.created_at LIMIT 1)
	FROM repositories r JOIN users actor ON actor.id=? AND actor.suspended=FALSE
	WHERE r.id=? AND r.owner_id=? AND r.storage_id=? AND r.lore_repository_id=? AND r.provisioning_state=?`

func (s *Server) authorizeManagedDeletion(ctx context.Context, db *gorm.DB, repo *repository, confirmation managedDeleteConfirmation) error {
	const denied = "insufficient permissions to delete repository"
	if err := deletionPauseError(s.deletionPauseScope(false)); err != nil {
		return err
	}
	var paused bool
	var slug, owner string
	var direct, team sql.NullString
	args := append(teamcreation.SharedNamespaceArguments(), confirmation.actor, repo.ID, repo.OwnerID, repo.StorageID, nativeDeleteIdentity(repo), repo.ProvisioningState)
	err := db.WithContext(ctx).Raw(managedDeleteAuthoritySQL, args...).Row().Scan(&slug, &owner, &paused, &direct, &team)
	if errors.Is(err, sql.ErrNoRows) {
		return &apiError{http.StatusForbidden, denied}
	}
	if err != nil {
		return err
	}
	// Use the same case-sensitive role checks as canAdmin, including on
	// engines whose default string collation folds case in role comparisons.
	if owner != confirmation.actor && !repositoryacl.DirectAllows(direct.String, permAdministerRepository) &&
		!repositoryacl.MembershipAllows(team.String, permAdministerRepository) {
		return &apiError{http.StatusForbidden, denied}
	}
	if err := deletionPauseError(s.deletionPauseScope(paused)); err != nil {
		return err
	}
	if confirmation.slug != slug {
		return &apiError{http.StatusUnprocessableEntity, "enter the full repository name to confirm deletion"}
	}
	return nil
}

// Each server DB admission reads committed authority after the repository
// fence. SQLite has already entered a write transaction on that row.
func managedDeletionTxOptions(db *gorm.DB) []*sql.TxOptions {
	if db.Dialector.Name() == "sqlite" {
		return nil
	}
	return []*sql.TxOptions{{Isolation: sql.LevelReadCommitted}}
}

func (s *Server) deleteOrdinaryManagedRepository(ctx context.Context, repo *repository, confirmation managedDeleteConfirmation) error {
	native := nativeDeleteIdentity(repo)
	if native == "" {
		return &apiError{http.StatusConflict, "No verified native repository ID is available. SourceLab kept its data; contact the instance administrator."}
	}
	receipt := managedDeleteReceipt + native
	if strings.HasPrefix(repo.ProvisioningState, managedDeleteReceipt) {
		if repo.ProvisioningState != receipt {
			return &apiError{http.StatusConflict, "Native deletion acknowledgement no longer matches the repository. SourceLab kept its data."}
		}
		return s.cleanConfirmedManagedRepository(ctx, repo, native, receipt, &confirmation)
	}
	if repo.Archived {
		return &apiError{http.StatusConflict, "Unarchive this repository before deleting it in Lore."}
	}
	if s.remote == "" || s.lore == nil {
		return &apiError{http.StatusServiceUnavailable, "Native Lore is not available. SourceLab kept its data; retry when Lore is available."}
	}
	if s.tokens == nil {
		return &apiError{http.StatusServiceUnavailable, "Native Lore credential provider is not configured. SourceLab kept its data."}
	}
	if err := s.authorizeManagedDeletion(ctx, s.orm.WithContext(ctx), repo, confirmation); err != nil {
		return err
	}
	// Mint outside SQL and discard the credential if the subsequent fenced
	// admission fails. No CLI invocation or durable reservation on preflight
	// credential failure.
	token, err := s.accessToken(ctx, repo.OwnerID)
	if err != nil || token == "" {
		return &apiError{http.StatusServiceUnavailable, "Native Lore credential unavailable. SourceLab kept its data."}
	}
	ready, err := s.reserveOrdinaryManagedDeletion(ctx, repo, native, receipt, confirmation)
	if err != nil {
		return err
	}
	if !ready {
		return s.cleanConfirmedManagedRepository(ctx, repo, native, receipt, &confirmation)
	}
	if err := s.runExactManagedNativeDelete(ctx, native, token); err != nil {
		// Never reopen a reservation after an attempted mutation. A failure
		// can mean Lore completed it but the acknowledgement was lost.
		return err
	}

	// A client disconnect after Lore acknowledges must not discard the only
	// trustworthy receipt. This is one bounded local write, not a native retry.
	recordCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	ack := ordinaryNativeDeleteTarget(s.orm.WithContext(recordCtx), repo, native, managedDeletePending).
		Update("provisioning_state", receipt)
	if ack.Error != nil {
		return &apiError{http.StatusServiceUnavailable, "Could not save Lore's deletion acknowledgement. SourceLab kept its data; contact the instance administrator."}
	}
	// Do not reinterpret authority after an already-admitted native mutation;
	// only the still-matching durable receipt permits the local cleanup.
	return s.cleanConfirmedManagedRepository(ctx, repo, native, receipt, nil)
}

func (s *Server) reserveOrdinaryManagedDeletion(ctx context.Context, repo *repository, native, receipt string, confirmation managedDeleteConfirmation) (bool, error) {
	ready := false
	err := s.orm.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("UPDATE repositories SET id=id WHERE id=?", repo.ID).Error; err != nil {
			return err
		}
		var current repositoryRow
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=?", repo.ID).Take(&current).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return &apiError{http.StatusNotFound, "repository not found"}
		}
		if err != nil {
			return err
		}
		locked := repositoryFromRow(current)
		if err := s.authorizeManagedDeletion(ctx, tx, &locked, confirmation); err != nil {
			return err
		}
		changed := &apiError{http.StatusConflict, "Repository changed; reload before retrying deletion."}
		if locked.OwnerID != repo.OwnerID || locked.StorageID != repo.StorageID || nativeDeleteIdentity(&locked) != native ||
			(!locked.isUserVisible() && !pendingRepositoryDeletion(locked.ProvisioningState)) {
			return changed
		}
		target := ordinaryNativeDeleteTarget(tx, &locked, native, locked.ProvisioningState)
		if locked.ProvisioningState == receipt || locked.ProvisioningState == managedDeletePending {
			var n int64
			if err := target.Count(&n).Error; err != nil {
				return err
			}
			if n != 1 {
				return changed
			}
			ready = locked.ProvisioningState == managedDeletePending
			return nil
		}
		if strings.HasPrefix(locked.ProvisioningState, managedDeleteReceipt) {
			return changed
		}
		result := target.Update("provisioning_state", managedDeletePending)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return changed
		}
		ready = true
		return nil
	}, managedDeletionTxOptions(s.orm)...)
	return ready, err
}

func (s *Server) runExactManagedNativeDelete(ctx context.Context, native, token string) error {
	args := []string{"--non-interactive", "--no-pager", "--json", "repository", "delete", s.remote + "/" + native}
	var raw string
	var err error
	if scoped, ok := s.lore.(interface {
		RunWithAccessToken(context.Context, string, string, ...string) (string, error)
	}); ok {
		raw, err = scoped.RunWithAccessToken(ctx, "", token, args...)
	} else {
		if token != "" {
			args = append([]string{"--access-token", token}, args...)
		}
		raw, err = s.lore.Run(ctx, "", false, args...)
	}
	if err == nil && nativeDeleteAcknowledged(raw) {
		return nil
	}
	return &apiError{http.StatusBadGateway, "Lore did not confirm repository deletion. SourceLab kept its data. Check connectivity and native access before retrying. If Lore already deleted it, contact the instance administrator."}
}

func nativeDeleteAcknowledged(raw string) bool {
	events := parseLoreEvents(raw)
	if len(events) == 0 || events[len(events)-1].TagName != "complete" {
		return false
	}
	for _, event := range events[:len(events)-1] {
		if event.TagName == "complete" {
			return false
		}
	}
	var result struct {
		Status *int
		Error  *struct{ ErrorCode *int }
	}
	return json.Unmarshal(events[len(events)-1].Data, &result) == nil &&
		result.Status != nil && *result.Status == 0 &&
		(result.Error == nil || result.Error.ErrorCode != nil && *result.Error.ErrorCode == 0)
}

func (s *Server) cleanConfirmedManagedRepository(ctx context.Context, repo *repository, native, receipt string, confirmation *managedDeleteConfirmation) error {
	return s.deleteRepositoryMetadataAfter(ctx, repo.ID, func(tx *gorm.DB) (bool, error) {
		var current repositoryRow
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=?", repo.ID).Take(&current).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			// A duplicate request finished cleanup before we acquired the fence.
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if confirmation != nil {
			locked := repositoryFromRow(current)
			if err := s.authorizeManagedDeletion(ctx, tx, &locked, *confirmation); err != nil {
				return false, err
			}
		}
		var n int64
		if err := ordinaryNativeDeleteTarget(tx, repo, native, receipt).Count(&n).Error; err != nil {
			return false, err
		}
		if n != 1 {
			return false, &apiError{http.StatusConflict, "Native deletion acknowledgement no longer matches the repository. SourceLab kept its data."}
		}
		return true, nil
	}, managedDeletionTxOptions(s.orm)...)
}
