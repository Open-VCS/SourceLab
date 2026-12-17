package adminapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/Open-VCS/SourceLab/internal/authapi"
	"github.com/Open-VCS/SourceLab/internal/ociregistry"
	"github.com/Open-VCS/SourceLab/internal/personalapi"
	"github.com/Open-VCS/SourceLab/internal/store"
	"github.com/Open-VCS/SourceLab/internal/timeutil"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// userColumns is the shared projection for administrative user reads. The
// scalar subquery keeps the owned-repository count available for the UI and
// for explaining why a delete is refused without leaking repository content.
const userColumns = "users.id, users.username, users.email, users.is_admin, users.suspended, users.created_at, " +
	"COALESCE((SELECT personal_profiles.display_name FROM personal_profiles WHERE personal_profiles.user_id = users.id), '') AS display_name, " +
	"(SELECT COUNT(*) FROM repositories WHERE repositories.owner_id = users.id) AS owned_repository_count"

// adminUserRow mirrors the users table projection used by this package. It is
// a persistence type and never crosses the HTTP boundary directly.
type adminUserRow struct {
	ID                   string `gorm:"column:id;primaryKey"`
	Username             string `gorm:"column:username"`
	DisplayName          string `gorm:"column:display_name;->"`
	Email                string `gorm:"column:email"`
	PasswordHash         string `gorm:"column:password_hash"`
	IsAdmin              bool   `gorm:"column:is_admin"`
	Suspended            bool   `gorm:"column:suspended"`
	CreatedAt            string `gorm:"column:created_at"`
	OwnedRepositoryCount int64  `gorm:"column:owned_repository_count;->"`
}

func (adminUserRow) TableName() string { return "users" }

var (
	errUserExists             = errors.New("user already exists")
	errUserNotFound           = errors.New("user not found")
	errUserDeleteConfirmation = errors.New("type the target account’s exact username to confirm deletion")
	errActorNoLongerAdmin     = errors.New("administrator access required")
	errLastActiveAdmin        = errors.New("cannot remove the last active administrator")
)

// ownedRepositoriesError reports that deletion would orphan repositories. The
// admin API refuses this until the repositories are transferred or deleted.
type ownedRepositoriesError struct {
	Count int64
}

func (e *ownedRepositoriesError) Error() string {
	return fmt.Sprintf("user owns %d repositories; transfer or delete them before deleting the account", e.Count)
}

func (s *server) findUser(ctx context.Context, id string) (adminUserRow, error) {
	var row adminUserRow
	err := s.orm.WithContext(ctx).
		Model(&adminUserRow{}).
		Select(userColumns).
		Where("users.id = ?", id).
		Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return adminUserRow{}, errUserNotFound
	}
	if err != nil {
		return adminUserRow{}, err
	}
	return row, nil
}

// adminLifecycle obtains the cross-process lock before reading either actor
// or target. The HTTP auth gate still verifies the session and CSRF; this
// second check prevents authority that was revoked mid-request from writing.
func (s *server) adminLifecycle(ctx context.Context, actorID string, changesIdentifiers bool, fn func(*gorm.DB) error) error {
	return s.orm.WithContext(ctx).Session(&gorm.Session{Logger: logger.Discard}).Transaction(func(tx *gorm.DB) error {
		if err := store.LockInstanceAdminLifecycle(tx); err != nil {
			return err
		}
		if changesIdentifiers {
			// Namespace writers serialize before the first consistent read,
			// including the actor lookup: InnoDB must not keep a snapshot
			// from before acquiring the second lock.
			if err := store.LockAccountIdentifiers(tx); err != nil {
				return err
			}
		}
		var actor adminUserRow
		err := tx.Select("id, is_admin, suspended").Where("id=?", actorID).Take(&actor).Error
		if errors.Is(err, gorm.ErrRecordNotFound) || err == nil && (!actor.IsAdmin || actor.Suspended) {
			return errActorNoLongerAdmin
		}
		if err != nil {
			return err
		}
		return fn(tx)
	})
}

