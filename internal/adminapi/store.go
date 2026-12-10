package adminapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/Open-VCS/SourceLab/internal/store"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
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
	errUserExists      = errors.New("user already exists")
	errUserNotFound    = errors.New("user not found")
	errLastActiveAdmin = errors.New("cannot remove the last active administrator")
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

func (s *server) insertUser(
	ctx context.Context,
	username, email, passwordHash string,
	isAdmin bool,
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
	err := s.orm.WithContext(ctx).Session(&gorm.Session{Logger: logger.Discard}).Transaction(func(tx *gorm.DB) error {
		if err := store.LockAccountIdentifiers(tx); err != nil {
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
// administrator authority (demote, suspend, or delete) locks the active-admin
// set first so concurrent requests cannot leave the instance without one.
func (s *server) patchUser(
	ctx context.Context,
	id string,
	isAdmin, suspended *bool,
) error {
	return s.orm.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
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
			admins, err := s.lockActiveAdmins(tx)
			if err != nil {
				return err
			}
			if int64(len(admins)) <= 1 {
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
			// any managed Lore tokens are revoked at the same time.
			now := formatTimestamp(s.now())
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
func (s *server) removeUser(ctx context.Context, id string) error {
	return s.orm.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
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

		if target.IsAdmin && !target.Suspended {
			admins, err := s.lockActiveAdmins(tx)
			if err != nil {
				return err
			}
			if int64(len(admins)) <= 1 {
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
		// Serialize dependent credential cleanup with enrollment and login.
		if err := tx.Exec("UPDATE users SET id = id WHERE id = ?", id).Error; err != nil {
			return err
		}
		statements := []string{
			"DELETE FROM sessions WHERE user_id = ?",
			"DELETE FROM web_totp WHERE user_id = ?",
			"DELETE FROM web_oidc_identities WHERE user_id = ?",
			"DELETE FROM web_oidc_flows WHERE user_id = ?",
			"DELETE FROM lore_tokens WHERE user_id = ?",
			"DELETE FROM repository_lore_tokens WHERE user_id = ?",
			"DELETE FROM repository_collaborators WHERE user_id = ?",
			"DELETE FROM organisation_team_members WHERE membership_id IN (SELECT id FROM memberships WHERE user_id = ?)",
			"DELETE FROM memberships WHERE user_id = ?",
			"DELETE FROM users WHERE id = ?",
		}
		for _, statement := range statements {
			if err := tx.Exec(statement, id).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

// lockActiveAdmins loads the active administrator set for the current
// transaction. PostgreSQL and MySQL/MariaDB take row locks so a concurrent
// demotion/suspension/delete serializes and re-reads the committed set. SQLite
// is single-writer in SourceLab's configuration (one pooled connection), so no
// row-lock clause is emitted there.
func (s *server) lockActiveAdmins(tx *gorm.DB) ([]adminUserRow, error) {
	query := tx.Model(&adminUserRow{}).
		Select("id").
		Where("is_admin = ? AND suspended = ?", true, false).
		Order("id ASC")
	if s.dialect == store.DialectPostgres || s.dialect == store.DialectMySQL {
		query = query.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	var rows []adminUserRow
	if err := query.Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

func (s *server) writeUserError(w http.ResponseWriter, err error) {
	var owned *ownedRepositoriesError
	switch {
	case errors.Is(err, errUserNotFound):
		writeError(w, http.StatusNotFound, "user not found")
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
	return t.UTC().Format(time.RFC3339Nano)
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