func (s *server) insertUser(
	ctx context.Context,
	actorID, username, email, passwordHash string,
	isAdmin bool, passwordLength int,
) (adminUserRow, error) {
	row := adminUserRow{
		ID:           uuid.NewString(),
		Username:     username,
		Email:        strings.ToLower(strings.TrimSpace(email)),
		PasswordHash: passwordHash,
		IsAdmin:      isAdmin,
		Suspended:    false,
		CreatedAt:    formatTimestamp(s.now()),
	}
	err := s.adminLifecycle(ctx, actorID, true, func(tx *gorm.DB) error {
		if err := authapi.ValidatePasswordLength(passwordLength, s.opts.Configuration.MinimumPasswordLength()); err != nil {
			return err
		}
		if err := store.CheckAccountIdentifierWrite(tx, "", row.Email, row.Username); err != nil {
			return err
		}
		return tx.Create(&row).Error
	})
	if err != nil {
		if errors.Is(err, store.ErrAccountIdentifierTaken) || isUniqueViolation(err) {
			return adminUserRow{}, errUserExists
		}
		return adminUserRow{}, err
	}
	return row, nil
}

// patchUser applies administrator changes in one transaction. Removing active
// administrator authority cannot race a change to the active-admin set.
func (s *server) patchUser(
	ctx context.Context,
	actorID, id string,
	isAdmin, suspended *bool,
) error {
	return s.adminLifecycle(ctx, actorID, false, func(tx *gorm.DB) error {
		var target adminUserRow
		err := tx.Model(&adminUserRow{}).
			Select("id, is_admin, suspended").
			Where("id = ?", id).
			Take(&target).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return errUserNotFound
		}
		if err != nil {
			return err
		}

		newIsAdmin := target.IsAdmin
		if isAdmin != nil {
			newIsAdmin = *isAdmin
		}
		newSuspended := target.Suspended
		if suspended != nil {
			newSuspended = *suspended
		}
		removingActiveAdmin := target.IsAdmin && !target.Suspended && (!newIsAdmin || newSuspended)
		if removingActiveAdmin {
			remaining, err := countActiveAdmins(tx)
			if err != nil {
				return err
			}
			if remaining <= 1 {
				return errLastActiveAdmin
			}
		}

		updates := make(map[string]any, 2)
		if isAdmin != nil {
			updates["is_admin"] = *isAdmin
		}
		if suspended != nil {
			updates["suspended"] = *suspended
		}
		if len(updates) == 0 {
			return nil
		}
		if err := tx.Model(&adminUserRow{}).Where("id = ?", id).Updates(updates).Error; err != nil {
			return err
		}

		if suspended != nil && *suspended && !target.Suspended {
			// A suspended account loses interactive sessions immediately and
			// managed Lore and registry credentials are revoked at the same time.
			instant := s.now()
			now := formatTimestamp(instant)
			if err := store.RevokeTeamReadTokensForUser(tx, id, instant); err != nil {
				return err
			}
			if err := personalapi.RevokeAccountCredentials(ctx, tx, id, instant); err != nil {
				return err
			}
			if err := ociregistry.RevokeAccountCredentials(ctx, tx, id, instant); err != nil {
				return err
			}
			if err := tx.Exec("DELETE FROM sessions WHERE user_id = ?", id).Error; err != nil {
				return err
			}
			for _, query := range []string{
				"UPDATE lore_tokens SET revoked_at = ? WHERE user_id = ? AND revoked_at IS NULL",
				"UPDATE repository_lore_tokens SET revoked_at = ? WHERE user_id = ? AND revoked_at IS NULL",
			} {
				if err := tx.Exec(query, now, id).Error; err != nil {
					return err
				}
			}
		}
		return nil
	})
}

// removeUser deletes an account and its authentication/authorization rows.
// Accounts that own repositories are refused so repository content can be
// transferred or deleted deliberately first. Issues, comments, and pull
// requests authored by the user are retained as historical records; only their
// author ID no longer resolves to an account.
func (s *server) removeUserLocked(tx *gorm.DB, id, confirmation string) error {
	var target adminUserRow
	err := tx.Model(&adminUserRow{}).
		Select("id, username, is_admin, suspended").
		Where("id = ?", id).
		Take(&target).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return errUserNotFound
	}
	if err != nil {
		return err
	}

	if target.Username != confirmation {
		return errUserDeleteConfirmation
	}

	if target.IsAdmin && !target.Suspended {
		remaining, err := countActiveAdmins(tx)
		if err != nil {
			return err
		}
		if remaining <= 1 {
			return errLastActiveAdmin
		}
	}

	var owned int64
	if err := tx.Table("repositories").Where("owner_id = ?", id).Count(&owned).Error; err != nil {
		return err
	}
	if owned > 0 {
		return &ownedRepositoriesError{Count: owned}
	}

	if err := store.GuardTeamMembershipRemoval(tx, "", id); err != nil {
		return err
	}
	if err := store.DeleteTeamReadTokensForUser(tx, id); err != nil {
		return err
	}
	statements := []string{
		"DELETE FROM sessions WHERE user_id = ?",
		"DELETE FROM web_totp WHERE user_id = ?",
		"DELETE FROM web_policy_acceptances WHERE user_id = ?",
		"DELETE FROM web_passkeys WHERE user_id = ?",
		"DELETE FROM account_email_verifications WHERE user_id = ?",
		"DELETE FROM work_email_preferences WHERE user_id = ?",
		"DELETE FROM work_email_pacing WHERE scope = ?",
		"DELETE FROM web_oidc_identities WHERE user_id = ?",
		"DELETE FROM web_oidc_flows WHERE user_id = ?",
		"DELETE FROM lore_tokens WHERE user_id = ?",
		"DELETE FROM repository_lore_tokens WHERE user_id = ?",
		"DELETE FROM repository_registry_credentials WHERE user_id = ?",
		"DELETE FROM personal_api_tokens WHERE user_id = ?",
		"DELETE FROM repository_collaborators WHERE user_id = ?",
		"DELETE FROM access_group_members WHERE membership_id IN (SELECT id FROM memberships WHERE user_id = ?)",
		"DELETE FROM memberships WHERE user_id = ?",
		"DELETE FROM users WHERE id = ?",
	}
	for _, statement := range statements {
		if err := tx.Exec(statement, id).Error; err != nil {
			return err
		}
	}
	return nil
}

// countActiveAdmins must run only under the lifecycle lock. All admin changes
// are serialized before any database snapshot sees these rows.
func countActiveAdmins(tx *gorm.DB) (int64, error) {
	var count int64
	err := tx.Model(&adminUserRow{}).Where("is_admin = ? AND suspended = ?", true, false).Count(&count).Error
	return count, err
}

func (s *server) writeUserError(w http.ResponseWriter, err error) {
	var owned *ownedRepositoriesError
	switch {
	case errors.Is(err, errActorNoLongerAdmin):
		writeError(w, http.StatusForbidden, errActorNoLongerAdmin.Error())
	case errors.Is(err, errUserNotFound):
		writeError(w, http.StatusNotFound, "user not found")
	case errors.Is(err, errUserDeleteConfirmation):
		writeError(w, http.StatusUnprocessableEntity, errUserDeleteConfirmation.Error())
	case errors.Is(err, errLastActiveAdmin):
		writeError(w, http.StatusConflict, errLastActiveAdmin.Error())
	case errors.Is(err, store.ErrTeamMembershipRequired):
		writeError(w, http.StatusConflict, err.Error())
	case errors.As(err, &owned):
		writeError(w, http.StatusConflict, owned.Error())
	default:
		writeInternal(w, err)
	}
}

func formatTimestamp(t time.Time) string {
	return timeutil.FormatTimestamp(t)
}

func isUniqueViolation(err error) bool {
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return true
	}
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "unique constraint") ||
		strings.Contains(message, "unique violation") ||
		strings.Contains(message, "duplicate entry") ||
		strings.Contains(message, "duplicate key")
}
